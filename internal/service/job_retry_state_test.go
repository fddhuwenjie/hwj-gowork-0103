package service

import (
	"testing"
	"time"

	"airfield/internal/domain"
	"airfield/internal/ids"
)

// TestRetryPreservesAttemptsAndBudget 复现并守护重试状态与预算持久化：
// 1) 用完预算的失败作业不应被自动重排（无论何种类型）。
// 2) 尚余一次机会的失败作业被重排时，已消耗的尝试次数必须保留，不得清零。
func TestRetryPreservesAttemptsAndBudget(t *testing.T) {
	env := newTestEnv(t)
	now := env.clk.Now()

	// 一条已用完预算的 window_overdue_scan 失败作业（attempts == max）
	exhausted := &domain.Job{
		ID: ids.New("job"), Type: domain.JobWindowOverdueScan, Payload: "{}", Status: domain.JobFailed,
		Attempts: 3, MaxAttempts: 3, LastError: "boom", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := env.svc.Tx().Read().Jobs.Create(env.ctx(), exhausted); err != nil {
		t.Fatalf("登记作业失败: %v", err)
	}
	// 一条尚余一次机会的 release_expire_scan 失败作业（attempts == max-1）
	remaining := &domain.Job{
		ID: ids.New("job"), Type: domain.JobReleaseExpireScan, Payload: "{}", Status: domain.JobFailed,
		Attempts: 2, MaxAttempts: 3, LastError: "boom", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := env.svc.Tx().Read().Jobs.Create(env.ctx(), remaining); err != nil {
		t.Fatalf("登记作业失败: %v", err)
	}

	// 触发自动重排扫描
	n, err := env.svc.Job.RetryFailed(env.ctx())
	if err != nil {
		t.Fatalf("RetryFailed 失败: %v", err)
	}
	// 只有尚余预算的作业应被重排：1 个
	if n != 1 {
		t.Fatalf("应重排 1 个尚余预算的作业，实际 %d", n)
	}

	// 用完预算的作业必须仍为 failed 且 attempts 不变
	ex, _ := env.svc.Tx().Read().Jobs.Get(env.ctx(), exhausted.ID)
	if ex.Status != domain.JobFailed {
		t.Fatalf("耗尽预算的作业不应回到 pending: %+v", ex)
	}
	if ex.Attempts != 3 {
		t.Fatalf("耗尽预算的作业 attempts 不应改变: %+v", ex)
	}

	// 尚余预算的作业回到 pending，但 attempts 必须保留为 2
	rj, _ := env.svc.Tx().Read().Jobs.Get(env.ctx(), remaining.ID)
	if rj.Status != domain.JobPending {
		t.Fatalf("尚余预算的作业应回到 pending: %+v", rj)
	}
	if rj.Attempts != 2 {
		t.Fatalf("重排后 attempts 必须保留为 2，不得清零: %+v", rj)
	}

	// 再次触发 RetryFailed：耗尽作业不应被重排（回归守护）
	n, _ = env.svc.Job.RetryFailed(env.ctx())
	if n != 0 {
		t.Fatalf("无尚余预算作业时不应重排，实际 %d", n)
	}

	// 耗尽作业在多次扫描后仍保持 failed + attempts=3（无无限重试）
	ex, _ = env.svc.Tx().Read().Jobs.Get(env.ctx(), exhausted.ID)
	if ex.Status != domain.JobFailed || ex.Attempts != 3 {
		t.Fatalf("多次扫描后耗尽作业状态/预算被篡改: %+v", ex)
	}
}

// TestRunOneFailedRetryDoesNotResetAttempts 验证 runOne 失败重排队路径
// 也不清零 attempts：尚余预算的作业失败后应保留已消耗次数继续退避重排。
func TestRunOneFailedRetryDoesNotResetAttempts(t *testing.T) {
	env := newTestEnv(t)
	now := env.clk.Now()

	// 未知类型作业必然失败，预留 2 次尝试预算
	bad := &domain.Job{
		ID: ids.New("job"), Type: "unknown_type", Payload: "{}", Status: domain.JobPending,
		Attempts: 0, MaxAttempts: 2, NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := env.svc.Tx().Read().Jobs.Create(env.ctx(), bad); err != nil {
		t.Fatalf("登记作业失败: %v", err)
	}

	// 第一次执行失败 → pending，attempts=1（保留消耗）
	if _, err := env.svc.Job.RunDue(env.ctx(), 10); err != nil {
		t.Fatalf("RunDue 失败: %v", err)
	}
	fresh, _ := env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
	if fresh.Status != domain.JobPending || fresh.Attempts != 1 {
		t.Fatalf("首次失败后应保留 attempts=1 重排队: %+v", fresh)
	}

	// 推进退避，RetryFailed 自动扫描不应改变尚余预算且已 pending 的作业
	env.clk.Add(20 * time.Second)
	n, _ := env.svc.Job.RetryFailed(env.ctx())
	if n != 0 {
		t.Fatalf("pending 作业不应被 RetryFailed 处理: %d", n)
	}
	fresh, _ = env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
	if fresh.Status != domain.JobPending || fresh.Attempts != 1 {
		t.Fatalf("RetryFailed 不应篡改 pending 作业: %+v", fresh)
	}

	// 第二次执行失败 → 达到上限 → failed，attempts=2
	if _, err := env.svc.Job.RunDue(env.ctx(), 10); err != nil {
		t.Fatalf("RunDue 失败: %v", err)
	}
	fresh, _ = env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
	if fresh.Status != domain.JobFailed || fresh.Attempts != 2 {
		t.Fatalf("超限后应为 failed 且 attempts=2: %+v", fresh)
	}

	// 已用完预算，RetryFailed 不再重排（无无限重试）
	n, _ = env.svc.Job.RetryFailed(env.ctx())
	if n != 0 {
		t.Fatalf("耗尽预算后不应被自动重排: %d", n)
	}
}

// TestAutoRetryExhaustsBudgetEndsInFailed 端到端守护：尚余一次机会的失败作业
// 被自动重排后，保留 attempts 继续消耗预算，最终耗尽进入 failed 且不再被重排。
// 这是 bug 报告第一句的核心场景：重排不得清零次数、不得无限重试。
func TestAutoRetryExhaustsBudgetEndsInFailed(t *testing.T) {
	env := newTestEnv(t)
	now := env.clk.Now()

	// 未知类型必然失败，预算 3 次
	bad := &domain.Job{
		ID: ids.New("job"), Type: "unknown_type", Payload: "{}", Status: domain.JobPending,
		Attempts: 0, MaxAttempts: 3, NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := env.svc.Tx().Read().Jobs.Create(env.ctx(), bad); err != nil {
		t.Fatalf("登记作业失败: %v", err)
	}

	// 循环：执行失败 → RetryFailed 重排 → 推进退避，直到预算耗尽。
	// 若 attempts 被清零，budget 永不耗尽，循环将超时触发 fatal。
	for round := 0; round < 6; round++ {
		env.svc.Job.RunDue(env.ctx(), 10)
		// 推进足够长时间越过任何退避
		env.clk.Add(time.Minute)
		if n, _ := env.svc.Job.RetryFailed(env.ctx()); n > 0 {
			// 尚余预算的失败作业被重排，继续下一轮
		}
		fresh, _ := env.svc.Tx().Read().Jobs.Get(env.ctx(), bad.ID)
		// attempts 单调不降：每轮最多 +1，不得回退到 0
		if fresh.Attempts > 3 {
			t.Fatalf("attempts 超过预算，预算未生效: %+v", fresh)
		}
		if fresh.Status == domain.JobFailed && fresh.Attempts == 3 {
			// 预算耗尽、终态 failed，符合预期，再扫不应重排
			if n, _ := env.svc.Job.RetryFailed(env.ctx()); n != 0 {
				t.Fatalf("终态 failed 后不应再被重排: %d", n)
			}
			return
		}
	}
	t.Fatal("6 轮后预算仍未耗尽，attempts 被清零导致无限重试")
}
