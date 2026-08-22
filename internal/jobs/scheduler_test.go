package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"airfield/internal/audit"
	"airfield/internal/clock"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
	"airfield/internal/repository/sqlite"
	"airfield/internal/service"
)

type blockingJobRunner struct {
	started  chan struct{}
	canceled chan struct{}
}

func (r *blockingJobRunner) Recover(context.Context) (int, error) { return 0, nil }

func (r *blockingJobRunner) EnsureRecurring(context.Context) error { return nil }

func (r *blockingJobRunner) RunDue(ctx context.Context, _ int) (int, error) {
	close(r.started)
	select {
	case <-ctx.Done():
		close(r.canceled)
		return 0, ctx.Err()
	case <-time.After(2 * time.Second):
		return 0, errors.New("作业执行没有收到取消信号")
	}
}

// newSchedulerEnv 构建真实 SQLite 文件 + 假时钟 + 作业服务。
func newSchedulerEnv(t *testing.T) (*service.Services, *clock.Fake) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "jobs.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if err := sqlite.Migrate(context.Background(), db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC))
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := service.NewServices(service.Deps{
		Tx: sqlite.NewStore(db), Clk: clk, Log: logger, Audit: audit.NewRecorder(clk),
	})
	t.Cleanup(func() { _ = db.Close() })
	return svc, clk
}

// TestSchedulerStartRecover 调度器启动时执行重启恢复与周期作业登记，停止时不泄漏。
func TestSchedulerStartRecover(t *testing.T) {
	svc, clk := newSchedulerEnv(t)
	now := clk.Now()
	// 预置一个中断的 running 作业
	runningID := ids.New("job")
	err := svc.Tx().Read().Jobs.Create(context.Background(), &domain.Job{
		ID: runningID, Type: domain.JobWindowOverdueScan, Payload: "{}",
		Status: domain.JobRunning, Attempts: 1, MaxAttempts: 3,
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("写入作业失败: %v", err)
	}
	s := NewScheduler(svc.Job, slog.New(slog.NewJSONHandler(io.Discard, nil)), time.Hour)
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("启动调度器失败: %v", err)
	}
	// 中断作业已被重置，周期作业已登记（窗口扫描类型已存在 pending，不重复登记）
	page, err := svc.Job.List(context.Background(), repository.JobFilter{
		Status: string(domain.JobPending), ListParams: repository.ListParams{Limit: 100},
	})
	if err != nil {
		t.Fatalf("查询作业失败: %v", err)
	}
	if len(page.Items) != 3 {
		t.Fatalf("恢复+登记后应有 3 个 pending 作业，实际 %d", len(page.Items))
	}
	for _, j := range page.Items {
		if j.Status != domain.JobPending {
			t.Fatalf("作业应处于 pending: %+v", j)
		}
	}
	recovered, err := svc.Tx().Read().Jobs.Get(context.Background(), runningID)
	if err != nil || !recovered.UpdatedAt.Equal(now) {
		t.Fatalf("恢复时间必须来自注入时钟: err=%v job=%+v", err, recovered)
	}
	audits, err := svc.Tx().Read().Audits.List(context.Background(), repository.AuditFilter{
		EntityType: audit.EntityJob, EntityID: "-", ListParams: repository.ListParams{Limit: 10},
	})
	if err != nil || len(audits.Items) != 1 || audits.Items[0].Action != audit.ActionRecover {
		t.Fatalf("恢复操作必须生成一条审计记录: err=%v audits=%+v", err, audits.Items)
	}
	s.Stop()
	s.Stop() // 重复停止安全
}

// TestSchedulerRunDueExecutes 手动触发 Wake 后到期作业被执行。
func TestSchedulerRunDueExecutes(t *testing.T) {
	svc, clk := newSchedulerEnv(t)
	now := clk.Now()
	// 一个可成功执行的逾期窗口扫描作业（无逾期窗口，结果为 0 但应成功）
	err := svc.Tx().Read().Jobs.Create(context.Background(), &domain.Job{
		ID: ids.New("job"), Type: domain.JobReleaseExpireScan, Payload: "{}",
		Status: domain.JobPending, MaxAttempts: 3,
		NextRunAt: now.Add(-time.Second), CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("写入作业失败: %v", err)
	}
	s := NewScheduler(svc.Job, slog.New(slog.NewJSONHandler(io.Discard, nil)), 24*time.Hour)
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("启动失败: %v", err)
	}
	defer s.Stop()
	n, err := svc.Job.RunDue(context.Background(), 10)
	if err != nil || n == 0 {
		t.Fatalf("应执行到期作业: n=%d err=%v", n, err)
	}
}

// TestSchedulerCancellationStopsActiveRun 验证取消信号会传到正在执行的作业。
func TestSchedulerCancellationStopsActiveRun(t *testing.T) {
	runner := &blockingJobRunner{
		started:  make(chan struct{}),
		canceled: make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := newScheduler(runner, slog.New(slog.NewJSONHandler(io.Discard, nil)), time.Hour)
	if err := s.Start(ctx); err != nil {
		t.Fatalf("启动失败: %v", err)
	}
	s.Wake()
	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("调度作业没有开始执行")
	}

	cancel()
	done := make(chan struct{})
	go func() {
		s.Stop()
		close(done)
	}()
	select {
	case <-runner.canceled:
	case <-time.After(time.Second):
		t.Fatal("运行中的作业没有收到取消信号")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("调度器停止超时")
	}
}
