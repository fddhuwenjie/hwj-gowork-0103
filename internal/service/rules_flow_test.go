package service

import (
	"testing"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
)

// TestIllegalTransitions 非法状态转换覆盖：窗口、任务、读数、复核、放行。
func TestIllegalTransitions(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("S1")

	// 窗口重复批准
	if _, err := env.svc.Window.Approve(env.ctx(), "chief", f.Window.ID, f.Window.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("重复批准窗口应失败")
	}
	// 已批准窗口不能直接再申报
	if _, err := env.svc.Window.Submit(env.ctx(), "planner", f.Window.ID, f.Window.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("已批准窗口不允许再申报")
	}
	// 任务重复启用
	if _, err := env.svc.Task.Start(env.ctx(), "planner", f.Task.ID, f.Task.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("进行中任务不允许重复启用")
	}
	// 进行中任务不允许取消
	if _, err := env.svc.Task.Cancel(env.ctx(), "planner", f.Task.ID, f.Task.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("进行中任务不允许取消")
	}
	// 草稿规则不允许直接退役
	rule2, err := env.svc.Rule.Create(env.ctx(), "tester", CreateRuleReq{Code: "RULE-S2", Content: defaultRuleContent(), CreatedBy: "x"})
	if err != nil {
		t.Fatalf("起草规则失败: %v", err)
	}
	if _, err := env.svc.Rule.Retire(env.ctx(), "tester", rule2.ID, rule2.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("草稿规则不允许直接退役")
	}
	// 存在生效规则时禁止再启用
	if _, err := env.svc.Rule.Activate(env.ctx(), "tester", rule2.ID, rule2.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("存在生效规则时不允许再启用")
	}
}

// TestTopologySnapshotIsolatesNewSegment 跨步骤拓扑隔离：任务启用并冻结区段清单后，
// 管理员给同一回路新增区段，采集人员不得把新编号读数写进旧任务（进行中/已完成）。
// 旧任务只能接受启用快照中的区段，不随实时拓扑变化污染原轮次。
func TestTopologySnapshotIsolatesNewSegment(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("T1")

	// 任务启用后再新增一个区段（同回路、新编号），不在冻结快照内。
	newSeg := env.addSegment(f.Circuit.ID, 9, true)
	if f.Task.TopologySnapshot.ContainsSegment(newSeg.ID) {
		t.Fatalf("启用后新增区段 %s 不应在冻结快照内", newSeg.ID)
	}

	// 进行中任务采集新区段读数 → 拒绝
	if _, err := env.svc.Reading.Record(env.ctx(), "recorder", f.Task.ID, RecordReadingReq{
		SegmentID: newSeg.ID, VoltageLevel: 500, ResistanceMohm: 500, RecordedBy: "recorder",
	}); err != nil {
		assertAppErr(t, err, apperr.CodeValidation)
	} else {
		t.Fatal("启用后新增区段不得写入进行中任务")
	}

	// 快照内区段仍可正常采集并封存（回归保障，同时满足完成条件）
	env.recordAndSeal(f.Task, f.Segments[0].ID, 500, 500)
	env.recordAndSeal(f.Task, f.Segments[0].ID, 1000, 500)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 500, 500)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 1000, 500)

	// 任务完成后，迟到读数同样不得写入快照外的新区段
	done, err := env.svc.Task.Finish(env.ctx(), "planner", f.Task.ID, f.Task.Version)
	if err != nil {
		t.Fatalf("完成任务失败: %v", err)
	}
	if _, err := env.svc.Reading.Record(env.ctx(), "recorder", done.ID, RecordReadingReq{
		SegmentID: newSeg.ID, VoltageLevel: 500, ResistanceMohm: 999, RecordedBy: "recorder",
	}); err != nil {
		assertAppErr(t, err, apperr.CodeValidation)
	} else {
		t.Fatal("已完成任务同样不得接受快照外新区段的迟到读数")
	}

	// 快照内区段的迟到读数仍可归档（回归保障）
	late, err := env.svc.Reading.Record(env.ctx(), "recorder", done.ID, RecordReadingReq{
		SegmentID: f.Segments[0].ID, VoltageLevel: 1000, ResistanceMohm: 999, RecordedBy: "recorder",
	})
	if err != nil {
		t.Fatalf("快照内区段的迟到读数应可归档: %v", err)
	}
	if late.Status != domain.ReadingArchived {
		t.Fatalf("迟到读数应为 archived，实际 %s", late.Status)
	}
}

// TestVoltageProgression 分级施压级次约束：跳级、回退、重复均被拒绝。
func TestVoltageProgression(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("V1")
	seg := f.Segments[0].ID

	// 直接采集 1000V（跳过 500V）→ 拒绝
	if _, err := env.svc.Reading.Record(env.ctx(), "r", f.Task.ID, RecordReadingReq{
		SegmentID: seg, VoltageLevel: 1000, ResistanceMohm: 500, RecordedBy: "r",
	}); err != nil {
		assertAppErr(t, err, apperr.CodeConflict)
	} else {
		t.Fatal("跳级采集应被拒绝")
	}
	// 未定义级次 → 拒绝
	if _, err := env.svc.Reading.Record(env.ctx(), "r", f.Task.ID, RecordReadingReq{
		SegmentID: seg, VoltageLevel: 2500, ResistanceMohm: 500, RecordedBy: "r",
	}); err != nil {
		assertAppErr(t, err, apperr.CodeValidation)
	} else {
		t.Fatal("未定义级次应被拒绝")
	}
	// 正常采集 500V
	if _, err := env.svc.Reading.Record(env.ctx(), "r", f.Task.ID, RecordReadingReq{
		SegmentID: seg, VoltageLevel: 500, ResistanceMohm: 500, RecordedBy: "r",
	}); err != nil {
		t.Fatalf("采集 500V 失败: %v", err)
	}
	// 重复 500V → 拒绝
	if _, err := env.svc.Reading.Record(env.ctx(), "r", f.Task.ID, RecordReadingReq{
		SegmentID: seg, VoltageLevel: 500, ResistanceMohm: 600, RecordedBy: "r",
	}); err != nil {
		assertAppErr(t, err, apperr.CodeConflict)
	} else {
		t.Fatal("重复级次应被拒绝")
	}
}

// TestFinishCompleteness 任务完成前置：必测区段缺读数时禁止完成。
func TestFinishCompleteness(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("F1")
	env.recordAndSeal(f.Task, f.Segments[0].ID, 500, 500)
	env.recordAndSeal(f.Task, f.Segments[0].ID, 1000, 500)
	// 区段 2 缺全部读数
	if _, err := env.svc.Task.Finish(env.ctx(), "planner", f.Task.ID, f.Task.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("缺少读数时完成任务应被拒绝")
	}
}

// TestRuleSnapshotIsolation 版本快照隔离：任务启用后切换规则版本，
// 进行中任务的封存判定仍使用冻结的旧规则；rule-diff 查询体现两版差异。
func TestRuleSnapshotIsolation(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("R1")

	// 500V 级次采集 60MΩ：旧规则(≥50)合格
	rd, err := env.svc.Reading.Record(env.ctx(), "r", f.Task.ID, RecordReadingReq{
		SegmentID: f.Segments[0].ID, VoltageLevel: 500, ResistanceMohm: 60, RecordedBy: "r",
	})
	if err != nil {
		t.Fatalf("采集失败: %v", err)
	}

	// 切换更严格的新规则：500V 阈值 65
	stricter := defaultRuleContent()
	stricter.Levels[0].MinMohm = 65
	if _, err := env.svc.Rule.Retire(env.ctx(), "tester", f.Rule.ID, f.Rule.Version); err != nil {
		t.Fatalf("退役旧规则失败: %v", err)
	}
	newRule := env.makeActiveRule("RULE-R2", stricter)

	// 封存仍按冻结的旧规则判定 → 合格
	rd, err = env.svc.Reading.Seal(env.ctx(), "r", rd.ID, rd.Version)
	if err != nil {
		t.Fatalf("封存失败: %v", err)
	}
	if rd.Judged != domain.JudgedPass {
		t.Fatalf("应按旧规则判定合格，实际 %s", rd.Judged)
	}

	// 完成剩余读数并完成任务
	env.recordAndSeal(f.Task, f.Segments[0].ID, 1000, 500)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 500, 500)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 1000, 500)
	if _, err := env.svc.Task.Finish(env.ctx(), "planner", f.Task.ID, f.Task.Version); err != nil {
		t.Fatalf("完成任务失败: %v", err)
	}

	// 规则差异查询：60MΩ 在旧规则合格、新规则不合格
	diff, err := env.svc.Query.RuleDiff(env.ctx(), f.Circuit.ID, f.Rule.Code, newRule.Code)
	if err != nil {
		t.Fatalf("规则差异查询失败: %v", err)
	}
	if diff.Changed != 1 {
		t.Fatalf("应有 1 条判定差异，实际 %d", diff.Changed)
	}
	if diff.Items[0].FromJudged != "pass" || diff.Items[0].ToJudged != "fail" {
		t.Fatalf("差异方向错误: %+v", diff.Items[0])
	}
}

// TestWindowMutex 窗口互斥：同调光器回路的重叠已批准窗口被拒绝。
func TestWindowMutex(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("W1")

	// 同回路重叠窗口：批准应失败
	w2, err := env.svc.Window.Create(env.ctx(), "planner", CreateWindowReq{
		CircuitID:    f.Circuit.ID,
		PlannedStart: baseTime.Add(30 * time.Minute).Format(time.RFC3339),
		PlannedEnd:   baseTime.Add(3 * time.Hour).Format(time.RFC3339),
		Applicant:    "planner",
	})
	if err != nil {
		t.Fatalf("创建窗口失败: %v", err)
	}
	w2, _ = env.svc.Window.Submit(env.ctx(), "planner", w2.ID, w2.Version)
	if _, err := env.svc.Window.Approve(env.ctx(), "chief", w2.ID, w2.Version); err != nil {
		assertAppErr(t, err, apperr.CodeConflict)
	} else {
		t.Fatal("同回路重叠窗口批准应被拒绝")
	}

	// 共用调光器的另一回路：重叠窗口同样被拒绝
	c2 := env.makeCircuit(f.Region.ID, f.CCR.ID, "CKT-W2", "low")
	w3, _ := env.svc.Window.Create(env.ctx(), "planner", CreateWindowReq{
		CircuitID:    c2.ID,
		PlannedStart: baseTime.Add(-30 * time.Minute).Format(time.RFC3339),
		PlannedEnd:   baseTime.Add(90 * time.Minute).Format(time.RFC3339),
		Applicant:    "planner",
	})
	w3, _ = env.svc.Window.Submit(env.ctx(), "planner", w3.ID, w3.Version)
	if _, err := env.svc.Window.Approve(env.ctx(), "chief", w3.ID, w3.Version); err != nil {
		assertAppErr(t, err, apperr.CodeConflict)
	} else {
		t.Fatal("共用调光器的重叠窗口批准应被拒绝")
	}

	// 不重叠窗口可批准
	w4, _ := env.svc.Window.Create(env.ctx(), "planner", CreateWindowReq{
		CircuitID:    c2.ID,
		PlannedStart: baseTime.Add(3 * time.Hour).Format(time.RFC3339),
		PlannedEnd:   baseTime.Add(5 * time.Hour).Format(time.RFC3339),
		Applicant:    "planner",
	})
	w4, _ = env.svc.Window.Submit(env.ctx(), "planner", w4.ID, w4.Version)
	if _, err := env.svc.Window.Approve(env.ctx(), "chief", w4.ID, w4.Version); err != nil {
		t.Fatalf("不重叠窗口应可批准: %v", err)
	}
}

// TestInstrumentCertCoverage 仪器校准有效期约束：证书被吊销后任务启用失败。
func TestInstrumentCertCoverage(t *testing.T) {
	env := newTestEnv(t)
	region := env.makeRegion("RG-I1")
	ccr := env.makeCCR(region.ID, "CCR-I1")
	circuit := env.makeCircuit(region.ID, ccr.ID, "CKT-I1", "high")
	env.addSegment(circuit.ID, 1, true)
	env.makeActiveRule("RULE-I1", defaultRuleContent())
	env.reportWeather(region.ID, 1)
	inst := env.makeInstrument("INS-I1")
	iso := env.makeIsolation(circuit.ID)
	win := env.makeApprovedWindow(circuit.ID, -1, 3)

	// 吊销仪器唯一证书
	certs, _ := env.svc.Instrument.ListCerts(env.ctx(), inst.ID)
	if _, err := env.svc.Instrument.RevokeCert(env.ctx(), "qa", certs[0].ID, certs[0].Version); err != nil {
		t.Fatalf("吊销证书失败: %v", err)
	}
	task, err := env.svc.Task.Create(env.ctx(), "planner", CreateTaskReq{
		CircuitID: circuit.ID, WindowID: win.ID, IsolationID: iso.ID, InstrumentID: inst.ID,
	})
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	if _, err := env.svc.Task.Start(env.ctx(), "planner", task.ID, task.Version); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("证书被吊销的仪器启用任务应被拒绝")
	}
	// 任务保持草稿状态（事务已回滚）
	fresh, _ := env.svc.Task.Get(env.ctx(), task.ID)
	if fresh.Status != domain.TaskDraft {
		t.Fatalf("启用失败后任务应回滚为 draft，实际 %s", fresh.Status)
	}
}

// TestDoubleConfirm 隔离双人确认约束。
func TestDoubleConfirm(t *testing.T) {
	env := newTestEnv(t)
	region := env.makeRegion("RG-D1")
	ccr := env.makeCCR(region.ID, "CCR-D1")
	circuit := env.makeCircuit(region.ID, ccr.ID, "CKT-D1", "medium")

	iso, err := env.svc.Isolation.Apply(env.ctx(), "op-a", ApplyIsolationReq{CircuitID: circuit.ID, OperatorID: "op-a"})
	if err != nil {
		t.Fatalf("申请隔离失败: %v", err)
	}
	// 确认人与操作人相同 → 拒绝
	if _, err := env.svc.Isolation.ConfirmIsolate(env.ctx(), "op-a", iso.ID, ConfirmIsolateReq{
		ConfirmerID: "op-a", ExpectedVersion: iso.Version,
	}); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("同一人确认应被拒绝")
	}
	// 正常双人确认
	if _, err := env.svc.Isolation.ConfirmIsolate(env.ctx(), "op-b", iso.ID, ConfirmIsolateReq{
		ConfirmerID: "op-b", ExpectedVersion: iso.Version,
	}); err != nil {
		t.Fatalf("双人确认失败: %v", err)
	}
}

// TestReleaseGuards 放行复合条件：逐项缺失均被拒绝。
func TestReleaseGuards(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("G1")
	done := env.finishAllPass(f)

	// 未恢复隔离 → 复核提交被拒
	if _, err := env.svc.Review.Submit(env.ctx(), "s", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, IsolationID: f.Isolation.ID,
		Submitter: "s", CheckItems: []string{"x"},
	}); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("隔离未恢复时提交复核应被拒绝")
	}

	iso, _ := env.svc.Isolation.Get(env.ctx(), f.Isolation.ID)
	iso, err := env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version)
	if err != nil {
		t.Fatalf("恢复隔离失败: %v", err)
	}
	review, err := env.svc.Review.Submit(env.ctx(), "sub-1", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, IsolationID: iso.ID,
		Submitter: "sub-1", CheckItems: []string{"x"},
	})
	if err != nil {
		t.Fatalf("提交复核失败: %v", err)
	}
	// 提交人与复核人相同 → 拒绝
	if _, err := env.svc.Review.Approve(env.ctx(), "sub-1", review.ID, ReviewActionReq{
		Reviewer: "sub-1", ExpectedVersion: review.Version,
	}); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("同一人复核应被拒绝")
	}
	review, err = env.svc.Review.Approve(env.ctx(), "rev-1", review.ID, ReviewActionReq{
		Reviewer: "rev-1", ExpectedVersion: review.Version,
	})
	if err != nil {
		t.Fatalf("批准复核失败: %v", err)
	}
	// 放行签发人与复核人相同 → 拒绝
	if _, err := env.svc.Release.Issue(env.ctx(), "rev-1", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, PowerReviewID: review.ID,
		IssuedBy: "rev-1", ExpiresAt: baseTime.Add(6 * time.Hour).Format(time.RFC3339),
	}); err != nil {
		assertAppErr(t, err, apperr.CodeState)
	} else {
		t.Fatal("签发人与复核人相同应被拒绝")
	}
	// 截止时间已过 → 拒绝
	if _, err := env.svc.Release.Issue(env.ctx(), "duty-1", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, PowerReviewID: review.ID,
		IssuedBy: "duty-1", ExpiresAt: baseTime.Add(-1 * time.Hour).Format(time.RFC3339),
	}); err != nil {
		assertAppErr(t, err, apperr.CodeValidation)
	} else {
		t.Fatal("截止时间已过应被拒绝")
	}
	// 全部满足 → 成功
	if _, err := env.svc.Release.Issue(env.ctx(), "duty-1", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, PowerReviewID: review.ID,
		IssuedBy: "duty-1", ExpiresAt: baseTime.Add(6 * time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("条件全部满足应可放行: %v", err)
	}
}
