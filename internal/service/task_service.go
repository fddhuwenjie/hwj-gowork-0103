package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
	"airfield/internal/rules"
)

// TaskService 测试任务服务：创建、启用（快照冻结）、完成、取消与复测。
type TaskService struct{ d Deps }

// CreateTaskReq 创建任务请求。ParentTaskID 非空表示创建复测。
type CreateTaskReq struct {
	CircuitID      string `json:"circuit_id"`
	WindowID       string `json:"window_id"`
	IsolationID    string `json:"isolation_id"`
	InstrumentID   string `json:"instrument_id"`
	ParentTaskID   string `json:"parent_task_id,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// Create 创建测试任务（幂等）。复测任务校验原任务异常全部关闭，轮次 +1。
func (s *TaskService) Create(ctx context.Context, actor string, req CreateTaskReq) (*domain.TestTask, error) {
	for field, v := range map[string]string{
		"回路": req.CircuitID, "窗口": req.WindowID, "隔离许可": req.IsolationID, "仪器": req.InstrumentID,
	} {
		if err := domain.RequireString(field, v, 128); err != nil {
			return nil, err
		}
	}
	var out *domain.TestTask
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		res, err := idempotent(ctx, s.d, r, "POST /api/tasks", req.IdempotencyKey, req, func() (*domain.TestTask, error) {
			return s.createInTx(ctx, r, actor, req)
		})
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

// createInTx 事务内创建任务（含复测前置校验）。
func (s *TaskService) createInTx(ctx context.Context, r *repository.Repos, actor string, req CreateTaskReq) (*domain.TestTask, error) {
	circuit, err := r.Circuits.Get(ctx, req.CircuitID)
	if err != nil {
		return nil, err
	}
	if circuit.Status != domain.ActiveStatusActive {
		return nil, apperr.State("回路已停用，禁止创建任务")
	}
	if _, err := r.Windows.Get(ctx, req.WindowID); err != nil {
		return nil, err
	}
	if _, err := r.Isolations.Get(ctx, req.IsolationID); err != nil {
		return nil, err
	}
	if _, err := r.Instruments.Get(ctx, req.InstrumentID); err != nil {
		return nil, err
	}
	round := 1
	if req.ParentTaskID != "" {
		parent, err := r.Tasks.Get(ctx, req.ParentTaskID)
		if err != nil {
			return nil, err
		}
		if parent.CircuitID != req.CircuitID {
			return nil, apperr.Validation("复测任务必须与原任务属于同一回路")
		}
		if parent.Status != domain.TaskCompleted {
			return nil, apperr.State("原任务尚未完成，禁止创建复测")
		}
		open, err := r.Anomalies.OpenCountByTask(ctx, parent.ID)
		if err != nil {
			return nil, err
		}
		if open > 0 {
			return nil, apperr.Statef("原任务存在 %d 张未关闭异常工单，禁止创建复测", open)
		}
		round = parent.Round + 1
	}
	now := s.d.Clk.Now()
	m := &domain.TestTask{
		ID: ids.New("tsk"), CircuitID: req.CircuitID, WindowID: req.WindowID,
		IsolationID: req.IsolationID, InstrumentID: req.InstrumentID,
		Round: round, ParentTaskID: req.ParentTaskID,
		Status: domain.TaskDraft, Conclusion: domain.ConclusionPending,
		IdempotencyKey: req.IdempotencyKey, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := r.Tasks.Create(ctx, m); err != nil {
		return nil, err
	}
	if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
		EntityType: audit.EntityTask, EntityID: m.ID, Action: audit.ActionCreate,
		Actor: actor, ToStatus: string(m.Status),
		Detail: map[string]any{"round": m.Round, "parent_task_id": m.ParentTaskID},
	}); err != nil {
		return nil, err
	}
	return m, nil
}

// Get 查询任务详情。
func (s *TaskService) Get(ctx context.Context, id string) (*domain.TestTask, error) {
	return s.d.Tx.Read().Tasks.Get(ctx, id)
}

// List 分页查询任务。
func (s *TaskService) List(ctx context.Context, f repository.TaskFilter) (repository.Page[domain.TestTask], error) {
	return s.d.Tx.Read().Tasks.List(ctx, f)
}

// Start 启用任务（核心事务）：
// 校验窗口有效与互斥、隔离到位、仪器资格，冻结拓扑/天气/规则三项快照。
func (s *TaskService) Start(ctx context.Context, actor, id string, version int) (*domain.TestTask, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.TestTask
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Tasks.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckTaskTransition(m.Status, domain.TaskInProgress); err != nil {
			return err
		}
		now := s.d.Clk.Now()

		// 1. 窗口：必须已批准且当前时间落在窗口内，并复核互斥。
		win, err := r.Windows.Get(ctx, m.WindowID)
		if err != nil {
			return err
		}
		if win.Status != domain.WindowApproved {
			return apperr.Statef("测试窗口未批准（当前 %s），禁止启用任务", win.Status)
		}
		if now.Before(win.PlannedStart) || !now.Before(win.PlannedEnd) {
			return apperr.Statef("当前时间不在窗口时段 [%s, %s) 内",
				win.PlannedStart.Format("15:04:05"), win.PlannedEnd.Format("15:04:05"))
		}
		if err := checkWindowMutex(ctx, r, win); err != nil {
			return err
		}

		// 2. 隔离：许可必须已双人确认隔离且归属本回路。
		iso, err := r.Isolations.Get(ctx, m.IsolationID)
		if err != nil {
			return err
		}
		if iso.CircuitID != m.CircuitID {
			return apperr.Validation("隔离许可与任务回路不一致")
		}
		if iso.Status != domain.IsolationIsolated {
			return apperr.Statef("回路未完成隔离（许可状态 %s），禁止启用任务", iso.Status)
		}

		// 3. 仪器资格：在用且校准证书覆盖任务开始时刻。
		inst, err := r.Instruments.Get(ctx, m.InstrumentID)
		if err != nil {
			return err
		}
		if inst.Status != domain.ActiveStatusActive {
			return apperr.State("测试仪器已停用")
		}
		cert, err := r.Certs.Covering(ctx, inst.ID, now)
		if err != nil {
			if apperr.As(err) != nil {
				return apperr.State("仪器校准证书未覆盖任务开始时刻，资格确认失败")
			}
			return err
		}

		// 4. 冻结规则快照：当前生效版本。
		rule, err := r.Rules.Active(ctx)
		if err != nil {
			if apperr.As(err) != nil {
				return apperr.State("不存在生效中的判定规则版本，禁止启用任务")
			}
			return err
		}
		ruleSnap := &domain.RuleSnapshot{
			RuleVersionID: rule.ID, Code: rule.Code, FrozenAt: now, Content: rule.Content,
		}

		// 5. 冻结拓扑快照：当前有效区段。
		circuit, err := r.Circuits.Get(ctx, m.CircuitID)
		if err != nil {
			return err
		}
		segments, err := r.Segments.ListByCircuit(ctx, m.CircuitID, true)
		if err != nil {
			return err
		}
		topoSnap := &domain.TopologySnapshot{CircuitID: m.CircuitID, FrozenAt: now}
		for _, seg := range segments {
			topoSnap.Segments = append(topoSnap.Segments, domain.SegmentSnap{
				ID: seg.ID, Seq: seg.Seq, Name: seg.Name, Required: seg.Required,
			})
		}
		if len(topoSnap.RequiredSegments()) == 0 {
			return apperr.State("回路缺少必测区段，无法启用任务")
		}

		// 6. 冻结天气快照：区域当前天气等级。
		weather, err := r.Weather.Current(ctx, circuit.RegionID)
		if err != nil {
			if apperr.As(err) != nil {
				return apperr.State("区域尚未填报天气等级，禁止启用任务")
			}
			return err
		}
		weatherSnap := &domain.WeatherSnapshot{
			RegionID: circuit.RegionID, Level: weather.Level, EffectiveAt: weather.EffectiveAt, FrozenAt: now,
		}

		from := string(m.Status)
		m.Status = domain.TaskInProgress
		m.RuleVersionID = rule.ID
		m.TopologySnapshot = topoSnap
		m.WeatherSnapshot = weatherSnap
		m.RuleSnapshot = ruleSnap
		m.StartedAt = &now
		m.UpdatedAt = now
		if err := r.Tasks.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityTask, m.ID,
			audit.ActionStart, actor, from, string(m.Status), map[string]any{
				"window_id": m.WindowID, "isolation_id": m.IsolationID,
				"instrument_id": m.InstrumentID, "cert_no": cert.CertNo,
				"rule_code": rule.Code, "weather_level": weather.Level,
				"required_segments": len(topoSnap.RequiredSegments()),
			})
	})
	return out, err
}

// Finish 完成任务：校验完整性（必测区段 × 全部级次封存），
// 仪器校准覆盖至最后一条封存读数，汇总结论。
func (s *TaskService) Finish(ctx context.Context, actor, id string, version int) (*domain.TestTask, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.TestTask
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Tasks.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckTaskTransition(m.Status, domain.TaskCompleted); err != nil {
			return err
		}
		readings, err := r.Readings.ListByTask(ctx, m.ID)
		if err != nil {
			return err
		}
		in := rules.ConclusionInput{Topology: m.TopologySnapshot, Rule: m.RuleSnapshot, Readings: readings}
		if missing := rules.CheckCompleteness(in); len(missing) > 0 {
			return apperr.Statef("尚有 %d 个区段-级次缺少封存读数，禁止完成任务", len(missing)).
				WithDetail("missing", missing)
		}
		lastSealed, err := r.Readings.LastSealedAt(ctx, m.ID)
		if err != nil {
			return err
		}
		if lastSealed != nil {
			if _, err := r.Certs.Covering(ctx, m.InstrumentID, *lastSealed); err != nil {
				if apperr.As(err) != nil {
					return apperr.State("仪器校准有效期未覆盖至最后一条封存读数")
				}
				return err
			}
		}
		conclusion := rules.Conclude(in)
		now := s.d.Clk.Now()
		from := string(m.Status)
		m.Status = domain.TaskCompleted
		m.Conclusion = conclusion
		m.FinishedAt = &now
		m.UpdatedAt = now
		if err := r.Tasks.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityTask, m.ID,
			audit.ActionFinish, actor, from, string(m.Status), map[string]any{
				"conclusion": string(conclusion), "round": m.Round,
			})
	})
	return out, err
}

// Cancel 取消草稿任务。
func (s *TaskService) Cancel(ctx context.Context, actor, id string, version int) (*domain.TestTask, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.TestTask
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Tasks.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckTaskTransition(m.Status, domain.TaskCancelled); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.TaskCancelled
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Tasks.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityTask, m.ID,
			audit.ActionCancel, actor, from, string(m.Status), nil)
	})
	return out, err
}

// CreateRetestReq 创建复测请求；窗口/隔离/仪器缺省时沿用原任务。
type CreateRetestReq struct {
	WindowID       string `json:"window_id,omitempty"`
	IsolationID    string `json:"isolation_id,omitempty"`
	InstrumentID   string `json:"instrument_id,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// CreateRetest 关联原任务创建更高轮次复测（前置：原任务完成且异常全部关闭）。
func (s *TaskService) CreateRetest(ctx context.Context, actor, parentID string, req CreateRetestReq) (*domain.TestTask, error) {
	var out *domain.TestTask
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		parent, err := r.Tasks.Get(ctx, parentID)
		if err != nil {
			return err
		}
		createReq := CreateTaskReq{
			CircuitID:      parent.CircuitID,
			WindowID:       orDefault(req.WindowID, parent.WindowID),
			IsolationID:    orDefault(req.IsolationID, parent.IsolationID),
			InstrumentID:   orDefault(req.InstrumentID, parent.InstrumentID),
			ParentTaskID:   parent.ID,
			IdempotencyKey: req.IdempotencyKey,
		}
		res, err := idempotent(ctx, s.d, r, "POST /api/tasks/{id}/retests", req.IdempotencyKey, createReq, func() (*domain.TestTask, error) {
			return s.createInTx(ctx, r, actor, createReq)
		})
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
