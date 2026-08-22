package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// ReviewService 送电复核服务。
type ReviewService struct{ d Deps }

// SubmitReviewReq 提交送电复核请求。
type SubmitReviewReq struct {
	CircuitID      string   `json:"circuit_id"`
	TaskID         string   `json:"task_id"`
	IsolationID    string   `json:"isolation_id"`
	Submitter      string   `json:"submitter"`
	CheckItems     []string `json:"check_items"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
}

// Submit 提交送电复核（幂等）：前置条件为隔离已恢复、无未关闭异常、任务已完成。
// 请求中的任务必须原样保留，且与回路、隔离许可三者一致：任务与隔离许可均须归属本回路。
func (s *ReviewService) Submit(ctx context.Context, actor string, req SubmitReviewReq) (*domain.PowerReview, error) {
	if err := domain.RequireString("提交人", req.Submitter, 64); err != nil {
		return nil, err
	}
	if err := domain.RequireString("回路", req.CircuitID, 128); err != nil {
		return nil, err
	}
	if err := domain.RequireString("任务", req.TaskID, 128); err != nil {
		return nil, err
	}
	if err := domain.RequireString("隔离许可", req.IsolationID, 128); err != nil {
		return nil, err
	}
	if len(req.CheckItems) == 0 {
		return nil, apperr.Validation("复核检查项不能为空")
	}
	var out *domain.PowerReview
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		res, err := idempotent(ctx, s.d, r, "POST /api/power-reviews", req.IdempotencyKey, req, func() (*domain.PowerReview, error) {
			task, err := r.Tasks.Get(ctx, req.TaskID)
			if err != nil {
				return nil, err
			}
			if task.Status != domain.TaskCompleted {
				return nil, apperr.State("任务尚未完成，禁止提交送电复核")
			}
			// 任务必须归属请求回路，避免把其他回路（或同回路另一轮）的任务与当前隔离许可混搭提交。
			if task.CircuitID != req.CircuitID {
				return nil, apperr.Validation("任务与回路不一致，禁止提交送电复核")
			}
			iso, err := r.Isolations.Get(ctx, req.IsolationID)
			if err != nil {
				return nil, err
			}
			if iso.CircuitID != req.CircuitID {
				return nil, apperr.Validation("隔离许可与回路不一致")
			}
			if iso.Status != domain.IsolationRestored {
				return nil, apperr.Statef("隔离许可未完整回退（当前 %s），禁止提交送电复核", iso.Status)
			}
			open, err := r.Anomalies.OpenCountByCircuit(ctx, req.CircuitID)
			if err != nil {
				return nil, err
			}
			if open > 0 {
				return nil, apperr.Statef("回路存在 %d 张未关闭异常工单，禁止提交送电复核", open)
			}
			now := s.d.Clk.Now()
			// TaskID 原样保留请求中的任务，不得被回路最新任务替换。
			m := &domain.PowerReview{
				ID: ids.New("prv"), CircuitID: req.CircuitID, TaskID: req.TaskID, IsolationID: req.IsolationID,
				Submitter: req.Submitter, Status: domain.ReviewSubmitted, CheckItems: req.CheckItems,
				Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := r.Reviews.Create(ctx, m); err != nil {
				return nil, err
			}
			if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityReview, EntityID: m.ID, Action: audit.ActionSubmit,
				Actor: actor, ToStatus: string(m.Status),
				Detail: map[string]any{"task_id": m.TaskID, "isolation_id": m.IsolationID},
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

// Get 查询复核单。
func (s *ReviewService) Get(ctx context.Context, id string) (*domain.PowerReview, error) {
	return s.d.Tx.Read().Reviews.Get(ctx, id)
}

// List 分页查询复核单。
func (s *ReviewService) List(ctx context.Context, f repository.ReviewFilter) (repository.Page[domain.PowerReview], error) {
	return s.d.Tx.Read().Reviews.List(ctx, f)
}

// ReviewActionReq 复核操作请求。
type ReviewActionReq struct {
	Reviewer        string `json:"reviewer"`
	Reason          string `json:"reason,omitempty"`
	ExpectedVersion int    `json:"expected_version"`
}

// review 复核操作通用实现。
func (s *ReviewService) review(ctx context.Context, actor, id string, req ReviewActionReq,
	to domain.ReviewStatus, action string,
	extra func(r *repository.Repos, m *domain.PowerReview) error) (*domain.PowerReview, error) {
	if err := domain.RequireString("复核人", req.Reviewer, 64); err != nil {
		return nil, err
	}
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	var out *domain.PowerReview
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Reviews.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckReviewTransition(m.Status, to); err != nil {
			return err
		}
		if req.Reviewer == m.Submitter {
			return apperr.State("复核人与提交人不得为同一人")
		}
		if extra != nil {
			if err := extra(r, m); err != nil {
				return err
			}
		}
		now := s.d.Clk.Now()
		from := string(m.Status)
		m.Status = to
		m.Reviewer = req.Reviewer
		m.ReviewedAt = &now
		if to == domain.ReviewRejected {
			if err := domain.RequireString("驳回原因", req.Reason, 256); err != nil {
				return err
			}
			m.RejectReason = req.Reason
		}
		m.UpdatedAt = now
		if err := r.Reviews.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityReview, m.ID,
			action, actor, from, string(to), nil)
	})
	return out, err
}

// Approve 复核批准：校验复核单关联的任务（即提交人选择的原始证据任务）合格且归属本回路。
// 不再改取回路最新任务，确保复核详情与批准依据为同一任务。
func (s *ReviewService) Approve(ctx context.Context, actor, id string, req ReviewActionReq) (*domain.PowerReview, error) {
	return s.review(ctx, actor, id, req, domain.ReviewApproved, audit.ActionApprove,
		func(r *repository.Repos, m *domain.PowerReview) error {
			task, err := r.Tasks.Get(ctx, m.TaskID)
			if err != nil {
				return err
			}
			if task.CircuitID != m.CircuitID {
				return apperr.State("复核关联任务与回路不一致，禁止批准送电复核")
			}
			if task.Status != domain.TaskCompleted || task.Conclusion != domain.ConclusionPass {
				return apperr.State("复核关联任务未完成合格，禁止批准送电复核")
			}
			return nil
		})
}

// Reject 复核驳回。
func (s *ReviewService) Reject(ctx context.Context, actor, id string, req ReviewActionReq) (*domain.PowerReview, error) {
	return s.review(ctx, actor, id, req, domain.ReviewRejected, audit.ActionReject, nil)
}

// Void 作废复核单（提交人操作）。
func (s *ReviewService) Void(ctx context.Context, actor, id string, version int) (*domain.PowerReview, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.PowerReview
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Reviews.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckReviewTransition(m.Status, domain.ReviewVoided); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.ReviewVoided
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Reviews.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityReview, m.ID,
			audit.ActionVoid, actor, from, string(m.Status), nil)
	})
	return out, err
}
