package service

import (
	"testing"
	"time"

	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// TestWindowOverdueScanJob 逾期窗口扫描作业：批准窗口过期后置为 expired。
func TestWindowOverdueScanJob(t *testing.T) {
	env := newTestEnv(t)
	region := env.makeRegion("RG-J1")
	ccr := env.makeCCR(region.ID, "CCR-J1")
	circuit := env.makeCircuit(region.ID, ccr.ID, "CKT-J1", "medium")
	// 窗口完全在过去
	win := env.makeApprovedWindow(circuit.ID, -4, 2)

	n, err := env.svc.Window.ExpireOverdue(env.ctx())
	if err != nil || n != 1 {
		t.Fatalf("应处理 1 个逾期窗口: n=%d err=%v", n, err)
	}
	fresh, _ := env.svc.Window.Get(env.ctx(), win.ID)
	if fresh.Status != domain.WindowExpired {
		t.Fatalf("窗口应为 expired，实际 %s", fresh.Status)
	}
	// 幂等：再次扫描不重复处理
	n, _ = env.svc.Window.ExpireOverdue(env.ctx())
	if n != 0 {
		t.Fatalf("重复扫描不应再处理: %d", n)
	}
}

// TestReleaseExpireJob 放行到期处理作业。
func TestReleaseExpireJob(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("J2")
	done := env.finishAllPass(f)
	iso, _ := env.svc.Isolation.Get(env.ctx(), f.Isolation.ID)
	iso, _ = env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version)
	review, _ := env.svc.Review.Submit(env.ctx(), "s", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, IsolationID: iso.ID,
		Submitter: "s", CheckItems: []string{"x"},
	})
	review, _ = env.svc.Review.Approve(env.ctx(), "r", review.ID, ReviewActionReq{Reviewer: "r", ExpectedVersion: review.Version})
	rel, err := env.svc.Release.Issue(env.ctx(), "d", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, PowerReviewID: review.ID,
		IssuedBy: "d", ExpiresAt: baseTime.Add(2 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("签发放行失败: %v", err)
	}
	// 时钟推进超过截止时间
	env.clk.Add(3 * time.Hour)
	n, err := env.svc.Release.ExpireOverdue(env.ctx())
	if err != nil || n != 1 {
		t.Fatalf("应处理 1 个到期放行: n=%d err=%v", n, err)
	}
	fresh, _ := env.svc.Release.Get(env.ctx(), rel.ID)
	if fresh.Status != domain.ReleaseExpired {
		t.Fatalf("放行应为 expired，实际 %s", fresh.Status)
	}
}

// TestJobRunDueAndRetry 作业执行与失败重试：
// 未知类型作业执行失败后按退避重排队，超限进入 failed，可被重试作业重新排队。
func TestJobRunDueAndRetry(t *testing.T) {
	env := newTestEnv(t)
	now := env.clk.Now()
	// 登记一个必然失败的作业（未知类型），最多 2 次尝试
	bad := &domain.Job{
		ID: ids.New("job"), Type: "unknown_type", Payload: "{}", Status: domain.JobPending,
		MaxAttempts: 2, NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := env.svc.Tx().Read().Jobs.Create(env.ctx(), bad); err != nil {
		t.Fatalf("登记作业失败: %v", err)
	}
	// 第一次执行：失败 → pending（退避 5s）
	if _, err := env.svc.Job.RunDue(env.ctx(), 10); err != nil {
		t.Fatalf("RunDue 失败: %v", err)
	}
	fresh, _ := env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
	if fresh.Status != domain.JobPending || fresh.Attempts != 1 {
		t.Fatalf("首次失败后应重新排队: %+v", fresh)
	}
	if !fresh.NextRunAt.After(now) {
		t.Fatal("应设置退避后的下次执行时刻")
	}
	// 推进时钟越过退避，再次执行 → 达到上限 → failed
	env.clk.Add(10 * time.Second)
	if _, err := env.svc.Job.RunDue(env.ctx(), 10); err != nil {
		t.Fatalf("RunDue 失败: %v", err)
	}
	fresh, _ = env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
	if fresh.Status != domain.JobFailed || fresh.Attempts != 2 {
		t.Fatalf("超限后应为 failed: %+v", fresh)
	}
	// 失败重试扫描：attempts 已达上限，不可重排队
	n, err := env.svc.Job.RetryFailed(env.ctx())
	if err != nil {
		t.Fatalf("RetryFailed 失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("超限作业不应被重排队: %d", n)
	}
	// 手动重试：重置次数重新排队
	if _, err := env.svc.Job.ManualRetry(env.ctx(), "admin", bad.ID); err != nil {
		t.Fatalf("手动重试失败: %v", err)
	}
	fresh, _ = env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
	if fresh.Status != domain.JobPending || fresh.Attempts != 0 {
		t.Fatalf("手动重试后应重新排队: %+v", fresh)
	}
}

// TestEnsureRecurringAndCycle 周期作业登记与下一轮自登记。
func TestEnsureRecurringAndCycle(t *testing.T) {
	env := newTestEnv(t)
	if err := env.svc.Job.EnsureRecurring(env.ctx()); err != nil {
		t.Fatalf("登记周期作业失败: %v", err)
	}
	// 重复登记不产生重复
	if err := env.svc.Job.EnsureRecurring(env.ctx()); err != nil {
		t.Fatalf("重复登记失败: %v", err)
	}
	jobs, _ := env.svc.Job.List(env.ctx(), repository.JobFilter{Status: "pending", ListParams: repository.ListParams{Limit: 100}})
	if len(jobs.Items) != 3 {
		t.Fatalf("应登记 3 个周期作业，实际 %d", len(jobs.Items))
	}
	// 执行到期作业后自动登记下一轮
	if _, err := env.svc.Job.RunDue(env.ctx(), 10); err != nil {
		t.Fatalf("RunDue 失败: %v", err)
	}
	jobs, _ = env.svc.Job.List(env.ctx(), repository.JobFilter{Status: "pending", ListParams: repository.ListParams{Limit: 100}})
	if len(jobs.Items) != 3 {
		t.Fatalf("周期作业执行后应自登记下一轮: %d", len(jobs.Items))
	}
	done, _ := env.svc.Job.List(env.ctx(), repository.JobFilter{Status: "done", ListParams: repository.ListParams{Limit: 100}})
	if len(done.Items) != 3 {
		t.Fatalf("应有 3 个已完成作业，实际 %d", len(done.Items))
	}
}
