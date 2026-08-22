package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// CircuitService 灯光回路与区段拓扑服务。
type CircuitService struct{ d Deps }

// CreateCircuitReq 创建回路请求。
type CreateCircuitReq struct {
	RegionID  string `json:"region_id"`
	CCRID     string `json:"ccr_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	RiskLevel string `json:"risk_level"`
}

// Create 创建回路：校验区域与调光器均处于在用状态。
func (s *CircuitService) Create(ctx context.Context, actor string, req CreateCircuitReq) (*domain.Circuit, error) {
	if err := domain.RequireCode("回路编码", req.Code); err != nil {
		return nil, err
	}
	if err := domain.RequireString("回路名称", req.Name, 64); err != nil {
		return nil, err
	}
	risk, err := domain.ParseRiskLevel(req.RiskLevel)
	if err != nil {
		return nil, err
	}
	now := s.d.Clk.Now()
	m := &domain.Circuit{
		ID: ids.New("ckt"), RegionID: req.RegionID, CCRID: req.CCRID, Code: req.Code, Name: req.Name,
		RiskLevel: risk, Status: domain.ActiveStatusActive, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err = s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		region, err := r.Regions.Get(ctx, req.RegionID)
		if err != nil {
			return err
		}
		if region.Status != domain.ActiveStatusActive {
			return apperr.State("所属区域已停用，禁止新建回路")
		}
		ccr, err := r.CCRs.Get(ctx, req.CCRID)
		if err != nil {
			return err
		}
		if ccr.Status != domain.CCRActive {
			return apperr.State("挂接调光器不在在用状态，禁止新建回路")
		}
		if ccr.RegionID != req.RegionID {
			return apperr.Validation("调光器与回路必须归属同一区域")
		}
		if err := r.Circuits.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityCircuit, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Get 查询回路详情。
func (s *CircuitService) Get(ctx context.Context, id string) (*domain.Circuit, error) {
	return s.d.Tx.Read().Circuits.Get(ctx, id)
}

// List 分页查询回路。
func (s *CircuitService) List(ctx context.Context, f repository.CircuitFilter) (repository.Page[domain.Circuit], error) {
	return s.d.Tx.Read().Circuits.List(ctx, f)
}

// UpdateCircuitReq 更新回路请求。
type UpdateCircuitReq struct {
	Name            string `json:"name"`
	RiskLevel       string `json:"risk_level"`
	ExpectedVersion int    `json:"expected_version"`
}

// Update 更新回路名称与风险等级。
func (s *CircuitService) Update(ctx context.Context, actor, id string, req UpdateCircuitReq) (*domain.Circuit, error) {
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	risk, err := domain.ParseRiskLevel(req.RiskLevel)
	if err != nil {
		return nil, err
	}
	if err := domain.RequireString("回路名称", req.Name, 64); err != nil {
		return nil, err
	}
	var out *domain.Circuit
	err = s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Circuits.Get(ctx, id)
		if err != nil {
			return err
		}
		m.Name = req.Name
		m.RiskLevel = risk
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Circuits.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		out = m
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityCircuit, EntityID: m.ID, Action: audit.ActionUpdate, Actor: actor,
		})
	})
	return out, err
}

// Disable 停用回路：无进行中任务、无未关闭异常、无有效放行单。
func (s *CircuitService) Disable(ctx context.Context, actor, id string, version int) (*domain.Circuit, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.Circuit
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Circuits.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckCircuitTransition(m.Status, domain.ActiveStatusDisabled); err != nil {
			return err
		}
		tasks, err := r.Tasks.List(ctx, repository.TaskFilter{
			CircuitID: id, Status: string(domain.TaskInProgress), ListParams: repository.ListParams{Limit: 1},
		})
		if err != nil {
			return err
		}
		if len(tasks.Items) > 0 {
			return apperr.State("回路存在进行中测试任务，禁止停用")
		}
		open, err := r.Anomalies.OpenCountByCircuit(ctx, id)
		if err != nil {
			return err
		}
		if open > 0 {
			return apperr.Statef("回路存在 %d 张未关闭异常工单，禁止停用", open)
		}
		if rel, err := r.Releases.IssuedByCircuit(ctx, id); err == nil && rel != nil {
			return apperr.State("回路存在有效夜航放行单，禁止停用")
		} else if apperr.As(err) == nil && err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.ActiveStatusDisabled
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Circuits.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityCircuit, m.ID,
			audit.ActionDisable, actor, from, string(m.Status), nil)
	})
	return out, err
}

// CreateSegmentReq 添加区段请求。
type CreateSegmentReq struct {
	Seq      int    `json:"seq"`
	Name     string `json:"name"`
	LengthM  int    `json:"length_m"`
	Required bool   `json:"required"`
}

// AddSegment 为回路添加区段。
func (s *CircuitService) AddSegment(ctx context.Context, actor, circuitID string, req CreateSegmentReq) (*domain.Segment, error) {
	if err := domain.RequirePositiveInt("区段序号", req.Seq); err != nil {
		return nil, err
	}
	if err := domain.RequireString("区段名称", req.Name, 64); err != nil {
		return nil, err
	}
	if req.LengthM < 0 {
		return nil, apperr.Validation("区段长度不能为负")
	}
	now := s.d.Clk.Now()
	m := &domain.Segment{
		ID: ids.New("seg"), CircuitID: circuitID, Seq: req.Seq, Name: req.Name,
		LengthM: req.LengthM, Required: req.Required,
		Status: domain.ActiveStatusActive, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		circuit, err := r.Circuits.Get(ctx, circuitID)
		if err != nil {
			return err
		}
		if circuit.Status != domain.ActiveStatusActive {
			return apperr.State("回路已停用，禁止新增区段")
		}
		if err := r.Segments.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntitySegment, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// ListSegments 查询回路区段列表。
func (s *CircuitService) ListSegments(ctx context.Context, circuitID string, onlyActive bool) ([]domain.Segment, error) {
	if _, err := s.d.Tx.Read().Circuits.Get(ctx, circuitID); err != nil {
		return nil, err
	}
	return s.d.Tx.Read().Segments.ListByCircuit(ctx, circuitID, onlyActive)
}

// UpdateSegmentReq 更新区段请求。
type UpdateSegmentReq struct {
	Name            string `json:"name"`
	LengthM         int    `json:"length_m"`
	Required        bool   `json:"required"`
	ExpectedVersion int    `json:"expected_version"`
}

// UpdateSegment 更新区段信息。
func (s *CircuitService) UpdateSegment(ctx context.Context, actor, id string, req UpdateSegmentReq) (*domain.Segment, error) {
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	if err := domain.RequireString("区段名称", req.Name, 64); err != nil {
		return nil, err
	}
	var out *domain.Segment
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Segments.Get(ctx, id)
		if err != nil {
			return err
		}
		m.Name = req.Name
		m.LengthM = req.LengthM
		m.Required = req.Required
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Segments.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		out = m
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntitySegment, EntityID: m.ID, Action: audit.ActionUpdate, Actor: actor,
		})
	})
	return out, err
}

// DisableSegment 停用区段：所属回路无进行中任务（保护冻结快照之外的采集口径）。
func (s *CircuitService) DisableSegment(ctx context.Context, actor, id string, version int) (*domain.Segment, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.Segment
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Segments.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckSegmentTransition(m.Status, domain.ActiveStatusDisabled); err != nil {
			return err
		}
		tasks, err := r.Tasks.List(ctx, repository.TaskFilter{
			CircuitID: m.CircuitID, Status: string(domain.TaskInProgress), ListParams: repository.ListParams{Limit: 1},
		})
		if err != nil {
			return err
		}
		if len(tasks.Items) > 0 {
			return apperr.State("回路存在进行中任务，禁止停用区段")
		}
		from := string(m.Status)
		m.Status = domain.ActiveStatusDisabled
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Segments.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntitySegment, m.ID,
			audit.ActionDisable, actor, from, string(m.Status), nil)
	})
	return out, err
}
