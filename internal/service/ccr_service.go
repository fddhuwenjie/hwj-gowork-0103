package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// CCRService 恒流调光器服务。
type CCRService struct{ d Deps }

// CreateCCRReq 创建调光器请求。
type CreateCCRReq struct {
	RegionID string `json:"region_id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Model    string `json:"model"`
}

// Create 创建调光器。
func (s *CCRService) Create(ctx context.Context, actor string, req CreateCCRReq) (*domain.CCR, error) {
	if err := domain.RequireCode("调光器编码", req.Code); err != nil {
		return nil, err
	}
	if err := domain.RequireString("调光器名称", req.Name, 64); err != nil {
		return nil, err
	}
	if err := domain.OptionalString("调光器型号", req.Model, 64); err != nil {
		return nil, err
	}
	now := s.d.Clk.Now()
	m := &domain.CCR{
		ID: ids.New("ccr"), RegionID: req.RegionID, Code: req.Code, Name: req.Name, Model: req.Model,
		Status: domain.CCRActive, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		region, err := r.Regions.Get(ctx, req.RegionID)
		if err != nil {
			return err
		}
		if region.Status != domain.ActiveStatusActive {
			return apperr.State("所属区域已停用，禁止新建调光器")
		}
		if err := r.CCRs.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityCCR, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Get 查询调光器详情。
func (s *CCRService) Get(ctx context.Context, id string) (*domain.CCR, error) {
	return s.d.Tx.Read().CCRs.Get(ctx, id)
}

// List 分页查询调光器。
func (s *CCRService) List(ctx context.Context, f repository.CCRFilter) (repository.Page[domain.CCR], error) {
	return s.d.Tx.Read().CCRs.List(ctx, f)
}

// UpdateCCRReq 更新调光器请求。
type UpdateCCRReq struct {
	Name            string `json:"name"`
	Model           string `json:"model"`
	ExpectedVersion int    `json:"expected_version"`
}

// Update 更新调光器基础信息。
func (s *CCRService) Update(ctx context.Context, actor, id string, req UpdateCCRReq) (*domain.CCR, error) {
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	if err := domain.RequireString("调光器名称", req.Name, 64); err != nil {
		return nil, err
	}
	var out *domain.CCR
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.CCRs.Get(ctx, id)
		if err != nil {
			return err
		}
		m.Name = req.Name
		m.Model = req.Model
		m.UpdatedAt = s.d.Clk.Now()
		writeVersion := req.ExpectedVersion
		if m.Version > writeVersion {
			writeVersion = m.Version
		}
		if err := r.CCRs.Update(ctx, m, writeVersion); err != nil {
			return err
		}
		m.Version = writeVersion + 1
		out = m
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityCCR, EntityID: m.ID, Action: audit.ActionUpdate, Actor: actor,
		})
	})
	return out, err
}

// changeStatus 通用状态变更：校验状态机 + 前置条件 + 乐观锁 + 审计。
func (s *CCRService) changeStatus(ctx context.Context, actor, id string, version int,
	to domain.CCRStatus, action string, guard func(r *repository.Repos, m *domain.CCR) error) (*domain.CCR, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.CCR
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.CCRs.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckCCRTransition(m.Status, to); err != nil {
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
		if err := r.CCRs.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityCCR, m.ID, action, actor, from, string(to), nil)
	})
	return out, err
}

// Maintenance 转入检修状态：前置条件为无进行中任务引用本调光器回路。
func (s *CCRService) Maintenance(ctx context.Context, actor, id string, version int) (*domain.CCR, error) {
	return s.changeStatus(ctx, actor, id, version, domain.CCRMaintenance, audit.ActionUpdate,
		func(r *repository.Repos, m *domain.CCR) error {
			tasks, err := r.Tasks.InProgressByCCR(ctx, m.ID, "")
			if err != nil {
				return err
			}
			if len(tasks) > 0 {
				return apperr.State("调光器下存在进行中测试任务，禁止转检修")
			}
			return nil
		})
}

// Activate 检修恢复在用。
func (s *CCRService) Activate(ctx context.Context, actor, id string, version int) (*domain.CCR, error) {
	return s.changeStatus(ctx, actor, id, version, domain.CCRActive, audit.ActionActivate, nil)
}

// Disable 停用：前置条件为调光器下不存在 active 回路。
func (s *CCRService) Disable(ctx context.Context, actor, id string, version int) (*domain.CCR, error) {
	return s.changeStatus(ctx, actor, id, version, domain.CCRDisabled, audit.ActionDisable,
		func(r *repository.Repos, m *domain.CCR) error {
			circuits, err := r.Circuits.ListByCCR(ctx, m.ID)
			if err != nil {
				return err
			}
			for _, c := range circuits {
				if c.Status == domain.ActiveStatusActive {
					return apperr.Statef("调光器下存在在用回路 %s，禁止停用", c.Code)
				}
			}
			return nil
		})
}
