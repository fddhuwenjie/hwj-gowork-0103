package rules

import (
	"testing"

	"airfield/internal/domain"
)

func testRule() domain.RuleContent {
	return domain.RuleContent{
		Levels: []domain.RuleLevel{
			{Voltage: 500, MinMohm: 50},
			{Voltage: 1000, MinMohm: 100},
			{Voltage: 2500, MinMohm: 200},
		},
		WeatherMultiplier: map[string]float64{"1": 1.0, "2": 1.0, "3": 1.2, "4": 1.5, "5": 2.0},
	}
}

func testSnap() *domain.RuleSnapshot {
	return &domain.RuleSnapshot{RuleVersionID: "rule_x", Code: "RULE-T", Content: testRule()}
}

// TestJudgeBoundary 判定边界：恰好等于阈值合格、略低不合格、天气系数生效。
func TestJudgeBoundary(t *testing.T) {
	c := testRule()
	// 恰好等于阈值 → 合格
	r, err := Judge(c, 1, 500, 50)
	if err != nil || !r.Pass {
		t.Fatalf("等于阈值应合格: %+v %v", r, err)
	}
	if r.Threshold != 50 {
		t.Fatalf("阈值应为 50，实际 %v", r.Threshold)
	}
	// 略低于阈值 → 不合格
	r, _ = Judge(c, 1, 500, 49.99)
	if r.Pass {
		t.Fatal("低于阈值应不合格")
	}
	// 天气 5 级系数 2.0：100MΩ 在 500V 级次阈值变 100 → 恰好合格
	r, err = Judge(c, 5, 500, 100)
	if err != nil || !r.Pass || r.Threshold != 100 {
		t.Fatalf("天气修正未生效: %+v %v", r, err)
	}
	// 未定义级次
	if _, err := Judge(c, 1, 5000, 9999); err == nil {
		t.Fatal("未定义级次应报错")
	}
	// 非法天气等级
	if _, err := Judge(c, 6, 500, 100); err == nil {
		t.Fatal("非法天气等级应报错")
	}
}

// TestProgression 级次递进：首级、连续、跳级、回退、重复。
func TestProgression(t *testing.T) {
	snap := testSnap()
	if err := CheckVoltageProgression(snap, nil, 500); err != nil {
		t.Fatalf("首级 500V 应允许: %v", err)
	}
	if err := CheckVoltageProgression(snap, nil, 1000); err == nil {
		t.Fatal("无前置直接 1000V 应拒绝（跳级）")
	}
	if err := CheckVoltageProgression(snap, []int{500}, 1000); err != nil {
		t.Fatalf("500→1000 应允许: %v", err)
	}
	if err := CheckVoltageProgression(snap, []int{500}, 2500); err == nil {
		t.Fatal("500→2500 应拒绝（跳级）")
	}
	if err := CheckVoltageProgression(snap, []int{500, 1000}, 500); err == nil {
		t.Fatal("回退到 500V 应拒绝")
	}
	if err := CheckVoltageProgression(snap, []int{500, 1000}, 1000); err == nil {
		t.Fatal("重复 1000V 应拒绝")
	}
	if err := CheckVoltageProgression(snap, []int{500, 1000}, 2500); err != nil {
		t.Fatalf("1000→2500 应允许: %v", err)
	}
	if err := CheckVoltageProgression(snap, []int{500}, 9999); err == nil {
		t.Fatal("未定义级次应拒绝")
	}
}

// TestCompletenessAndConclude 完整性与结论汇总。
func TestCompletenessAndConclude(t *testing.T) {
	topo := &domain.TopologySnapshot{Segments: []domain.SegmentSnap{
		{ID: "seg1", Seq: 1, Required: true},
		{ID: "seg2", Seq: 2, Required: true},
		{ID: "seg3", Seq: 3, Required: false},
	}}
	mk := func(seg string, v int, judged domain.Judged) domain.Reading {
		return domain.Reading{SegmentID: seg, VoltageLevel: v, Judged: judged, Status: domain.ReadingSealed}
	}
	// 缺读数
	in := ConclusionInput{Topology: topo, Rule: testSnap(), Readings: []domain.Reading{mk("seg1", 500, domain.JudgedPass)}}
	if missing := CheckCompleteness(in); len(missing) != 5 {
		t.Fatalf("应缺 5 项（2 区段 × 3 级次 - 1 已有），实际 %d", len(missing))
	}
	// 全部合格
	full := []domain.Reading{}
	for _, seg := range []string{"seg1", "seg2"} {
		for _, v := range []int{500, 1000, 2500} {
			full = append(full, mk(seg, v, domain.JudgedPass))
		}
	}
	in = ConclusionInput{Topology: topo, Rule: testSnap(), Readings: full}
	if missing := CheckCompleteness(in); len(missing) != 0 {
		t.Fatalf("完整时不应有缺失: %+v", missing)
	}
	if got := Conclude(in); got != domain.ConclusionPass {
		t.Fatalf("全合格应为 pass，实际 %s", got)
	}
	// 任一不合格 → fail（草稿读数不参与完整性）
	full[3].Judged = domain.JudgedFail
	in.Readings = full
	if got := Conclude(in); got != domain.ConclusionFail {
		t.Fatalf("存在不合格应为 fail，实际 %s", got)
	}
	draft := domain.Reading{SegmentID: "seg3", VoltageLevel: 500, Status: domain.ReadingDraft}
	in.Readings = append(full, draft)
	if missing := CheckCompleteness(in); len(missing) != 0 {
		t.Fatal("非必测区段的草稿读数不影响完整性")
	}
}

// TestDiff 规则版本差异计算。
func TestDiff(t *testing.T) {
	oldC := testRule()
	newC := testRule()
	newC.Levels[0].MinMohm = 80 // 500V 阈值提高
	samples := []domain.Reading{
		{SegmentID: "seg1", VoltageLevel: 500, ResistanceMohm: 60},   // 旧 pass / 新 fail
		{SegmentID: "seg1", VoltageLevel: 1000, ResistanceMohm: 300}, // 两侧均 pass
		{SegmentID: "seg2", VoltageLevel: 2500, ResistanceMohm: 10},  // 两侧均 fail
	}
	res := Diff("OLD", "NEW", oldC, newC, 1, samples)
	if res.Total != 3 || res.Changed != 1 {
		t.Fatalf("应 3 条样本 1 条差异: %+v", res)
	}
	if res.Items[0].FromJudged != "pass" || res.Items[0].ToJudged != "fail" {
		t.Fatalf("差异方向错误: %+v", res.Items[0])
	}
	// 新规则删除 2500V 级次且提高 500V 阈值 → 两条差异
	newC2 := testRule()
	newC2.Levels[0].MinMohm = 80
	newC2.Levels = newC2.Levels[:2]
	res2 := Diff("OLD", "NEW2", oldC, newC2, 1, samples)
	if res2.Changed != 2 {
		t.Fatalf("级次缺失与阈值变化应计为 2 条差异: %+v", res2)
	}
}
