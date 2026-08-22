package service

import (
	"testing"
	"time"

	"airfield/internal/domain"
)

// mustStartTask 启用任务，失败即终止。
func (e *testEnv) mustStartTask(task *domain.TestTask) *domain.TestTask {
	e.t.Helper()
	t, err := e.svc.Task.Start(e.ctx(), "planner", task.ID, task.Version)
	if err != nil {
		e.t.Fatalf("启用任务失败: %v", err)
	}
	return t
}

// mustFinishTask 完成任务，失败即终止。
func (e *testEnv) mustFinishTask(task *domain.TestTask) *domain.TestTask {
	e.t.Helper()
	t, err := e.svc.Task.Finish(e.ctx(), "planner", task.ID, task.Version)
	if err != nil {
		e.t.Fatalf("完成任务失败: %v", err)
	}
	return t
}

// openAnomaliesOf 拉取任务关联且仍处于打开态的异常工单。
func (e *testEnv) openAnomaliesOf(taskID string) []domain.AnomalyOrder {
	e.t.Helper()
	page, err := e.svc.Anomaly.List(e.ctx(), anomalyByTask(taskID))
	if err != nil {
		e.t.Fatalf("列出异常工单失败: %v", err)
	}
	out := make([]domain.AnomalyOrder, 0, len(page.Items))
	for _, a := range page.Items {
		if a.Status.Open() {
			out = append(out, a)
		}
	}
	return out
}

// nextRoundFromTask 关闭当前任务全部打开异常（同事务创建更高轮次复测），
// 启用复测并封存本轮读数、完成。复测沿用原任务的窗口/隔离（业务规定），
// 故 advance 必须保持假时钟落在原窗口时段 [planned_start, planned_end) 内。
// weakestSeg 为本轮取最小绝缘的必测区段；mohm 为本轮 500V 读数（即最小值）。
// 返回完成后的复测任务，供下一轮作为 parent 继续链式调用。
func (e *testEnv) nextRoundFromTask(parent *domain.TestTask, segs []*domain.Segment,
	weakestSeg *domain.Segment, mohm float64, advance time.Duration) *domain.TestTask {
	e.t.Helper()
	// 推进假时钟（仍在共享窗口内），使本轮 finished_at 严格晚于上一轮。
	e.clk.Add(advance)
	// 关闭异常并创建复测（无异常时直接创建复测）。
	anoms := e.openAnomaliesOf(parent.ID)
	var retest *domain.TestTask
	for _, a := range anoms {
		res, err := e.svc.Anomaly.Close(e.ctx(), "mnt-qian", a.ID, CloseAnomalyReq{
			MaintenanceNote: "维护处理", ClosedBy: "mnt-qian",
			ExpectedVersion: a.Version, CreateRetest: true,
		})
		if err != nil {
			e.t.Fatalf("关闭异常失败: %v", err)
		}
		if res.Retest != nil {
			retest = res.Retest
		}
	}
	if retest == nil {
		rt, err := e.svc.Task.CreateRetest(e.ctx(), "planner", parent.ID, CreateRetestReq{})
		if err != nil {
			e.t.Fatalf("创建复测失败: %v", err)
		}
		retest = rt
	}
	// 启用复测（复测沿用原窗口/隔离，须在窗口时段内）。
	retest = e.mustStartTask(retest)
	for _, seg := range segs {
		if seg.ID == weakestSeg.ID {
			// 本轮最薄弱点：500V 取 mohm，1000V 取 mohm+50（>500 故仍以 500V 为最小）。
			e.recordAndSeal(retest, seg.ID, 500, mohm)
			e.recordAndSeal(retest, seg.ID, 1000, mohm+50)
		} else {
			e.recordAndSeal(retest, seg.ID, 500, 900)
			e.recordAndSeal(retest, seg.ID, 1000, 900)
		}
	}
	return e.mustFinishTask(retest)
}

// newStartedTaskWithActiveRule 构建已启用任务，复用已生效规则（不再新建规则版本），
// 供同一测试中需要第二条独立调光器链路、但规则只能单一生效时使用。
func (e *testEnv) newStartedTaskWithActiveRule(suffix string) *startedFixture {
	e.t.Helper()
	f := &startedFixture{}
	f.Region = e.makeRegion("RG-" + suffix)
	f.CCR = e.makeCCR(f.Region.ID, "CCR-"+suffix)
	f.Circuit = e.makeCircuit(f.Region.ID, f.CCR.ID, "CKT-"+suffix, "high")
	f.Segments = []*domain.Segment{e.addSegment(f.Circuit.ID, 1, true), e.addSegment(f.Circuit.ID, 2, true)}
	e.reportWeather(f.Region.ID, 1)
	f.Instrument = e.makeInstrument("INS-" + suffix)
	f.Isolation = e.makeIsolation(f.Circuit.ID)
	f.Window = e.makeApprovedWindow(f.Circuit.ID, -1, 3)
	task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{
		CircuitID: f.Circuit.ID, WindowID: f.Window.ID,
		IsolationID: f.Isolation.ID, InstrumentID: f.Instrument.ID,
	})
	if err != nil {
		e.t.Fatalf("创建任务失败: %v", err)
	}
	task, err = e.svc.Task.Start(e.ctx(), "planner", task.ID, task.Version)
	if err != nil {
		e.t.Fatalf("启用任务失败: %v", err)
	}
	f.Task = task
	return f
}

// completeFirstRound 封存首轮读数并完成（首轮任务已由调用方启用）。
func (e *testEnv) completeFirstRound(task *domain.TestTask, segs []*domain.Segment,
	weakestSeg *domain.Segment, mohm float64) *domain.TestTask {
	e.t.Helper()
	for _, seg := range segs {
		if seg.ID == weakestSeg.ID {
			e.recordAndSeal(task, seg.ID, 500, mohm)
			e.recordAndSeal(task, seg.ID, 1000, mohm+50)
		} else {
			e.recordAndSeal(task, seg.ID, 500, 900)
			e.recordAndSeal(task, seg.ID, 1000, 900)
		}
	}
	return e.mustFinishTask(task)
}

// winAt 以当前假时钟为中心创建并批准一个 [now, now+dur) 窗口。
// 窗口时段随假时钟移动，用于同一调光器下各回路窗口互不重叠。
func (e *testEnv) winAt(circuitID string, dur time.Duration) *domain.TestWindow {
	e.t.Helper()
	start := e.clk.Now()
	end := start.Add(dur)
	m, err := e.svc.Window.Create(e.ctx(), "planner", CreateWindowReq{
		CircuitID: circuitID, PlannedStart: start.Format(time.RFC3339),
		PlannedEnd: end.Format(time.RFC3339), Applicant: "planner",
	})
	if err != nil {
		e.t.Fatalf("创建窗口失败: %v", err)
	}
	m, err = e.svc.Window.Submit(e.ctx(), "planner", m.ID, m.Version)
	if err != nil {
		e.t.Fatalf("申报窗口失败: %v", err)
	}
	m, err = e.svc.Window.Approve(e.ctx(), "chief", m.ID, m.Version)
	if err != nil {
		e.t.Fatalf("批准窗口失败: %v", err)
	}
	return m
}

// reIsolate 为回路申请并双人确认隔离。
func (e *testEnv) reIsolate(circuitID string) *domain.IsolationPermit {
	e.t.Helper()
	iso, err := e.svc.Isolation.Apply(e.ctx(), "op-zhang", ApplyIsolationReq{CircuitID: circuitID, OperatorID: "op-zhang"})
	if err != nil {
		e.t.Fatalf("申请隔离失败: %v", err)
	}
	iso, err = e.svc.Isolation.ConfirmIsolate(e.ctx(), "op-li", iso.ID, ConfirmIsolateReq{ConfirmerID: "op-li", ExpectedVersion: iso.Version})
	if err != nil {
		e.t.Fatalf("确认隔离失败: %v", err)
	}
	return iso
}

// startTaskOn 在指定窗口/隔离上创建并启用任务。
func (e *testEnv) startTaskOn(circuitID, winID, isoID, instID string) *domain.TestTask {
	e.t.Helper()
	task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{
		CircuitID: circuitID, WindowID: winID, IsolationID: isoID, InstrumentID: instID,
	})
	if err != nil {
		e.t.Fatalf("创建任务失败: %v", err)
	}
	return e.mustStartTask(task)
}

// TestCCRTrendDerivation 回归趋势派生：同一调光器下两条回路。
//   - 回路 A：连续三轮下降（500→400→300）必须被标记 Declining；
//   - 回路 B：先降后升（500→300→600）不得被标记 Declining；
//   - 趋势点须按完成时间正序排列，DeltaFromPrev 为相对上一轮的衰减量（下降为负）。
//
// 修复前 SQL 按 finished_at DESC 返回，趋势点逆序、DeltaFromPrev 方向反转，
// 且 Declining 为一旦下降即置真且不再复位，导致 A 漏报、B 误报。
func TestCCRTrendDerivation(t *testing.T) {
	env := newTestEnv(t)

	// 回路 A：makeStartedTask 提供调光器、已启用首轮任务、窗口 [-1h, +2h)（3h 时段）。
	// 每轮推进 20m，始终落在 [11:00, 14:00) 窗口内；finished_at 严格递增。
	fa := env.makeStartedTask("TA")
	segA := fa.Segments[0]
	task := env.completeFirstRound(fa.Task, fa.Segments, segA, 500)            // 第 1 轮 500
	task = env.nextRoundFromTask(task, fa.Segments, segA, 400, 20*time.Minute) // 第 2 轮 400（降）
	task = env.nextRoundFromTask(task, fa.Segments, segA, 300, 20*time.Minute) // 第 3 轮 300（降）

	// 回路 B：先降后升，同一调光器、同一区域，独立回路；窗口须与回路 A 互不重叠。
	// 推进至回路 A 窗口之后，新建不重叠窗口。
	env.clk.Add(2 * time.Hour)
	cb := env.makeCircuit(fa.Region.ID, fa.CCR.ID, "CKT-TB", "high")
	segsB := []*domain.Segment{env.addSegment(cb.ID, 1, true), env.addSegment(cb.ID, 2, true)}
	segB := segsB[0]
	wb := env.winAt(cb.ID, 4*time.Hour)
	ib := env.reIsolate(cb.ID)
	taskB := env.startTaskOn(cb.ID, wb.ID, ib.ID, fa.Instrument.ID)
	taskB = env.completeFirstRound(taskB, segsB, segB, 500)                    // 第 1 轮 500
	taskB = env.nextRoundFromTask(taskB, segsB, segB, 300, time.Hour)         // 第 2 轮 300（降）
	taskB = env.nextRoundFromTask(taskB, segsB, segB, 600, time.Hour)         // 第 3 轮 600（升）

	trend, err := env.svc.Query.CCRTrend(env.ctx(), fa.CCR.ID)
	if err != nil {
		t.Fatalf("查询趋势失败: %v", err)
	}
	if len(trend.Circuits) != 2 {
		t.Fatalf("应有两条回路趋势，实际 %d", len(trend.Circuits))
	}
	byCode := map[string]domain.CircuitTrendSeries{}
	for _, s := range trend.Circuits {
		byCode[s.CircuitCode] = s
	}

	// ---- 回路 A：连续三轮下降，须告警 ----
	sa := byCode["CKT-TA"]
	if len(sa.Points) != 3 {
		t.Fatalf("回路 A 应有 3 个趋势点，实际 %d", len(sa.Points))
	}
	if !sa.Declining {
		t.Fatalf("回路 A 连续三轮下降必须标记 Declining，点=%v", sa.Points)
	}
	if !pointsChronoAsc(sa.Points) {
		t.Fatalf("回路 A 趋势点未按完成时间正序排列: %v", sa.Points)
	}
	// 逐轮衰减量：500→400=-100，400→300=-100（第 1 点无 DeltaFromPrev）。
	if sa.Points[1].DeltaFromPrev == nil || *sa.Points[1].DeltaFromPrev != -100 {
		t.Fatalf("回路 A 第 2 轮 DeltaFromPrev 应为 -100，实际 %v", ptrVal(sa.Points[1].DeltaFromPrev))
	}
	if sa.Points[2].DeltaFromPrev == nil || *sa.Points[2].DeltaFromPrev != -100 {
		t.Fatalf("回路 A 第 3 轮 DeltaFromPrev 应为 -100，实际 %v", ptrVal(sa.Points[2].DeltaFromPrev))
	}
	if sa.Points[0].MinMohm != 500 || sa.Points[1].MinMohm != 400 || sa.Points[2].MinMohm != 300 {
		t.Fatalf("回路 A 趋势点最小绝缘值顺序错误: %v", sa.Points)
	}

	// ---- 回路 B：先降后升，不得告警 ----
	sb := byCode["CKT-TB"]
	if len(sb.Points) != 3 {
		t.Fatalf("回路 B 应有 3 个趋势点，实际 %d", len(sb.Points))
	}
	if sb.Declining {
		t.Fatalf("回路 B 先降后升不得标记 Declining，点=%v", sb.Points)
	}
	if !pointsChronoAsc(sb.Points) {
		t.Fatalf("回路 B 趋势点未按完成时间正序排列: %v", sb.Points)
	}
	if sb.Points[1].DeltaFromPrev == nil || *sb.Points[1].DeltaFromPrev != -200 {
		t.Fatalf("回路 B 第 2 轮 DeltaFromPrev 应为 -200，实际 %v", ptrVal(sb.Points[1].DeltaFromPrev))
	}
	if sb.Points[2].DeltaFromPrev == nil || *sb.Points[2].DeltaFromPrev != 300 {
		t.Fatalf("回路 B 第 3 轮 DeltaFromPrev 应为 +300，实际 %v", ptrVal(sb.Points[2].DeltaFromPrev))
	}
}

// TestCCRTrendConsecutiveRule 连续两次下降的边界规则。
func TestCCRTrendConsecutiveRule(t *testing.T) {
	env := newTestEnv(t)

	// 序列 1：500→300→600（降、升）不连续下降，不应告警。
	// 每轮推进 20m，使各轮 finished_at 递增且全部落在共享窗口 [11:00, 14:00) 内。
	f1 := env.makeStartedTask("TR1")
	seg1 := f1.Segments[0]
	t1 := env.completeFirstRound(f1.Task, f1.Segments, seg1, 500)
	t1 = env.nextRoundFromTask(t1, f1.Segments, seg1, 300, 20*time.Minute) // 降
	t1 = env.nextRoundFromTask(t1, f1.Segments, seg1, 600, 20*time.Minute) // 升

	trend, err := env.svc.Query.CCRTrend(env.ctx(), f1.CCR.ID)
	if err != nil {
		t.Fatalf("查询趋势失败: %v", err)
	}
	if len(trend.Circuits) != 1 || len(trend.Circuits[0].Points) != 3 {
		t.Fatalf("应有一条回路 3 个趋势点，实际 %+v", trend.Circuits)
	}
	if trend.Circuits[0].Declining {
		t.Fatalf("降-升序列不应告警，点=%v", trend.Circuits[0].Points)
	}

	// 序列 2：新调光器，500→500→300→200（平、降、降）末尾连续两次下降须告警。
	// 复用已生效规则（规则只能单一生效）；每轮推进 20m，4 轮 finished_at 全部落在 [11:00, 14:00) 窗口内。
	f2 := env.newStartedTaskWithActiveRule("TR2")
	seg2 := f2.Segments[0]
	t2 := env.completeFirstRound(f2.Task, f2.Segments, seg2, 500)
	t2 = env.nextRoundFromTask(t2, f2.Segments, seg2, 500, 20*time.Minute) // 平（不下降）
	t2 = env.nextRoundFromTask(t2, f2.Segments, seg2, 300, 20*time.Minute) // 降
	t2 = env.nextRoundFromTask(t2, f2.Segments, seg2, 200, 20*time.Minute) // 连续第二次降

	trend2, err := env.svc.Query.CCRTrend(env.ctx(), f2.CCR.ID)
	if err != nil {
		t.Fatalf("查询趋势2失败: %v", err)
	}
	if len(trend2.Circuits) != 1 || len(trend2.Circuits[0].Points) != 4 {
		t.Fatalf("应有一条回路 4 个趋势点，实际 %+v", trend2.Circuits)
	}
	if !trend2.Circuits[0].Declining {
		t.Fatalf("末尾连续两次下降须告警，点=%v", trend2.Circuits[0].Points)
	}
}

// pointsChronoAsc 校验趋势点按完成时间正序（由旧到新）排列。
func pointsChronoAsc(pts []domain.TrendPoint) bool {
	for i := 1; i < len(pts); i++ {
		if pts[i].FinishedAt == nil || pts[i-1].FinishedAt == nil {
			return false
		}
		if pts[i].FinishedAt.Before(*pts[i-1].FinishedAt) {
			return false
		}
	}
	return true
}

func ptrVal(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
