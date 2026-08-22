package service

import (
	"testing"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
)

// startedFixtureOn 构建一条已启用任务：共用传入的规则，独立的隔离/窗口/仪器。
// 同一测试库内仅允许一个生效规则，故多回路 fixture 必须共用同一规则。
func (e *testEnv) startedFixtureOn(t *testing.T, rule *domain.RuleVersion, region *domain.Region,
	ccr *domain.CCR, code, risk string) *startedFixture {
	t.Helper()
	circuit := e.makeCircuit(region.ID, ccr.ID, code, risk)
	e.addSegment(circuit.ID, 1, true)
	e.addSegment(circuit.ID, 2, true)
	iso := e.makeIsolation(circuit.ID)
	win := e.makeApprovedWindow(circuit.ID, -1, 3)
	inst := e.makeInstrument("INS-" + code)
	task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{
		CircuitID: circuit.ID, WindowID: win.ID, IsolationID: iso.ID, InstrumentID: inst.ID,
	})
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	task, err = e.svc.Task.Start(e.ctx(), "planner", task.ID, task.Version)
	if err != nil {
		t.Fatalf("启用任务失败: %v", err)
	}
	segs, err := e.svc.Circuit.ListSegments(e.ctx(), circuit.ID, true)
	if err != nil {
		t.Fatalf("查询区段失败: %v", err)
	}
	f := &startedFixture{
		Region: region, CCR: ccr, Circuit: circuit, Rule: rule,
		Instrument: inst, Isolation: iso, Window: win, Task: task,
	}
	for i := range segs {
		f.Segments = append(f.Segments, &segs[i])
	}
	return f
}

// TestReviewTaskPreservedAndConsistent 锁定送电复核关联一致性：
//  1. 同回路多轮次已完成任务时，提交所选任务必须原样保留，不得被回路最新轮次替换；
//  2. 任务与回路不一致（其他回路任务 + 当前隔离许可）必须被拒绝；
//  3. 复核批准依据提交人选择的原始任务，而非回路最新任务；
//  4. 放行任务须与复核关联任务一致（circuit/task/review 三者成链）。
func TestReviewTaskPreservedAndConsistent(t *testing.T) {
	env := newTestEnv(t)
	rule := env.makeActiveRule("RULE-PC", defaultRuleContent())
	region := env.makeRegion("RG-PC")
	ccr := env.makeCCR(region.ID, "CCR-PC")
	env.reportWeather(region.ID, 1)
	f := env.startedFixtureOn(t, rule, region, ccr, "CKT-PC", "high")

	// 第一轮：全部合格并完成（round=1, conclusion=pass）。
	done1 := env.finishAllPass(f)
	if done1.Round != 1 || done1.Conclusion != domain.ConclusionPass {
		t.Fatalf("第一轮应为 round1 pass，实际 round=%d conclusion=%s", done1.Round, done1.Conclusion)
	}

	// 创建第二轮复测（前置：原任务完成且无未关闭异常）。复测沿用原窗口/隔离/仪器。
	retestDraft, err := env.svc.Task.CreateRetest(env.ctx(), "planner", done1.ID, CreateRetestReq{})
	if err != nil {
		t.Fatalf("创建复测失败: %v", err)
	}
	if retestDraft.Round != 2 {
		t.Fatalf("复测应为 round2，实际 round=%d", retestDraft.Round)
	}
	// 启用复测（隔离仍为 isolated，窗口继承且不与自身互斥）。
	retestStarted, err := env.svc.Task.Start(env.ctx(), "planner", retestDraft.ID, retestDraft.Version)
	if err != nil {
		t.Fatalf("启用复测失败: %v", err)
	}
	// 第二轮全部合格并完成。
	for _, seg := range f.Segments {
		env.recordAndSeal(retestStarted, seg.ID, 500, 600)
		env.recordAndSeal(retestStarted, seg.ID, 1000, 700)
	}
	done2, err := env.svc.Task.Finish(env.ctx(), "planner", retestStarted.ID, retestStarted.Version)
	if err != nil {
		t.Fatalf("完成复测失败: %v", err)
	}
	if done2.Conclusion != domain.ConclusionPass {
		t.Fatalf("复测应为 pass，实际 %s", done2.Conclusion)
	}

	// 两轮均已完成、无异常：恢复隔离。
	iso, _ := env.svc.Isolation.Get(env.ctx(), f.Isolation.ID)
	iso, err = env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version)
	if err != nil {
		t.Fatalf("恢复隔离失败: %v", err)
	}

	// 断言 1：提交时选择第一轮（较旧）任务，保存后必须原样保留，不得被第二轮替换。
	review, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: done1.ID, IsolationID: iso.ID,
		Submitter: "sub-wang", CheckItems: []string{"绝缘复测合格"},
	})
	if err != nil {
		t.Fatalf("提交复核失败: %v", err)
	}
	saved, _ := env.svc.Review.Get(env.ctx(), review.ID)
	if saved.TaskID != done1.ID {
		t.Fatalf("复核任务必须原样保留第一轮任务 %s，实际被替换为 %s", done1.ID, saved.TaskID)
	}

	// 断言 3：批准依据提交人选择的原始任务（第一轮 pass），证据与复核单一致。
	approved, err := env.svc.Review.Approve(env.ctx(), "rev-zhao", review.ID, ReviewActionReq{
		Reviewer: "rev-zhao", ExpectedVersion: review.Version,
	})
	if err != nil {
		t.Fatalf("基于所选原始任务批准应成功: %v", err)
	}
	if approved.TaskID != done1.ID {
		t.Fatalf("批准后复核任务仍须为原始任务 %s，实际 %s", done1.ID, approved.TaskID)
	}

	// 断言 4：放行任务须与复核关联任务一致。
	// 复核关联 done1，放行用最新轮次 done2 → 任务不一致，拒绝。
	if _, err := env.svc.Release.Issue(env.ctx(), "duty-liu", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done2.ID, PowerReviewID: review.ID,
		IssuedBy: "duty-liu", ExpiresAt: baseTime.Add(12 * time.Hour).Format(time.RFC3339),
	}); err == nil {
		t.Fatal("放行任务与复核关联任务不一致时应被拒绝")
	}
	// 复核关联 done1 非最新轮次，即便用 done1 放行也被拒绝（latest!=请求任务）。
	if _, err := env.svc.Release.Issue(env.ctx(), "duty-liu", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done1.ID, PowerReviewID: review.ID,
		IssuedBy: "duty-liu", ExpiresAt: baseTime.Add(12 * time.Hour).Format(time.RFC3339),
	}); err == nil {
		t.Fatal("复核关联任务非回路最新轮次时，放行应被拒绝")
	}

	// 断言 2：其他回路任务与当前隔离许可组合提交必须被拒绝。
	// 用独立调光器，避免与回路 PC 的窗口互斥重叠。
	otherRegion := env.makeRegion("RG-PC2")
	otherCCR := env.makeCCR(otherRegion.ID, "CCR-PC2")
	env.reportWeather(otherRegion.ID, 1)
	other := env.startedFixtureOn(t, rule, otherRegion, otherCCR, "CKT-PC2", "medium")
	otherDone := env.finishAllPass(other)
	if _, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: otherDone.ID, IsolationID: iso.ID,
		Submitter: "sub-wang", CheckItems: []string{"x"},
	}); err == nil {
		t.Fatal("其他回路任务与当前隔离许可组合提交应被拒绝")
	} else {
		assertAppErr(t, err, apperr.CodeValidation)
	}
}

// TestReviewApproveRejectsNonPassTask 批准依据原始任务：所选任务结论非 pass 时拒绝。
func TestReviewApproveRejectsNonPassTask(t *testing.T) {
	env := newTestEnv(t)
	rule := env.makeActiveRule("RULE-NP", defaultRuleContent())
	region := env.makeRegion("RG-NP")
	ccr := env.makeCCR(region.ID, "CCR-NP")
	env.reportWeather(region.ID, 1)
	f := env.startedFixtureOn(t, rule, region, ccr, "CKT-NP", "high")

	// 区段0合格，区段1 的 1000V 不合格（80 < 100）→ 任务结论 fail。
	env.recordAndSeal(f.Task, f.Segments[0].ID, 500, 500)
	env.recordAndSeal(f.Task, f.Segments[0].ID, 1000, 600)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 500, 300)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 1000, 80)
	done, err := env.svc.Task.Finish(env.ctx(), "planner", f.Task.ID, f.Task.Version)
	if err != nil {
		t.Fatalf("完成任务失败: %v", err)
	}
	if done.Conclusion != domain.ConclusionFail {
		t.Fatalf("应为 fail，实际 %s", done.Conclusion)
	}

	// 关闭自动生成的异常工单，使隔离可恢复。
	anoms, err := env.svc.Anomaly.List(env.ctx(), anomalyByTask(done.ID))
	if err != nil || len(anoms.Items) != 1 {
		t.Fatalf("应自动生成 1 张异常工单: %v %+v", err, anoms)
	}
	order := anoms.Items[0]
	if _, err := env.svc.Anomaly.StartMaintenance(env.ctx(), "mnt-qian", order.ID, order.Version); err != nil {
		t.Fatalf("维护接单失败: %v", err)
	}
	if _, err := env.svc.Anomaly.Close(env.ctx(), "mnt-qian", order.ID, CloseAnomalyReq{
		MaintenanceNote: "更换受潮接头", ClosedBy: "mnt-qian",
		ExpectedVersion: order.Version + 1, CreateRetest: false,
	}); err != nil {
		t.Fatalf("关闭工单失败: %v", err)
	}

	iso, _ := env.svc.Isolation.Get(env.ctx(), f.Isolation.ID)
	iso, err = env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version)
	if err != nil {
		t.Fatalf("恢复隔离失败: %v", err)
	}

	// 提交所选 fail 任务：允许提交（已完成、归属本回路、隔离已恢复、无异常）。
	review, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, IsolationID: iso.ID,
		Submitter: "sub-wang", CheckItems: []string{"绝缘复测合格"},
	})
	if err != nil {
		t.Fatalf("提交复核失败: %v", err)
	}
	if review.TaskID != done.ID {
		t.Fatalf("复核任务须原样保留 %s，实际 %s", done.ID, review.TaskID)
	}

	// 批准必须拒绝：所选原始任务结论为 fail。
	if _, err := env.svc.Review.Approve(env.ctx(), "rev-zhao", review.ID, ReviewActionReq{
		Reviewer: "rev-zhao", ExpectedVersion: review.Version,
	}); err == nil {
		t.Fatal("所选原始任务结论非 pass 时，批准应被拒绝")
	} else {
		assertAppErr(t, err, apperr.CodeState)
	}
}

// TestReviewSubmitRejectsTaskCircuitMismatch 跨回路任务+隔离组合被拒绝（精确错误码）。
func TestReviewSubmitRejectsTaskCircuitMismatch(t *testing.T) {
	env := newTestEnv(t)
	rule := env.makeActiveRule("RULE-MM", defaultRuleContent())
	ra := env.makeRegion("RG-MM-A")
	ca := env.makeCCR(ra.ID, "CCR-MM-A")
	env.reportWeather(ra.ID, 1)
	rb := env.makeRegion("RG-MM-B")
	cb := env.makeCCR(rb.ID, "CCR-MM-B")
	env.reportWeather(rb.ID, 1)
	fa := env.startedFixtureOn(t, rule, ra, ca, "CKT-MM-A", "high")
	fb := env.startedFixtureOn(t, rule, rb, cb, "CKT-MM-B", "low")
	doneA := env.finishAllPass(fa)
	doneB := env.finishAllPass(fb)

	isoA, _ := env.svc.Isolation.Get(env.ctx(), fa.Isolation.ID)
	isoA, _ = env.svc.Isolation.Restore(env.ctx(), "op-zhang", isoA.ID, isoA.Version)
	isoB, _ := env.svc.Isolation.Get(env.ctx(), fb.Isolation.ID)
	isoB, _ = env.svc.Isolation.Restore(env.ctx(), "op-zhang", isoB.ID, isoB.Version)

	cases := []struct {
		name      string
		circuit   string
		task      string
		isolation string
	}{
		{"其他回路任务 + 回路A隔离", fa.Circuit.ID, doneB.ID, isoA.ID},
		{"回路A + 回路A任务 + 回路B隔离", fa.Circuit.ID, doneA.ID, isoB.ID},
		{"回路B + 回路A任务 + 回路B隔离", fb.Circuit.ID, doneA.ID, isoB.ID},
	}
	for _, c := range cases {
		_, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
			CircuitID: c.circuit, TaskID: c.task, IsolationID: c.isolation,
			Submitter: "sub-wang", CheckItems: []string{"x"},
		})
		if err == nil {
			t.Fatalf("%s：跨回路组合提交应被拒绝", c.name)
		}
		assertAppErr(t, err, apperr.CodeValidation)
	}

	// 同回路正确组合应成功，且原样保留所选任务。
	review, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
		CircuitID: fa.Circuit.ID, TaskID: doneA.ID, IsolationID: isoA.ID,
		Submitter: "sub-wang", CheckItems: []string{"x"},
	})
	if err != nil {
		t.Fatalf("同回路正确组合应可提交: %v", err)
	}
	if review.TaskID != doneA.ID {
		t.Fatalf("复核任务须原样保留 %s，实际 %s", doneA.ID, review.TaskID)
	}
}
