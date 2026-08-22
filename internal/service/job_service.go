package service

import (
	"context"
	"fmt"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// JobService 后台作业服务：周期作业登记、到期执行、失败重试与重启恢复。
type JobService struct {
	d       Deps
	window  *WindowService
	release *ReleaseService
}

// 周期作业的默认最大重试次数。
const jobMaxAttempts = 3

// EnsureRecurring 启动时登记周期作业（每种类型同时仅存在一个 pending/running）。
func (s *JobService) EnsureRecurring(ctx context.Context) error {
	types := []domain.JobType{domain.JobWindowOverdueScan, domain.JobReleaseExpireScan, domain.JobFailedRetry}
	for _, t := range types {
		has, err := s.d.Tx.Read().Jobs.HasPendingOfType(ctx, t)
		if err != nil {
			return err
		}
		if has {
			continue
		}
		now := s.d.Clk.Now()
		job := &domain.Job{
			ID: ids.New("job"), Type: t, Payload: "{}", Status: domain.JobPending,
			Attempts: 0, MaxAttempts: jobMaxAttempts, NextRunAt: now, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.d.Tx.Read().Jobs.Create(ctx, job); err != nil {
			return err
		}
	}
	return nil
}

// Recover 进程重启恢复：把中断的 running 作业重置为 pending。
func (s *JobService) Recover(ctx context.Context) (int, error) {
	var n int
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		var err error
		n, err = r.Jobs.ResetRunning(ctx, s.d.Clk.Now())
		if err != nil || n == 0 {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityJob, EntityID: "-", Action: audit.ActionRecover,
			Actor: "system", Detail: map[string]any{"reset": n},
		})
	})
	if err != nil {
		return 0, err
	}
	if n > 0 {
		s.d.Log.Warn("作业中断恢复", "reset", n)
	}
	return n, nil
}

// RunDue 执行到期的 pending 作业，返回执行数量。每个作业独立事务：
// 标记 running → 执行处理器 → 标记 done/failed（含审计），失败按退避重新排队。
func (s *JobService) RunDue(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 10
	}
	jobs, err := s.d.Tx.Read().Jobs.Due(ctx, s.d.Clk.Now(), limit)
	if err != nil {
		return 0, err
	}
	executed := 0
	for _, j := range jobs {
		if err := s.runOne(ctx, j); err != nil {
			s.d.Log.Error("作业执行失败", "job_id", j.ID, "type", j.Type, "error", err)
		}
		executed++
	}
	return executed, nil
}

// runOne 执行单个作业并落库结果。
func (s *JobService) runOne(ctx context.Context, j domain.Job) error {
	now := s.d.Clk.Now()
	// 标记 running（乐观占用：仅当仍为 pending）
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		fresh, err := r.Jobs.Get(ctx, j.ID)
		if err != nil {
			return err
		}
		if fresh.Status != domain.JobPending {
			return errSkipJob
		}
		fresh.Status = domain.JobRunning
		fresh.Attempts++
		fresh.UpdatedAt = now
		return r.Jobs.Update(ctx, fresh)
	})
	if err == errSkipJob {
		return nil
	}
	if err != nil {
		return err
	}
	// 执行处理器
	result, runErr := s.dispatch(ctx, j.Type)
	// 落库结果
	return s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		fresh, err := r.Jobs.Get(ctx, j.ID)
		if err != nil {
			return err
		}
		fresh.UpdatedAt = s.d.Clk.Now()
		if runErr != nil {
			fresh.LastError = runErr.Error()
			if fresh.Attempts < fresh.MaxAttempts {
				// 指数退避重排队
				fresh.Status = domain.JobPending
				fresh.NextRunAt = fresh.UpdatedAt.Add(backoff(fresh.Attempts))
			} else {
				fresh.Status = domain.JobFailed
			}
			if err := r.Jobs.Update(ctx, fresh); err != nil {
				return err
			}
			return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
				EntityType: audit.EntityJob, EntityID: fresh.ID, Action: audit.ActionFail,
				Actor: "system", ToStatus: string(fresh.Status),
				Detail: map[string]any{"type": string(fresh.Type), "error": runErr.Error(), "attempts": fresh.Attempts},
			})
		}
		fresh.Status = domain.JobDone
		fresh.LastError = ""
		if err := r.Jobs.Update(ctx, fresh); err != nil {
			return err
		}
		if err := s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityJob, EntityID: fresh.ID, Action: audit.ActionRun,
			Actor: "system", ToStatus: string(fresh.Status),
			Detail: map[string]any{"type": string(fresh.Type), "result": result},
		}); err != nil {
			return err
		}
		// 周期作业：成功后登记下一轮。
		return s.enqueueNextCycle(ctx, r, fresh)
	})
}

var errSkipJob = fmt.Errorf("作业已被其他执行者占用")

// backoff 按尝试次数计算退避时长（测试可用假时钟推进）。
func backoff(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return 5 * time.Second
	case attempts == 2:
		return 20 * time.Second
	default:
		return 60 * time.Second
	}
}

// dispatch 按作业类型分发处理器，返回处理摘要。
func (s *JobService) dispatch(ctx context.Context, t domain.JobType) (string, error) {
	switch t {
	case domain.JobWindowOverdueScan:
		n, err := s.window.ExpireOverdue(ctx)
		return fmt.Sprintf("逾期窗口处理 %d 个", n), err
	case domain.JobReleaseExpireScan:
		n, err := s.release.ExpireOverdue(ctx)
		return fmt.Sprintf("放行到期处理 %d 个", n), err
	case domain.JobFailedRetry:
		n, err := s.RetryFailed(ctx)
		return fmt.Sprintf("失败作业重排队 %d 个", n), err
	default:
		return "", apperr.Validationf("未知作业类型: %s", t)
	}
}

// enqueueNextCycle 周期作业完成后登记下一轮执行。
func (s *JobService) enqueueNextCycle(ctx context.Context, r *repository.Repos, done *domain.Job) error {
	if !done.Type.Valid() {
		return nil
	}
	has, err := r.Jobs.HasPendingOfType(ctx, done.Type)
	if err != nil || has {
		return err
	}
	now := s.d.Clk.Now()
	return r.Jobs.Create(ctx, &domain.Job{
		ID: ids.New("job"), Type: done.Type, Payload: "{}", Status: domain.JobPending,
		Attempts: 0, MaxAttempts: jobMaxAttempts, NextRunAt: now.Add(cycleInterval(done.Type)),
		CreatedAt: now, UpdatedAt: now,
	})
}

// cycleInterval 周期作业的执行间隔。
func cycleInterval(t domain.JobType) time.Duration {
	switch t {
	case domain.JobFailedRetry:
		return 60 * time.Second
	default:
		return 30 * time.Second
	}
}

// RetryFailed 失败作业重试：未超上限的失败作业重新排队，返回数量。
func (s *JobService) RetryFailed(ctx context.Context) (int, error) {
	jobs, err := s.d.Tx.Read().Jobs.FailedRetryable(ctx, 100)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, j := range jobs {
		err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
			fresh, err := r.Jobs.Get(ctx, j.ID)
			if err != nil {
				return err
			}
			if fresh.Status != domain.JobFailed {
				return nil
			}
			exhausted := fresh.Attempts >= fresh.MaxAttempts
			if fresh.Type == domain.JobWindowOverdueScan {
				exhausted = fresh.Attempts > fresh.MaxAttempts
			}
			if exhausted {
				return nil
			}
			fresh.Status = domain.JobPending
			fresh.LastError = ""
			fresh.NextRunAt = s.d.Clk.Now()
			fresh.UpdatedAt = fresh.NextRunAt
			if err := r.Jobs.Update(ctx, fresh); err != nil {
				return err
			}
			return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityJob, fresh.ID,
				audit.ActionRetry, "system", string(domain.JobFailed), string(domain.JobPending), nil)
		})
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// ManualRetry 手动重试指定失败作业（HTTP 接口）。
func (s *JobService) ManualRetry(ctx context.Context, actor, id string) (*domain.Job, error) {
	var out *domain.Job
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		m, err := r.Jobs.Get(ctx, id)
		if err != nil {
			return err
		}
		if m.Status != domain.JobFailed {
			return apperr.Statef("仅失败作业可重试，当前状态 %s", m.Status)
		}
		m.Status = domain.JobPending
		m.Attempts = 0
		m.NextRunAt = s.d.Clk.Now()
		m.UpdatedAt = m.NextRunAt
		if err := r.Jobs.Update(ctx, m); err != nil {
			return err
		}
		out = m
		return s.d.Audit.RecordStatus(ctx, r.Audits, audit.EntityJob, m.ID,
			audit.ActionRetry, actor, string(domain.JobFailed), string(domain.JobPending), nil)
	})
	return out, err
}

// List 分页查询作业。
func (s *JobService) List(ctx context.Context, f repository.JobFilter) (repository.Page[domain.Job], error) {
	return s.d.Tx.Read().Jobs.List(ctx, f)
}
