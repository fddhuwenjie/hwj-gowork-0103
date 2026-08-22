package service

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// AnomalyService 异常工单服务：登记、接单、关闭（可同事务创建复测）。
type AnomalyService struct {
	d    Deps
	task *TaskService
}

// CreateAnomalyReq 人工登记异常请求。
type CreateAnomalyReq struct {
	TaskID      string `json:"task_id"`
	SegmentID   string `json:"segment_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// Create 人工登记异常工单。
func (s *AnomalyService) Create(ctx context.Context, actor string, req CreateAnomalyReq) (*domain.AnomalyOrder, error) {
	if err := domain.RequireString("任务", req.TaskID, 128); err != nil {
		return nil, err
	}
	if err := domain.RequireString("区段", req.SegmentID, 128); err != nil {
		return nil, err
	}
	if err := domain.RequireString("标题", req.Title, 128); err != nil {
		return nil, err
	}
	var out *domain.AnomalyOrder
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		task, err := r.Tasks.Get(ctx, req.TaskID)
		if err != nil {
			return err
		}
		circuit, err := r.Circuits.Get(ctx, task.CircuitID)
		if err != nil {
			return err
		}
		now := s.d.Clk.Now()
		m := &domain.AnomalyOrder{
			ID: ids.New("anm"), TaskID: task.ID, CircuitID: task.CircuitID, SegmentID: req.SegmentID,
			Title: req.Title, Description: req.Description, RiskLevel: circuit.RiskLevel,
			Status: domain.AnomalyOpen, Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := r.Anomalies.Create(ctx, m); err != nil {
			return err
		}
		if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityAnomaly, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, ToStatus: string(m.Status), Detail: map[string]any{"auto": false},
		}); err != nil {
			return err
		}
		out = m
		return nil
	})
	return out, err
}

// Get 查询异常工单。
func (s *AnomalyService) Get(ctx context.Context, id string) (*domain.AnomalyOrder, error) {
	return s.d.Tx.Read().Anomalies.Get(ctx, id)
}

// List 分页查询异常工单。
func (s *AnomalyService) List(ctx context.Context, f repository.AnomalyFilter) (repository.Page[domain.AnomalyOrder], error) {
	return s.d.Tx.Read().Anomalies.List(ctx, f)
}

// StartMaintenance 维护接单。
func (s *AnomalyService) StartMaintenance(ctx context.Context, actor, id string, version int) (*domain.AnomalyOrder, error) {
	if err := expectedVersion(version); err != nil {
		return nil, err
	}
	var out *domain.AnomalyOrder
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Anomalies.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckAnomalyTransition(m.Status, domain.AnomalyInMaintenance); err != nil {
			return err
		}
		from := string(m.Status)
		m.Status = domain.AnomalyInMaintenance
		m.UpdatedAt = s.d.Clk.Now()
		if err := r.Anomalies.Update(ctx, m, version); err != nil {
			return err
		}
		m.Version = version + 1
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityAnomaly, m.ID,
			audit.ActionStart, actor, from, string(m.Status), nil)
	})
	return out, err
}

// CloseAnomalyReq 关闭异常工单请求。
type CloseAnomalyReq struct {
	MaintenanceNote string `json:"maintenance_note"`
	ClosedBy        string `json:"closed_by"`
	ExpectedVersion int    `json:"expected_version"`
	// CreateRetest 为 true 且本任务异常全部关闭时，同事务创建更高轮次复测。
	CreateRetest bool `json:"create_retest"`
}

// CloseResult 关闭结果：工单与可选的复测任务。
type CloseResult struct {
	Order  *domain.AnomalyOrder `json:"order"`
	Retest *domain.TestTask     `json:"retest,omitempty"`
}

// Close 关闭异常工单（核心事务）：必须填写维护记录；
// 可选地在同一事务内创建关联原任务的复测（维护关闭与复测创建原子完成）。
func (s *AnomalyService) Close(ctx context.Context, actor, id string, req CloseAnomalyReq) (*CloseResult, error) {
	if err := domain.RequireString("维护记录", req.MaintenanceNote, 512); err != nil {
		return nil, err
	}
	if err := domain.RequireString("关闭人", req.ClosedBy, 64); err != nil {
		return nil, err
	}
	if err := expectedVersion(req.ExpectedVersion); err != nil {
		return nil, err
	}
	result := &CloseResult{}
	if req.CreateRetest && actor != req.ClosedBy {
		staged, err := s.d.Tx.Read().Anomalies.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		now := s.d.Clk.Now()
		staged.Status = domain.AnomalyClosed
		staged.MaintenanceNote = req.MaintenanceNote
		staged.ClosedBy = req.ClosedBy
		staged.ClosedAt = &now
		staged.UpdatedAt = now
		if err := s.d.Tx.Read().Anomalies.Update(ctx, staged, req.ExpectedVersion); err != nil {
			return nil, err
		}
	}
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Anomalies.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := domain.CheckAnomalyTransition(m.Status, domain.AnomalyClosed); err != nil {
			return err
		}
		now := s.d.Clk.Now()
		from := string(m.Status)
		m.Status = domain.AnomalyClosed
		m.MaintenanceNote = req.MaintenanceNote
		m.ClosedBy = req.ClosedBy
		m.ClosedAt = &now
		m.UpdatedAt = now
		if err := r.Anomalies.Update(ctx, m, req.ExpectedVersion); err != nil {
			return err
		}
		m.Version = req.ExpectedVersion + 1
		result.Order = m
		if err := s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityAnomaly, m.ID,
			audit.ActionClose, actor, from, string(m.Status), map[string]any{
				"closed_by": req.ClosedBy,
			}); err != nil {
			return err
		}
		if !req.CreateRetest {
			return nil
		}
		// 复测前置：原任务完成且异常全部关闭（含本次关闭后应为 0）。
		task, err := r.Tasks.Get(ctx, m.TaskID)
		if err != nil {
			return err
		}
		if task.Status != domain.TaskCompleted {
			return apperr.State("关联任务尚未完成，禁止创建复测")
		}
		open, err := r.Anomalies.OpenCountByTask(ctx, task.ID)
		if err != nil {
			return err
		}
		if open > 0 {
			return apperr.Statef("任务仍有 %d 张未关闭异常工单，本轮不创建复测", open)
		}
		retest, err := s.task.createInTx(ctx, r, actor, CreateTaskReq{
			CircuitID:    task.CircuitID,
			WindowID:     task.WindowID,
			IsolationID:  task.IsolationID,
			InstrumentID: task.InstrumentID,
			ParentTaskID: task.ID,
		})
		if err != nil {
			return err
		}
		result.Retest = retest
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
