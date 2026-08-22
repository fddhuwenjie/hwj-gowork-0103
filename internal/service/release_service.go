package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// ReleaseService 夜航放行服务：签发（复合条件事务校验）、撤销与到期处理。
type ReleaseService struct{ d Deps }

// IssueReleaseReq 签发夜航放行请求。
type IssueReleaseReq struct {
	CircuitID      string `json:"circuit_id"`
	TaskID         string `json:"task_id"`
	PowerReviewID  string `json:"power_review_id"`
	IssuedBy       string `json:"issued_by"`
	ExpiresAt      string `json:"expires_at"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// Issue 签发夜航放行（核心事务）。必须同时满足：
//  1. 回路全部异常工单关闭；
//  2. 最新一轮任务已完成且结论合格（须与请求任务一致）；
//  3. 隔离许可已完整回退；
//  4. 同一调光器下无其他进行中任务；
//  5. 送电复核已批准且提交人与复核人不同；
//  6. 放行签发人与复核人不同。
func (s *ReleaseService) Issue(ctx context.Context, actor string, req IssueReleaseReq) (*domain.NightRelease, error) {
	if err := domain.RequireString("签发人", req.IssuedBy, 64); err != nil {
		return nil, err
	}
	expiresAt, err := domain.ParseTime("截止时间", req.ExpiresAt)
	if err != nil {
		return nil, err
	}
	var out *domain.NightRelease
	err = s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		res, err := idempotent(ctx, s.d, r, "POST /api/releases", req.IdempotencyKey, req, func() (*domain.NightRelease, error) {
			now := s.d.Clk.Now()
			if !expiresAt.After(now) {
				return nil, apperr.Validation("放行截止时间必须晚于当前时间")
			}
			circuit, err := r.Circuits.Get(ctx, req.CircuitID)
			if err != nil {
				return nil, err
			}
			// 条件 1：全部异常关闭。
			open, err := r.Anomalies.OpenCountByCircuit(ctx, req.CircuitID)
			if err != nil {
				return nil, err
			}
			if open > 0 {
				return nil, apperr.Statef("回路存在 %d 张未关闭异常工单，禁止放行", open)
			}
			// 条件 2：最新轮次合格。
			latest, err := r.Tasks.LatestByCircuit(ctx, req.CircuitID)
			if err != nil {
				return nil, err
			}
			if latest.ID != req.TaskID {
				return nil, apperr.State("请求任务不是回路最新轮次，禁止放行")
			}
			if latest.Status != domain.TaskCompleted || latest.Conclusion != domain.ConclusionPass {
				return nil, apperr.State("最新轮次测试未完成合格，禁止放行")
			}
			// 条件 3：隔离完整回退。
			iso, err := r.Isolations.Get(ctx, latest.IsolationID)
			if err != nil {
				return nil, err
			}
			if iso.Status != domain.IsolationRestored {
				return nil, apperr.Statef("隔离许可未完整回退（当前 %s），禁止放行", iso.Status)
			}
			// 条件 4：同调光器无其他进行中任务。
			others, err := r.Tasks.InProgressByCCR(ctx, circuit.CCRID, circuit.ID)
			if err != nil {
				return nil, err
			}
			if len(others) > 0 {
				return nil, apperr.Statef("同一调光器下存在 %d 个其他进行中任务，禁止放行", len(others))
			}
			// 条件 5：送电复核已批准且双人分离。
			review, err := r.Reviews.Get(ctx, req.PowerReviewID)
			if err != nil {
				return nil, err
			}
			if review.CircuitID != req.CircuitID {
				return nil, apperr.Validation("复核单与回路不一致")
			}
			if review.Status != domain.ReviewApproved {
				return nil, apperr.Statef("送电复核未批准（当前 %s），禁止放行", review.Status)
			}
			if review.Submitter == review.Reviewer {
				return nil, apperr.State("送电复核提交人与复核人相同，禁止放行")
			}
			// 条件 6：放行签发人与复核人不同。
			if req.IssuedBy == review.Reviewer {
				return nil, apperr.State("放行签发人与复核人不得为同一人")
			}
			m := &domain.NightRelease{
				ID: ids.New("rls"), CircuitID: req.CircuitID, TaskID: req.TaskID,
				PowerReviewID: req.PowerReviewID, Status: domain.ReleaseIssued,
				IssuedBy: req.IssuedBy, IssuedAt: now, ExpiresAt: expiresAt,
				IdempotencyKey: req.IdempotencyKey, Version: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := r.Releases.Create(ctx, m); err != nil {
				return nil, err
			}
			if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityRelease, EntityID: m.ID, Action: audit.ActionIssue,
				Actor: actor, ToStatus: string(m.Status), Detail: map[string]any{
					"circuit_id": m.CircuitID, "task_id": m.TaskID, "review_id": m.PowerReviewID,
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

// Get 查询放行单。
func (s *ReleaseService) Get(ctx context.Context, id string) (*domain.NightRelease, error) {
	return s.d.Tx.Read().Releases.Get(ctx, id)
}

// List 分页查询放行单。
func (s *ReleaseService) List(ctx context.Context, f repository.ReleaseFilter) (repository.Page[domain.NightRelease], error) {
	return s.d.Tx.Read().Releases.List(ctx, f)
}

// Revoke 人工撤销放行单。
func (s *ReleaseService) Revoke(ctx context.Context, actor, id string, reason string, version int) (*domain.NightRelease, error) {
	if err := domain.RequireString("撤销原因", reason, 256); err != nil {
		return nil, err
	}
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.NightRelease
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Releases.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckReleaseTransition(m.Status, domain.ReleaseRevoked); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.ReleaseRevoked
		m.RevokeReason = reason
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Releases.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityRelease, m.ID,
			audit.ActionRevoke, actor, from, string(m.Status), map[string]any{"reason": reason})
	})
	return out, err
}

// ExpireOverdue 放行到期处理（后台作业调用）：返回处理数量。
// 仅处理已真正超过截止时刻（expires_at 早于当前时刻）的放行单，
// 尚未到截止的放行必须保持有效。
func (s *ReleaseService) ExpireOverdue(ctx context.Context) (int, error) {
	now := s.d.Clk.Now()
	releases, err := s.d.Tx.Read().Releases.Expirable(ctx, now, 100)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, rel := range releases {
		err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
			fresh, err := r.Releases.Get(ctx, rel.ID)
			if err != nil {
				return err
			}
			if fresh.Status != domain.ReleaseIssued {
				return nil // 已被并发处理
			}
			// 二次确认：以实际截止时刻为准，尚未到期则保持有效。
			if !now.After(fresh.ExpiresAt) {
				return nil
			}
			from := string(fresh.Status)
			fresh.Status = domain.ReleaseExpired
			fresh.UpdatedAt = now
			if err := r.Releases.Update(ctx, fresh, fresh.Version); err != nil {
				return err
			}
			return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityRelease, fresh.ID,
				audit.ActionExpire, "system", from, string(domain.ReleaseExpired), nil)
		})
		if err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}
