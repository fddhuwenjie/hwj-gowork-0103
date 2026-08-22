package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// TestRestartRecovery 关闭后使用同一数据库文件重启：
// 业务数据可恢复，中断的 running 作业被重置为 pending 并可继续执行。
func TestRestartRecovery(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "restart.db")
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)

	// 第一次启动：写入区域与一个"运行中"作业，随后模拟崩溃关闭
	db1, err := Open(dbPath)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if err := Migrate(ctx, db1); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	regionID := ids.New("rg")
	store1 := NewStore(db1)
	err = store1.WithinTx(ctx, func(r *repository.Repos) error {
		return r.Regions.Create(ctx, &domain.Region{
			ID: regionID, Code: "RG-R1", Name: "东跑道区",
			Status: domain.ActiveStatusActive, Version: 1, CreatedAt: now, UpdatedAt: now,
		})
	})
	if err != nil {
		t.Fatalf("写入区域失败: %v", err)
	}
	runningJob := &domain.Job{
		ID: ids.New("job"), Type: domain.JobWindowOverdueScan, Payload: "{}",
		Status: domain.JobRunning, Attempts: 1, MaxAttempts: 3,
		NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store1.Read().Jobs.Create(ctx, runningJob); err != nil {
		t.Fatalf("写入作业失败: %v", err)
	}
	if err := db1.Close(); err != nil {
		t.Fatalf("关闭数据库失败: %v", err)
	}

	// 第二次启动：同一文件，数据与作业状态恢复
	db2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("重启打开数据库失败: %v", err)
	}
	defer func() { _ = db2.Close() }()
	if err := Migrate(ctx, db2); err != nil {
		t.Fatalf("重启迁移失败: %v", err)
	}
	store2 := NewStore(db2)
	region, err := store2.Read().Regions.Get(ctx, regionID)
	if err != nil {
		t.Fatalf("重启后读取区域失败: %v", err)
	}
	if region.Code != "RG-R1" || region.Name != "东跑道区" {
		t.Fatalf("重启后数据不一致: %+v", region)
	}
	// 作业仍为 running（持久化状态），Recover 后重置为 pending
	job, err := store2.Read().Jobs.Get(ctx, runningJob.ID)
	if err != nil || job.Status != domain.JobRunning {
		t.Fatalf("重启后作业应保持 running: %v %+v", err, job)
	}
	recoveredAt := now.Add(6 * time.Hour)
	n, err := store2.Read().Jobs.ResetRunning(ctx, recoveredAt)
	if err != nil || n != 1 {
		t.Fatalf("应重置 1 个中断作业: n=%d err=%v", n, err)
	}
	job, _ = store2.Read().Jobs.Get(ctx, runningJob.ID)
	if job.Status != domain.JobPending {
		t.Fatalf("恢复后作业应为 pending，实际 %s", job.Status)
	}
	if !job.UpdatedAt.Equal(recoveredAt) {
		t.Fatalf("恢复时间必须使用调用方提供的时钟，实际 %s", job.UpdatedAt)
	}
	// 到期作业可被领取执行
	due, err := store2.Read().Jobs.Due(ctx, now.Add(time.Minute), 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("恢复后到期作业应可见: %v %d", err, len(due))
	}
}

// TestOpenRejectsMemory 数据库路径必须是文件，拒绝内存模式。
func TestOpenRejectsMemory(t *testing.T) {
	if _, err := Open(":memory:"); err == nil {
		t.Fatal(":memory: 应被拒绝")
	}
	if _, err := Open("file:x?mode=memory"); err == nil {
		t.Fatal("mode=memory 应被拒绝")
	}
}
