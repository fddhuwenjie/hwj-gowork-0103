package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// InstrumentService 测试仪器与校准证书服务。
type InstrumentService struct{ d Deps }

// CreateInstrumentReq 创建仪器请求。
type CreateInstrumentReq struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

// Create 创建仪器。
func (s *InstrumentService) Create(ctx context.Context, actor string, req CreateInstrumentReq) (*domain.Instrument, error) {
	if err := domain.RequireCode("仪器编码", req.Code); err != nil {
		return nil, err
	}
	if err := domain.RequireString("仪器名称", req.Name, 64); err != nil {
		return nil, err
	}
	if err := domain.OptionalString("仪器型号", req.Model, 64); err != nil {
		return nil, err
	}
	now := s.d.Clk.Now()
	m := &domain.Instrument{
		ID: ids.New("ins"), Code: req.Code, Name: req.Name, Model: req.Model,
		Status: domain.ActiveStatusActive, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		if err := r.Instruments.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityInstrument, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Get 查询仪器详情。
func (s *InstrumentService) Get(ctx context.Context, id string) (*domain.Instrument, error) {
	return s.d.Tx.Read().Instruments.Get(ctx, id)
}

// List 分页查询仪器。
func (s *InstrumentService) List(ctx context.Context, f repository.InstrumentFilter) (repository.Page[domain.Instrument], error) {
	return s.d.Tx.Read().Instruments.List(ctx, f)
}

// UpdateInstrumentReq 更新仪器请求。
type UpdateInstrumentReq struct {
	Name            string `json:"name"`
	Model           string `json:"model"`
	ExpectedVersion int    `json:"expected_version"`
}

// Update 更新仪器基础信息。
func (s *InstrumentService) Update(ctx context.Context, actor, id string, req UpdateInstrumentReq) (*domain.Instrument, error) {
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	if err := domain.RequireString("仪器名称", req.Name, 64); err != nil {
		return nil, err
	}
	var out *domain.Instrument
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Instruments.Get(ctx, id)
		if err != nil {
			return err
		}
		m.Name = req.Name
		m.Model = req.Model
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Instruments.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		out = m
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityInstrument, EntityID: m.ID, Action: audit.ActionUpdate, Actor: actor,
		})
	})
	return out, err
}

// Disable 停用仪器：无进行中任务占用。
func (s *InstrumentService) Disable(ctx context.Context, actor, id string, version int) (*domain.Instrument, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.Instrument
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Instruments.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckInstrumentTransition(m.Status, domain.ActiveStatusDisabled); err != nil {
			return err
		}
		tasks, err := r.Tasks.List(ctx, repository.TaskFilter{
			Status: string(domain.TaskInProgress), ListParams: repository.ListParams{Limit: 100},
		})
		if err != nil {
			return err
		}
		for _, t := range tasks.Items {
			if t.InstrumentID == id {
				return apperr.State("仪器被进行中任务占用，禁止停用")
			}
		}
		from := string(m.Status)
		m.Status = domain.ActiveStatusDisabled
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Instruments.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityInstrument, m.ID,
			audit.ActionDisable, actor, from, string(m.Status), nil)
	})
	return out, err
}

// CreateCertReq 登记校准证书请求。
type CreateCertReq struct {
	CertNo    string `json:"cert_no"`
	IssuedAt  string `json:"issued_at"`
	ExpiresAt string `json:"expires_at"`
}

// AddCert 登记校准证书。
func (s *InstrumentService) AddCert(ctx context.Context, actor, instrumentID string, req CreateCertReq) (*domain.CalibrationCert, error) {
	if err := domain.RequireCode("证书编号", req.CertNo); err != nil {
		return nil, err
	}
	issued, err := domain.ParseTime("签发日期", req.IssuedAt)
	if err != nil {
		return nil, err
	}
	expires, err := domain.ParseTime("到期日期", req.ExpiresAt)
	if err != nil {
		return nil, err
	}
	if err := domain.CheckTimeRange("签发日期", issued, "到期日期", expires); err != nil {
		return nil, err
	}
	now := s.d.Clk.Now()
	m := &domain.CalibrationCert{
		ID: ids.New("cert"), InstrumentID: instrumentID, CertNo: req.CertNo,
		IssuedAt: issued, ExpiresAt: expires, Status: domain.CertValid,
		Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err = s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		inst, err := r.Instruments.Get(ctx, instrumentID)
		if err != nil {
			return err
		}
		if inst.Status != domain.ActiveStatusActive {
			return apperr.State("仪器已停用，禁止登记证书")
		}
		if err := r.Certs.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityCert, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status),
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// ListCerts 查询仪器证书列表。
func (s *InstrumentService) ListCerts(ctx context.Context, instrumentID string) ([]domain.CalibrationCert, error) {
	if _, err := s.d.Tx.Read().Instruments.Get(ctx, instrumentID); err != nil {
		return nil, err
	}
	return s.d.Tx.Read().Certs.ListByInstrument(ctx, instrumentID)
}

// RevokeCert 吊销校准证书。
func (s *InstrumentService) RevokeCert(ctx context.Context, actor, certID string, version int) (*domain.CalibrationCert, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.CalibrationCert
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Certs.Get(ctx, certID)
		if err != nil {
			return err
		}
		if err := domain.CheckCertTransition(m.Status, domain.CertRevoked); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.CertRevoked
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Certs.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityCert, m.ID,
			audit.ActionRevoke, actor, from, string(m.Status), nil)
	})
	return out, err
}
