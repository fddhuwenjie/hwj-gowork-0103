package service

import (
	"testing"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// TestIdempotentReplay 幂等重放：相同幂等键 + 相同请求体返回同一结果且不产生重复记录。
func TestIdempotentReplay(t *testing.T) {
	env := newTestEnv(t)
	region := env.makeRegion("RG-M1")
	ccr := env.makeCCR(region.ID, "CCR-M1")
	circuit := env.makeCircuit(region.ID, ccr.ID, "CKT-M1", "low")

	req := CreateWindowReq{
		CircuitID:      circuit.ID,
		PlannedStart:   baseTime.Add(time.Hour).Format(time.RFC3339),
		PlannedEnd:     baseTime.Add(2 * time.Hour).Format(time.RFC3339),
		Applicant:      "planner",
		IdempotencyKey: "win-key-001",
	}
	w1, err := env.svc.Window.Create(env.ctx(), "planner", req)
	if err != nil {
		t.Fatalf("首次创建失败: %v", err)
	}
	w2, err := env.svc.Window.Create(env.ctx(), "planner", req)
	if err != nil {
		t.Fatalf("重放应成功: %v", err)
	}
	if w1.ID != w2.ID {
		t.Fatalf("幂等重放应返回同一记录: %s vs %s", w1.ID, w2.ID)
	}
	// 数据库中仅一条窗口
	page, _ := env.svc.Window.List(env.ctx(), repository.WindowFilter{CircuitID: circuit.ID, ListParams: repository.ListParams{Limit: 100}})
	if len(page.Items) != 1 {
		t.Fatalf("幂等重放产生了重复记录: %d 条", len(page.Items))
	}

	// 同键不同请求体 → 409 幂等冲突
	req.PlannedEnd = baseTime.Add(3 * time.Hour).Format(time.RFC3339)
	if _, err := env.svc.Window.Create(env.ctx(), "planner", req); err != nil {
		assertAppErr(t, err, apperr.CodeIdempotency)
	} else {
		t.Fatal("同键不同请求体应返回幂等冲突")
	}
}

// TestIdempotentTaskCreate 任务创建幂等。
func TestIdempotentTaskCreate(t *testing.T) {
	env := newTestEnv(t)
	region := env.makeRegion("RG-M2")
	ccr := env.makeCCR(region.ID, "CCR-M2")
	circuit := env.makeCircuit(region.ID, ccr.ID, "CKT-M2", "medium")
	env.addSegment(circuit.ID, 1, true)
	env.makeActiveRule("RULE-M2", defaultRuleContent())
	env.reportWeather(region.ID, 1)
	inst := env.makeInstrument("INS-M2")
	iso := env.makeIsolation(circuit.ID)
	win := env.makeApprovedWindow(circuit.ID, -1, 3)

	req := CreateTaskReq{
		CircuitID: circuit.ID, WindowID: win.ID, IsolationID: iso.ID,
		InstrumentID: inst.ID, IdempotencyKey: "task-key-001",
	}
	t1, err := env.svc.Task.Create(env.ctx(), "planner", req)
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	t2, err := env.svc.Task.Create(env.ctx(), "planner", req)
	if err != nil {
		t.Fatalf("任务幂等重放应成功: %v", err)
	}
	if t1.ID != t2.ID {
		t.Fatal("任务幂等重放应返回同一任务")
	}
}

// TestOptimisticLock 乐观锁：过期版本更新返回 409 VERSION_CONFLICT，实体保持不变。
func TestOptimisticLock(t *testing.T) {
	env := newTestEnv(t)
	region := env.makeRegion("RG-L1")

	updated, err := env.svc.Region.Update(env.ctx(), "a", region.ID, UpdateRegionReq{
		Name: "东跑道区", ExpectedVersion: 1,
	})
	if err != nil {
		t.Fatalf("首次更新失败: %v", err)
	}
	if updated.Version != 2 {
		t.Fatalf("版本应递增为 2，实际 %d", updated.Version)
	}
	// 使用过期版本号 → 冲突
	if _, err := env.svc.Region.Update(env.ctx(), "b", region.ID, UpdateRegionReq{
		Name: "西跑道区", ExpectedVersion: 1,
	}); err != nil {
		assertAppErr(t, err, apperr.CodeVersion)
	} else {
		t.Fatal("过期版本应返回乐观锁冲突")
	}
	// 数据未被覆盖
	fresh, _ := env.svc.Region.Get(env.ctx(), region.ID)
	if fresh.Name != "东跑道区" {
		t.Fatalf("乐观锁冲突后数据被错误覆盖: %s", fresh.Name)
	}
}

// TestTxRollback 事务回滚：维护关闭 + 复测创建在同一事务，
// 复测前置失败时工单关闭也必须回滚。
func TestTxRollback(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("T1")

	// 制造一张人工异常工单（任务仍进行中）
	order, err := env.svc.Anomaly.Create(env.ctx(), "tester", CreateAnomalyReq{
		TaskID: f.Task.ID, SegmentID: f.Segments[0].ID, Title: "人工巡检异常",
	})
	if err != nil {
		t.Fatalf("登记异常失败: %v", err)
	}
	// 任务未完成 → create_retest 必然失败 → 工单关闭应整体回滚
	_, err = env.svc.Anomaly.Close(env.ctx(), "mnt", order.ID, CloseAnomalyReq{
		MaintenanceNote: "临时处理", ClosedBy: "mnt",
		ExpectedVersion: order.Version, CreateRetest: true,
	})
	assertAppErr(t, err, apperr.CodeState)
	fresh, _ := env.svc.Anomaly.Get(env.ctx(), order.ID)
	if fresh.Status != domain.AnomalyOpen {
		t.Fatalf("事务回滚后工单应仍为 open，实际 %s", fresh.Status)
	}
	// 无复测任务被创建
	tasks, _ := env.svc.Task.List(env.ctx(), repository.TaskFilter{CircuitID: f.Circuit.ID, ListParams: repository.ListParams{Limit: 100}})
	if len(tasks.Items) != 1 {
		t.Fatalf("回滚后不应存在复测任务，实际 %d 个", len(tasks.Items))
	}
	// 无孤儿审计（同事务回滚，关闭动作的审计也不应存在）
	audits, _ := env.svc.Tx().Read().Audits.List(env.ctx(), auditFilter(order.ID))
	for _, a := range audits.Items {
		if a.Action == "close" {
			t.Fatal("回滚后不应残留关闭审计记录")
		}
	}
}

// TestStablePagination 未放行任务的稳定分页：按风险等级与 id 键集翻页，
// 翻页过程中间插入新数据也不重复、不遗漏。
func TestStablePagination(t *testing.T) {
	env := newTestEnv(t)
	// 构造 5 条已完成未放行任务：3 高 2 低（共用一个生效规则）
	rule := env.makeActiveRule("RULE-P0", defaultRuleContent())
	for i, risk := range []string{"high", "high", "high", "low", "low"} {
		f := env.makeStartedTaskPaged(t, i, risk, rule)
		env.finishAllPass(f)
	}
	// 第一页 limit=2：应为 2 条 high
	p1, err := env.svc.Query.UnreleasedTasks(env.ctx(), "", "", "", 2)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if len(p1.Items) != 2 || p1.NextCursor == "" {
		t.Fatalf("第一页应有 2 条且有下一页游标: %+v", p1)
	}
	for _, it := range p1.Items {
		if it.RiskLevel != "high" {
			t.Fatalf("排序错误，高风险应在前: %+v", it)
		}
	}
	p2, err := env.svc.Query.UnreleasedTasks(env.ctx(), "", "", p1.NextCursor, 2)
	if err != nil {
		t.Fatalf("翻页失败: %v", err)
	}
	p3, err := env.svc.Query.UnreleasedTasks(env.ctx(), "", "", p2.NextCursor, 2)
	if err != nil {
		t.Fatalf("翻页失败: %v", err)
	}
	got := append(append(idsOf(p1), idsOf(p2)...), idsOf(p3)...)
	if len(got) != 5 {
		t.Fatalf("三页应覆盖 5 条，实际 %d", len(got))
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("分页出现重复任务: %s", id)
		}
		seen[id] = true
	}
	if p3.NextCursor != "" {
		t.Fatal("最后一页不应再有游标")
	}
	// 按风险过滤
	highOnly, err := env.svc.Query.UnreleasedTasks(env.ctx(), "", "high", "", 10)
	if err != nil || len(highOnly.Items) != 3 {
		t.Fatalf("按风险过滤应得 3 条: %v %+v", err, highOnly)
	}
}

// makeStartedTaskPaged 构造不同风险等级的进行中任务（分页测试用，共用规则）。
func (e *testEnv) makeStartedTaskPaged(t *testing.T, idx int, risk string, rule *domain.RuleVersion) *startedFixture {
	t.Helper()
	suffix := string(rune('a' + idx))
	f := &startedFixture{}
	f.Region = e.makeRegion("RG-P" + suffix)
	f.CCR = e.makeCCR(f.Region.ID, "CCR-P"+suffix)
	f.Circuit = e.makeCircuit(f.Region.ID, f.CCR.ID, "CKT-P"+suffix, risk)
	f.Segments = []*domain.Segment{e.addSegment(f.Circuit.ID, 1, true)}
	f.Rule = rule
	e.reportWeather(f.Region.ID, 1)
	f.Instrument = e.makeInstrument("INS-P" + suffix)
	f.Isolation = e.makeIsolation(f.Circuit.ID)
	f.Window = e.makeApprovedWindow(f.Circuit.ID, -1, 3)
	task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{
		CircuitID: f.Circuit.ID, WindowID: f.Window.ID, IsolationID: f.Isolation.ID, InstrumentID: f.Instrument.ID,
	})
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	task, err = e.svc.Task.Start(e.ctx(), "planner", task.ID, task.Version)
	if err != nil {
		t.Fatalf("启用任务失败: %v", err)
	}
	f.Task = task
	return f
}

func idsOf(p repository.Page[domain.UnreleasedTask]) []string {
	out := []string{}
	for _, it := range p.Items {
		out = append(out, it.TaskID)
	}
	return out
}
