package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// IsolationService 回路隔离许可服务。
type IsolationService struct{ d Deps }

// ApplyIsolationReq 申请隔离请求。
type ApplyIsolationReq struct {
	CircuitID      string `json:"circuit_id"`
	OperatorID     string `json:"operator_id"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// Apply 申请隔离许可（幂等）。同一回路同时仅允许一张未了结许可（部分唯一索引兜底）。
func (s *IsolationService) Apply(ctx context.Context, actor string, req ApplyIsolationReq) (*domain.IsolationPermit, error) {
	if err := domain.RequireString("回路", req.CircuitID, 128); err != nil {
		return nil, err
	}
	if err := domain.RequireString("操作人", req.OperatorID, 64); err != nil {
		return nil, err
	}
	var out *domain.IsolationPermit
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		res, err := idempotent(ctx, s.d, r, "POST /api/isolations", req.IdempotencyKey, req, func() (*domain.IsolationPermit, error) {
			circuit, err := r.Circuits.Get(ctx, req.CircuitID)
			if err != nil {
				return nil, err
			}
			if circuit.Status != domain.ActiveStatusActive {
				return nil, apperr.State("回路已停用，禁止申请隔离")
			}
			now := s.d.Clk.Now()
			m := &domain.IsolationPermit{
				ID: ids.New("iso"), CircuitID: req.CircuitID, Status: domain.IsolationApplied,
				OperatorID: req.OperatorID, Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := r.Isolations.Create(ctx, m); err != nil {
				return nil, err
			}
			if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityIsolation, EntityID: m.ID, Action: audit.ActionCreate,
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

// Get 查询隔离许可。
func (s *IsolationService) Get(ctx context.Context, id string) (*domain.IsolationPermit, error) {
	return s.d.Tx.Read().Isolations.Get(ctx, id)
}

// List 分页查询隔离许可。
func (s *IsolationService) List(ctx context.Context, f repository.IsolationFilter) (repository.Page[domain.IsolationPermit], error) {
	return s.d.Tx.Read().Isolations.List(ctx, f)
}

// ConfirmIsolateReq 双人确认隔离请求。
type ConfirmIsolateReq struct {
	ConfirmerID     string `json:"confirmer_id"`
	ExpectedVersion int    `json:"expected_version"`
}

// ConfirmIsolate 双人确认隔离：确认人必须不同于操作人。
func (s *IsolationService) ConfirmIsolate(ctx context.Context, actor, id string, req ConfirmIsolateReq) (*domain.IsolationPermit, error) {
	if err := domain.RequireString("确认人", req.ConfirmerID, 64); err != nil {
		return nil, err
	}
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	var out *domain.IsolationPermit
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Isolations.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckIsolationTransition(m.Status, domain.IsolationIsolated); err != nil {
			return err
		}
		if req.ConfirmerID == m.OperatorID {
			return apperr.Statef("确认人 %s 与操作人相同，违反双人确认规则", req.ConfirmerID)
		}
		now := s.d.Clk.Now()
		from := string(m.Status)
		m.Status = domain.IsolationIsolated
		m.ConfirmerID = req.ConfirmerID
		m.IsolatedAt = &now
		m.UpdatedAt = now
		if err := r.Isolations.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityIsolation, m.ID,
			audit.ActionIsolate, actor, from, string(m.Status), map[string]any{
				"operator_id": m.OperatorID, "confirmer_id": m.ConfirmerID,
			})
	})
	return out, err
}

// Restore 恢复隔离：回路存在未关闭异常或进行中任务时拒绝（异常后必须保持隔离）。
func (s *IsolationService) Restore(ctx context.Context, actor, id string, version int) (*domain.IsolationPermit, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.IsolationPermit
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Isolations.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckIsolationTransition(m.Status, domain.IsolationRestored); err != nil {
			return err
		}
		open, err := r.Anomalies.OpenCountByCircuit(ctx, m.CircuitID)
		if err != nil {
			return err
		}
		if open > 0 {
			return apperr.Statef("回路存在 %d 张未关闭异常工单，必须保持隔离", open)
		}
		blockingStatus := domain.TaskDraft
		tasks, err := r.Tasks.List(ctx, repository.TaskFilter{
			CircuitID: m.CircuitID,
			Status: string(blockingStatus), ListParams: repository.ListParams{Limit: 1},
		})
		if err != nil {
			return err
		}
		if len(tasks.Items) > 0 {
			return apperr.State("回路存在进行中测试任务，禁止恢复隔离")
		}
		now := s.d.Clk.Now()
		from := string(m.Status)
		m.Status = domain.IsolationRestored
		m.RestoredAt = &now
		m.UpdatedAt = now
		if err := r.Isolations.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityIsolation, m.ID,
			audit.ActionRestore, actor, from, string(m.Status), nil)
	})
	return out, err
}

// Void 作废申请中的许可。
func (s *IsolationService) Void(ctx context.Context, actor, id string, version int) (*domain.IsolationPermit, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.IsolationPermit
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Isolations.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckIsolationTransition(m.Status, domain.IsolationVoided); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.IsolationVoided
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Isolations.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityIsolation, m.ID,
			audit.ActionVoid, actor, from, string(m.Status), nil)
	})
	return out, err
}
