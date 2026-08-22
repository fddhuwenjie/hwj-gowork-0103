package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// WindowService 测试窗口服务：申报、审批（互斥校核）、取消与逾期扫描。
type WindowService struct{ d Deps }

// CreateWindowReq 创建窗口请求。
type CreateWindowReq struct {
	CircuitID      string `json:"circuit_id"`
	PlannedStart   string `json:"planned_start"`
	PlannedEnd     string `json:"planned_end"`
	Applicant      string `json:"applicant"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// Create 创建测试窗口（幂等）。
func (s *WindowService) Create(ctx context.Context, actor string, req CreateWindowReq) (*domain.TestWindow, error) {
	start, err := domain.ParseTime("计划开始", req.PlannedStart)
	if err != nil {
		return nil, err
	}
	end, err := domain.ParseTime("计划结束", req.PlannedEnd)
	if err != nil {
		return nil, err
	}
	if err := domain.CheckTimeRange("计划开始", start, "计划结束", end); err != nil {
		return nil, err
	}
	if err := domain.RequireString("申报人", req.Applicant, 64); err != nil {
		return nil, err
	}
	var out *domain.TestWindow
	err = s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		res, err := idempotent(ctx, s.d, r, "POST /api/windows", req.IdempotencyKey, req, func() (*domain.TestWindow, error) {
			circuit, err := r.Circuits.Get(ctx, req.CircuitID)
			if err != nil {
				return nil, err
			}
			if circuit.Status != domain.ActiveStatusActive {
				return nil, apperr.State("回路已停用，禁止申报窗口")
			}
			now := s.d.Clk.Now()
			m := &domain.TestWindow{
				ID: ids.New("win"), CircuitID: req.CircuitID, PlannedStart: start, PlannedEnd: end,
				Status: domain.WindowDraft, Applicant: req.Applicant, IdempotencyKey: req.IdempotencyKey,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := r.Windows.Create(ctx, m); err != nil {
				return nil, err
			}
			if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityWindow, EntityID: m.ID, Action: audit.ActionCreate,
				Actor: actor, ToStatus: string(m.Status),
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

// Get 查询窗口详情。
func (s *WindowService) Get(ctx context.Context, id string) (*domain.TestWindow, error) {
	return s.d.Tx.Read().Windows.Get(ctx, id)
}

// List 分页查询窗口。
func (s *WindowService) List(ctx context.Context, f repository.WindowFilter) (repository.Page[domain.TestWindow], error) {
	return s.d.Tx.Read().Windows.List(ctx, f)
}

// transition 窗口状态变更的通用实现。
func (s *WindowService) transition(ctx context.Context, actor, id string, version int,
	to domain.WindowStatus, action string,
	guard func(r *repository.Repos, m *domain.TestWindow) error) (*domain.TestWindow, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.TestWindow
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Windows.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckWindowTransition(m.Status, to); err != nil {
			return err
		}
		if guard != nil {
			if err := guard(r, m); err != nil {
				return err
			}
		}
		from := string(m.Status)
		m.Status = to
		m.UpdatedAt = s.d.Clk.Now()
		if to == domain.WindowApproved {
			m.Approver = actor
		}
		if err := r.Windows.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityWindow, m.ID, action, actor, from, string(to), nil)
	})
	return out, err
}

// Submit 申报窗口。
func (s *WindowService) Submit(ctx context.Context, actor, id string, version int) (*domain.TestWindow, error) {
	return s.transition(ctx, actor, id, version, domain.WindowSubmitted, audit.ActionSubmit, nil)
}

// Reject 审批退回窗口。
func (s *WindowService) Reject(ctx context.Context, actor, id string, version int) (*domain.TestWindow, error) {
	return s.transition(ctx, actor, id, version, domain.WindowRejected, audit.ActionReject, nil)
}

// Approve 批准窗口：执行互斥校核（同回路或共用调光器的已批准窗口不得重叠）。
func (s *WindowService) Approve(ctx context.Context, actor, id string, version int) (*domain.TestWindow, error) {
	return s.transition(ctx, actor, id, version, domain.WindowApproved, audit.ActionApprove,
		func(r *repository.Repos, m *domain.TestWindow) error {
			return checkWindowMutex(ctx, r, m)
		})
}

// checkWindowMutex 窗口互斥校核，任务启用时复核也复用本函数。
func checkWindowMutex(ctx context.Context, r *repository.Repos, m *domain.TestWindow) error {
	overlaps, err := r.Windows.OverlappingApproved(ctx, m.ID, m.PlannedStart, m.PlannedEnd)
	if err != nil {
		return err
	}
	if len(overlaps) > 0 {
		return apperr.Conflictf("窗口与 %d 个已批准窗口互斥重叠（同回路或共用调光器）", len(overlaps)).
			WithDetail("conflict_window_ids", windowIDs(overlaps))
	}
	return nil
}

func windowIDs(ws []domain.TestWindow) []string {
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, w.ID)
	}
	return out
}

// Cancel 取消窗口：已批准窗口存在进行中任务时拒绝。
func (s *WindowService) Cancel(ctx context.Context, actor, id string, version int) (*domain.TestWindow, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.TestWindow
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Windows.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckWindowTransition(m.Status, domain.WindowCancelled); err != nil {
			return err
		}
		if m.Status == domain.WindowApproved {
			tasks, err := r.Tasks.List(ctx, repository.TaskFilter{
				CircuitID: m.CircuitID, Status: string(domain.TaskInProgress),
				ListParams: repository.ListParams{Limit: 100},
			})
			if err != nil {
				return err
			}
			for _, t := range tasks.Items {
				if t.WindowID == m.ID {
					return apperr.State("窗口内存在进行中任务，禁止取消")
				}
			}
		}
		from := string(m.Status)
		m.Status = domain.WindowCancelled
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Windows.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityWindow, m.ID,
			audit.ActionCancel, actor, from, string(m.Status), nil)
	})
	return out, err
}

// ExpireOverdue 逾期窗口扫描（后台作业调用）：
// 计划结束时间已过且无进行中任务的已批准窗口置为已逾期；返回处理数量。
func (s *WindowService) ExpireOverdue(ctx context.Context) (int, error) {
	now := s.d.Clk.Now()
	windows, err := s.d.Tx.Read().Windows.ExpiredApproved(ctx, now, 100)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, w := range windows {
		err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
			fresh, err := r.Windows.Get(ctx, w.ID)
			if err != nil {
				return err
			}
			if fresh.Status != domain.WindowApproved {
				return nil // 已被并发处理
			}
			tasks, err := r.Tasks.List(ctx, repository.TaskFilter{
				CircuitID: fresh.CircuitID, Status: string(domain.TaskInProgress),
				ListParams: repository.ListParams{Limit: 100},
			})
			if err != nil {
				return err
			}
			for _, t := range tasks.Items {
				if t.WindowID == fresh.ID {
					return nil // 任务仍在进行，本轮不逾期
				}
			}
			from := string(fresh.Status)
			fresh.Status = domain.WindowExpired
			fresh.UpdatedAt = now
			if err := r.Windows.Update(ctx, fresh, fresh.Version); err != nil {
				return err
			}
			return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityWindow, fresh.ID,
				audit.ActionExpire, "system", from, string(domain.WindowExpired), nil)
		})
		if err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}
