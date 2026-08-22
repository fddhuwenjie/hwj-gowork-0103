package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// RegionService 机场区域服务。
type RegionService struct{ d Deps }

// CreateRegionReq 创建区域请求。
type CreateRegionReq struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Create 创建区域。
func (s *RegionService) Create(ctx context.Context, actor string, req CreateRegionReq) (*domain.Region, error) {
	if err := domain.RequireCode("区域编码", req.Code); err != nil {
		return nil, err
	}
	if err := domain.RequireString("区域名称", req.Name, 64); err != nil {
		return nil, err
	}
	if err := domain.OptionalString("区域描述", req.Description, 512); err != nil {
		return nil, err
	}
	now := s.d.Clk.Now()
	m := &domain.Region{
		ID: ids.New("rg"), Code: req.Code, Name: req.Name, Description: req.Description,
		Status: domain.ActiveStatusActive, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		if err := r.Regions.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityRegion, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Get 查询区域详情。
func (s *RegionService) Get(ctx context.Context, id string) (*domain.Region, error) {
	return s.d.Tx.Read().Regions.Get(ctx, id)
}

// List 分页查询区域。
func (s *RegionService) List(ctx context.Context, f repository.RegionFilter) (repository.Page[domain.Region], error) {
	return s.d.Tx.Read().Regions.List(ctx, f)
}

// UpdateRegionReq 更新区域请求。
type UpdateRegionReq struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	ExpectedVersion int    `json:"expected_version"`
}

// Update 更新区域基础信息（乐观锁）。
func (s *RegionService) Update(ctx context.Context, actor, id string, req UpdateRegionReq) (*domain.Region, error) {
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	if err := domain.RequireString("区域名称", req.Name, 64); err != nil {
		return nil, err
	}
	if err := domain.OptionalString("区域描述", req.Description, 512); err != nil {
		return nil, err
	}
	var out *domain.Region
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Regions.Get(ctx, id)
		if err != nil {
			return err
		}
		m.Name = req.Name
		m.Description = req.Description
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Regions.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		out = m
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityRegion, EntityID: m.ID, Action: audit.ActionUpdate, Actor: actor,
		})
	})
	return out, err
}

// Disable 停用区域：前置条件为区域下不存在 active 回路。
func (s *RegionService) Disable(ctx context.Context, actor, id string, version int) (*domain.Region, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.Region
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Regions.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckRegionTransition(m.Status, domain.ActiveStatusDisabled); err != nil {
			return err
		}
		active, err := r.Circuits.List(ctx, repository.CircuitFilter{
			RegionID: id, Status: string(domain.ActiveStatusActive), ListParams: repository.ListParams{Limit: 1},
		})
		if err != nil {
			return err
		}
		if len(active.Items) > 0 {
			return apperr.Statef("区域下仍存在 %d 条在用回路，禁止停用", len(active.Items))
		}
		from := string(m.Status)
		m.Status = domain.ActiveStatusDisabled
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Regions.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityRegion, m.ID,
			audit.ActionDisable, actor, from, string(m.Status), nil)
	})
	return out, err
}
