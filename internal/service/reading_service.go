package service

import (
	"context"
	"fmt"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
	"airfield/internal/rules"
)

// ReadingService 分级施压读数服务：采集（级次递进校验）、封存判定与迟到归档。
type ReadingService struct{ d Deps }

// RecordReadingReq 采集读数请求。
type RecordReadingReq struct {
	SegmentID      string  `json:"segment_id"`
	VoltageLevel   int     `json:"voltage_level"`
	ResistanceMohm float64 `json:"resistance_mohm"`
	RecordedBy     string  `json:"recorded_by"`
	IdempotencyKey string  `json:"idempotency_key,omitempty"`
}

// Record 采集读数（幂等）：
//   - 任务进行中：创建草稿读数，校验区段属于拓扑快照、级次不得跳跃；
//   - 任务已完成：迟到读数直接归档到原轮次，不参与判定、不改变结论。
func (s *ReadingService) Record(ctx context.Context, actor, taskID string, req RecordReadingReq) (*domain.Reading, error) {
	if err := domain.RequireString("区段", req.SegmentID, 128); err != nil {
		return nil, err
	}
	if err := domain.RequirePositiveInt("电压级次", req.VoltageLevel); err != nil {
		return nil, err
	}
	if err := domain.RequireNonNegative("绝缘电阻", req.ResistanceMohm); err != nil {
		return nil, err
	}
	if err := domain.RequireString("采集人", req.RecordedBy, 64); err != nil {
		return nil, err
	}
	var out *domain.Reading
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		res, err := idempotent(ctx, s.d, r, "POST /api/tasks/{id}/readings", req.IdempotencyKey, req, func() (*domain.Reading, error) {
			task, err := r.Tasks.Get(ctx, taskID)
			if err != nil {
				return nil, err
			}
			if task.TopologySnapshot == nil || task.RuleSnapshot == nil {
				return nil, apperr.State("任务尚未启用，无法采集读数")
			}
			if task.TopologySnapshot.FindSegment(req.SegmentID) == nil {
				return nil, apperr.Validationf("区段 %s 不在任务冻结的拓扑快照中", req.SegmentID)
			}
			now := s.d.Clk.Now()
			m := &domain.Reading{
				ID: ids.New("rdg"), TaskID: task.ID, CircuitID: task.CircuitID, SegmentID: req.SegmentID,
				Round: task.Round, VoltageLevel: req.VoltageLevel, ResistanceMohm: req.ResistanceMohm,
				Judged: domain.JudgedNone, RecordedBy: req.RecordedBy, RecordedAt: now,
				IdempotencyKey: req.IdempotencyKey, Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			switch task.Status {
			case domain.TaskInProgress:
				levels, err := r.Readings.LevelsOfSegment(ctx, task.ID, req.SegmentID)
				if err != nil {
					return nil, err
				}
				if err := rules.CheckVoltageProgression(task.RuleSnapshot, levels, req.VoltageLevel); err != nil {
					return nil, err
				}
				m.Status = domain.ReadingDraft
			case domain.TaskCompleted:
				// 迟到读数：仅归档到原轮次，不做递进校验、不参与判定。
				m.Status = domain.ReadingArchived
			default:
				return nil, apperr.Statef("任务状态 %s 不允许采集读数", task.Status)
			}
			if err := r.Readings.Create(ctx, m); err != nil {
				return nil, err
			}
			action := audit.ActionCreate
			if m.Status == domain.ReadingArchived {
				action = audit.ActionArchive
			}
			if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityReading, EntityID: m.ID, Action: action,
				Actor: actor, ToStatus: string(m.Status), Detail: map[string]any{
					"task_id": task.ID, "segment_id": m.SegmentID,
					"voltage_level": m.VoltageLevel, "resistance_mohm": m.ResistanceMohm,
				},
			}); err != nil {
				return nil, err
			}
			return m, nil
		})
		if err != nil {
			return err
		}
		out = res
		return nil
	})
	return out, err
}

// ListByTask 查询任务读数列表。
func (s *ReadingService) ListByTask(ctx context.Context, taskID string) ([]domain.Reading, error) {
	if _, err := s.d.Tx.Read().Tasks.Get(ctx, taskID); err != nil {
		return nil, err
	}
	return s.d.Tx.Read().Readings.ListByTask(ctx, taskID)
}

// Seal 封存读数（核心事务）：
// 校验仪器证书覆盖读数时刻 → 按快照判定 → 封存；不合格则同事务生成异常工单。
func (s *ReadingService) Seal(ctx context.Context, actor, readingID string, version int) (*domain.Reading, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.Reading
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Readings.Get(ctx, readingID)
		if err != nil {
			return err
		}
		if err := domain.CheckReadingTransition(m.Status, domain.ReadingSealed); err != nil {
			return err
		}
		task, err := r.Tasks.Get(ctx, m.TaskID)
		if err != nil {
			return err
		}
		if task.Status != domain.TaskInProgress {
			return apperr.Statef("任务状态 %s 不允许封存读数", task.Status)
		}
		// 仪器校准有效期必须覆盖该读数时刻。
		certificateCheckAt := m.RecordedAt.Add(1)
		if m.SealedAt != nil {
			certificateCheckAt = *m.SealedAt
		}
		if _, err := r.Certs.Covering(ctx, task.InstrumentID, certificateCheckAt); err != nil {
			if apperr.As(err) != nil {
				return apperr.State("仪器校准有效期未覆盖本读数时刻，禁止封存")
			}
			return err
		}
		// 按冻结的规则与天气快照判定。
		res, err := rules.Judge(task.RuleSnapshot.Content, task.WeatherSnapshot.Level, m.VoltageLevel, m.ResistanceMohm)
		if err != nil {
			return err
		}
		now := s.d.Clk.Now()
		m.ThresholdMohm = res.Threshold
		if res.Pass {
			m.Judged = domain.JudgedPass
		} else {
			m.Judged = domain.JudgedFail
		}
		m.Status = domain.ReadingSealed
		m.SealedAt = &now
		m.UpdatedAt = now
		if err := r.Readings.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		if err := s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityReading, m.ID,
			audit.ActionSeal, actor, string(domain.ReadingDraft), string(domain.ReadingSealed), map[string]any{
				"judged": string(m.Judged), "threshold_mohm": m.ThresholdMohm,
			}); err != nil {
			return err
		}
		// 判定不合格：同一事务内生成异常工单，回路保持隔离。
		if m.Judged == domain.JudgedFail {
			circuit, err := r.Circuits.Get(ctx, m.CircuitID)
			if err != nil {
				return err
			}
			order := &domain.AnomalyOrder{
				ID: ids.New("anm"), TaskID: task.ID, CircuitID: m.CircuitID, SegmentID: m.SegmentID,
				ReadingID: m.ID,
				Title: fmt.Sprintf("区段绝缘不合格：%dV 级次 %.2fMΩ < 阈值 %.2fMΩ",
					m.VoltageLevel, m.ResistanceMohm, m.ThresholdMohm),
				Description: fmt.Sprintf("任务 %s 第 %d 轮读数 %s 封存判定不合格", task.ID, task.Round, m.ID),
				RiskLevel:   circuit.RiskLevel, Status: domain.AnomalyOpen,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := r.Anomalies.Create(ctx, order); err != nil {
				return err
			}
			if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityAnomaly, EntityID: order.ID, Action: audit.ActionCreate,
				Actor: "system", ToStatus: string(order.Status), Detail: map[string]any{
					"reading_id": m.ID, "task_id": task.ID, "auto": true,
				},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
