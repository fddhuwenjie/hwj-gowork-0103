// Package jobs 提供后台作业调度循环：
// 周期唤醒、执行到期作业，支持优雅停止与进程重启后的状态恢复。
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"airfield/internal/service"
)

type jobRunner interface {
	Recover(context.Context) (int, error)
	EnsureRecurring(context.Context) error
	RunDue(context.Context, int) (int, error)
}

// Scheduler 后台作业调度器。
type Scheduler struct {
	svc      jobRunner
	log      *slog.Logger
	interval time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wakeCh chan struct{}
}

// NewScheduler 创建调度器。interval 为调度周期。
func NewScheduler(svc *service.JobService, log *slog.Logger, interval time.Duration) *Scheduler {
	return newScheduler(svc, log, interval)
}

func newScheduler(svc jobRunner, log *slog.Logger, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &Scheduler{svc: svc, log: log, interval: interval, wakeCh: make(chan struct{}, 1)}
}

// Start 启动调度循环：先执行重启恢复与周期作业登记，再进入周期调度。
func (s *Scheduler) Start(ctx context.Context) error {
	if _, err := s.svc.Recover(ctx); err != nil {
		return err
	}
	if err := s.svc.EnsureRecurring(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.mu.Unlock()

	s.wg.Add(1)
	go s.loop(runCtx)
	return nil
}

// loop 调度主循环：定时或被动唤醒后执行到期作业。
func (s *Scheduler) loop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wakeCh:
		}
		n, err := s.svc.RunDue(ctx, 20)
		if err != nil {
			s.log.Error("执行到期作业失败", "error", err)
			continue
		}
		if n > 0 {
			s.log.Info("已执行到期作业", "count", n)
		}
	}
}

// Wake 立即唤醒一次调度（用于测试或管理操作后）。
func (s *Scheduler) Wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// Stop 停止调度循环并等待退出。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}
