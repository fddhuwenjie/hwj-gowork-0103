package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// RuleService 判定规则版本服务。
type RuleService struct{ d Deps }

// CreateRuleReq 起草规则版本请求。
type CreateRuleReq struct {
	Code      string             `json:"code"`
	Content   domain.RuleContent `json:"content"`
	CreatedBy string             `json:"created_by"`
}

// Create 起草规则版本（draft）。
func (s *RuleService) Create(ctx context.Context, actor string, req CreateRuleReq) (*domain.RuleVersion, error) {
	if err := domain.RequireCode("规则编码", req.Code); err != nil {
		return nil, err
	}
	if err := domain.RequireString("起草人", req.CreatedBy, 64); err != nil {
		return nil, err
	}
	if err := domain.ValidateRuleContent(req.Content); err != nil {
		return nil, err
	}
	now := s.d.Clk.Now()
	m := &domain.RuleVersion{
		ID: ids.New("rule"), Code: req.Code, Status: domain.RuleDraft, Content: req.Content,
		CreatedBy: req.CreatedBy, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	var auditErr error
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		if err := r.Rules.Create(ctx, m); err != nil {
			return err
		}
		auditErr = s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityRule, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if auditErr != nil {
		return nil, auditErr
	}
	return m, nil
}

// Get 查询规则版本详情。
func (s *RuleService) Get(ctx context.Context, id string) (*domain.RuleVersion, error) {
	return s.d.Tx.Read().Rules.Get(ctx, id)
}

// List 分页查询规则版本。
func (s *RuleService) List(ctx context.Context, f repository.RuleFilter) (repository.Page[domain.RuleVersion], error) {
	return s.d.Tx.Read().Rules.List(ctx, f)
}

// Activate 启用规则版本：全局仅允许一个 active 版本（部分唯一索引兜底）。
func (s *RuleService) Activate(ctx context.Context, actor, id string, version int) (*domain.RuleVersion, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.RuleVersion
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Rules.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckRuleTransition(m.Status, domain.RuleActive); err != nil {
			return err
		}
		if _, err := r.Rules.Active(ctx); err == nil {
			return apperr.State("已存在生效中的规则版本，请先退役后再启用")
		} else if ae := apperr.As(err); ae == nil {
			return err
		}
		now := s.d.Clk.Now()
		from := string(m.Status)
		m.Status = domain.RuleActive
		m.ActivatedAt = &now
		m.UpdatedAt = now
		if err := r.Rules.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityRule, m.ID,
			audit.ActionActivate, actor, from, string(m.Status), nil)
	})
	return out, err
}

// Retire 退役规则版本：进行中的任务使用冻结快照，不受影响。
func (s *RuleService) Retire(ctx context.Context, actor, id string, version int) (*domain.RuleVersion, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.RuleVersion
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Rules.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckRuleTransition(m.Status, domain.RuleRetired); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.RuleRetired
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Rules.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityRule, m.ID,
			audit.ActionRetire, actor, from, string(m.Status), nil)
	})
	return out, err
}
