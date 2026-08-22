package service

import (
	"testing"
	"time"

	"airfield/internal/domain"
)

// makeStartedTaskInRegion 在指定区域下新建一条已完成未放行任务：
// 独占 CCR 与回路（避免窗口互斥），共用传入的生效规则，全部级次合格。
func (e *testEnv) makeStartedTaskInRegion(t *testing.T, region *domain.Region, rule *domain.RuleVersion, suffix string) *startedFixture {
	t.Helper()
	f := &startedFixture{}
	f.Region = region
	f.CCR = e.makeCCR(region.ID, "CCR-F"+suffix)
	f.Circuit = e.makeCircuit(region.ID, f.CCR.ID, "CKT-F"+suffix, "high")
	f.Segments = []*domain.Segment{e.addSegment(f.Circuit.ID, 1, true)}
	f.Rule = rule
	e.reportWeather(region.ID, 1)
	f.Instrument = e.makeInstrument("INS-F" + suffix)
	f.Isolation = e.makeIsolation(f.Circuit.ID)
	f.Window = e.makeApprovedWindow(f.Circuit.ID, -1, 3)
	task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{
		CircuitID: f.Circuit.ID, WindowID: f.Window.ID,
		IsolationID: f.Isolation.ID, InstrumentID: f.Instrument.ID,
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

// TestUnreleasedTasksComboFilterPagination 复现“区域 + 高风险”组合筛选下翻页重现首项的缺陷。
//
// 分页键（风险等级序, 任务 id）对已完成任务恒定不变，region/risk 过滤只缩小候选集、
// 不改写剩余行的键序，故游标谓词 (rank > ? OR (rank = ? AND id > ?)) 在任意筛选组合下
// 都应正确推进。修复前服务层在 region+risk 同时给出时清空游标、查询层在 riskLevel != ""
// 时跳过游标谓词，两处共同导致第二页重新从首项起步。
func TestUnreleasedTasksComboFilterPagination(t *testing.T) {
	env := newTestEnv(t)
	const total = 5
	region := env.makeRegion("RG-COMBO")
	rule := env.makeActiveRule("RULE-COMBO", defaultRuleContent())

	// 同一区域下 5 条高风险已完成未放行任务（各自独立 CCR/回路，窗口不互斥）。
	for i := 0; i < total; i++ {
		suffix := string(rune('a' + i))
		f := env.makeStartedTaskInRegion(t, region, rule, suffix)
		env.finishAllPass(f)
		// 各任务时间错开，保证 ids.New 的毫秒时间戳严格递增、id 字典序与创建序一致。
		env.clk.Add(2 * time.Millisecond)
	}

	// 组合筛选：region_id + risk_level，每页 1 条（对应“每页读取一条”）。
	var seen []string
	cursor := ""
	lastNonEmptyCursor := "" // 指向最后一项之前的游标，用于验证末项之后终止。
	for page := 0; page < total; page++ {
		p, err := env.svc.Query.UnreleasedTasks(env.ctx(), region.ID, "high", cursor, 1)
		if err != nil {
			t.Fatalf("第 %d 页查询失败: %v", page, err)
		}
		if len(p.Items) != 1 {
			t.Fatalf("第 %d 页应返回 1 条，实际 %d（cursor=%q）", page, len(p.Items), cursor)
		}
		id := p.Items[0].TaskID
		for _, prev := range seen {
			if prev == id {
				t.Fatalf("翻页出现重复任务 %s（已见于前序页），游标未推进: cursor=%q -> %q", id, cursor, p.NextCursor)
			}
		}
		seen = append(seen, id)
		if page == 0 && p.NextCursor == "" {
			t.Fatal("首页应有下一页游标")
		}
		if cursor != "" {
			lastNonEmptyCursor = cursor
		}
		cursor = p.NextCursor
	}
	if len(seen) != total {
		t.Fatalf("组合筛选翻页应覆盖 %d 条，实际 %d", total, len(seen))
	}

	// 末页之后：用指向最后一项的游标继续翻页，应无更多条目且无下一页游标。
	last, err := env.svc.Query.UnreleasedTasks(env.ctx(), region.ID, "high", lastNonEmptyCursor, 1)
	if err != nil {
		t.Fatalf("末项之后查询失败: %v", err)
	}
	if len(last.Items) != 1 || last.Items[0].TaskID != seen[total-1] || last.NextCursor != "" {
		t.Fatalf("末项之后应为最后一项且无下一页游标: %+v", last)
	}
	if cursor != "" {
		t.Fatalf("末页之后游标应为空，实际 %q", cursor)
	}

	// 回归对照：去掉任一筛选条件也应正常推进、无重复（对应“去掉任一筛选条件又恢复正常”）。
	checkSingleFilter := func(regionID, riskLevel string) {
		t.Helper()
		var got []string
		c := ""
		for {
			p, err := env.svc.Query.UnreleasedTasks(env.ctx(), regionID, riskLevel, c, 2)
			if err != nil {
				t.Fatalf("单条件筛选查询失败 (region=%q risk=%q): %v", regionID, riskLevel, err)
			}
			for _, it := range p.Items {
				for _, prev := range got {
					if prev == it.TaskID {
						t.Fatalf("单条件筛选翻页出现重复 %s", it.TaskID)
					}
				}
				got = append(got, it.TaskID)
			}
			if p.NextCursor == "" {
				break
			}
			c = p.NextCursor
		}
		if len(got) != total {
			t.Fatalf("单条件筛选 (region=%q risk=%q) 应覆盖 %d 条，实际 %d", regionID, riskLevel, total, len(got))
		}
	}
	checkSingleFilter(region.ID, "")   // 仅区域
	checkSingleFilter("", "high")     // 仅风险
}
