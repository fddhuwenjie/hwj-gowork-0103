package domain

import (
	"testing"

	"airfield/internal/apperr"
)

// TestTransitionTables 状态机合法/非法转换覆盖。
func TestTransitionTables(t *testing.T) {
	cases := []struct {
		name  string
		check func() error
		ok    bool
	}{
		{"窗口 草稿→已申报", func() error { return CheckWindowTransition(WindowDraft, WindowSubmitted) }, true},
		{"窗口 已申报→已批准", func() error { return CheckWindowTransition(WindowSubmitted, WindowApproved) }, true},
		{"窗口 已批准→已逾期", func() error { return CheckWindowTransition(WindowApproved, WindowExpired) }, true},
		{"窗口 已取消→已批准（非法）", func() error { return CheckWindowTransition(WindowCancelled, WindowApproved) }, false},
		{"窗口 已逾期→已申报（非法）", func() error { return CheckWindowTransition(WindowExpired, WindowSubmitted) }, false},
		{"任务 草稿→进行中", func() error { return CheckTaskTransition(TaskDraft, TaskInProgress) }, true},
		{"任务 进行中→已完成", func() error { return CheckTaskTransition(TaskInProgress, TaskCompleted) }, true},
		{"任务 已完成→进行中（非法）", func() error { return CheckTaskTransition(TaskCompleted, TaskInProgress) }, false},
		{"任务 进行中→已取消（非法）", func() error { return CheckTaskTransition(TaskInProgress, TaskCancelled) }, false},
		{"隔离 已申请→已隔离", func() error { return CheckIsolationTransition(IsolationApplied, IsolationIsolated) }, true},
		{"隔离 已隔离→已恢复", func() error { return CheckIsolationTransition(IsolationIsolated, IsolationRestored) }, true},
		{"隔离 已隔离→已作废（非法）", func() error { return CheckIsolationTransition(IsolationIsolated, IsolationVoided) }, false},
		{"隔离 已恢复→已隔离（非法）", func() error { return CheckIsolationTransition(IsolationRestored, IsolationIsolated) }, false},
		{"规则 草稿→生效", func() error { return CheckRuleTransition(RuleDraft, RuleActive) }, true},
		{"规则 生效→退役", func() error { return CheckRuleTransition(RuleActive, RuleRetired) }, true},
		{"规则 草稿→退役（非法）", func() error { return CheckRuleTransition(RuleDraft, RuleRetired) }, false},
		{"规则 退役→生效（非法）", func() error { return CheckRuleTransition(RuleRetired, RuleActive) }, false},
		{"读数 草稿→封存", func() error { return CheckReadingTransition(ReadingDraft, ReadingSealed) }, true},
		{"读数 草稿→归档", func() error { return CheckReadingTransition(ReadingDraft, ReadingArchived) }, true},
		{"读数 归档→封存（非法）", func() error { return CheckReadingTransition(ReadingArchived, ReadingSealed) }, false},
		{"读数 封存→归档（非法）", func() error { return CheckReadingTransition(ReadingSealed, ReadingArchived) }, false},
		{"异常 未处理→维护中", func() error { return CheckAnomalyTransition(AnomalyOpen, AnomalyInMaintenance) }, true},
		{"异常 维护中→关闭", func() error { return CheckAnomalyTransition(AnomalyInMaintenance, AnomalyClosed) }, true},
		{"异常 关闭→维护中（非法）", func() error { return CheckAnomalyTransition(AnomalyClosed, AnomalyInMaintenance) }, false},
		{"复核 已提交→已批准", func() error { return CheckReviewTransition(ReviewSubmitted, ReviewApproved) }, true},
		{"复核 已批准→已提交（非法）", func() error { return CheckReviewTransition(ReviewApproved, ReviewSubmitted) }, false},
		{"放行 已签发→已撤销", func() error { return CheckReleaseTransition(ReleaseIssued, ReleaseRevoked) }, true},
		{"放行 已签发→已到期", func() error { return CheckReleaseTransition(ReleaseIssued, ReleaseExpired) }, true},
		{"放行 已撤销→已签发（非法）", func() error { return CheckReleaseTransition(ReleaseRevoked, ReleaseIssued) }, false},
		{"作业 运行→待执行（恢复）", func() error { return CheckJobTransition(JobRunning, JobPending) }, true},
		{"作业 失败→待执行（重试）", func() error { return CheckJobTransition(JobFailed, JobPending) }, true},
		{"作业 完成→待执行（非法）", func() error { return CheckJobTransition(JobDone, JobPending) }, false},
		{"同状态重复转换（非法）", func() error { return CheckWindowTransition(WindowApproved, WindowApproved) }, false},
	}
	for _, c := range cases {
		err := c.check()
		if c.ok && err != nil {
			t.Errorf("%s 应合法，实际错误: %v", c.name, err)
		}
		if !c.ok {
			if err == nil {
				t.Errorf("%s 应被拒绝", c.name)
				continue
			}
			if ae := apperr.As(err); ae == nil || ae.Code != apperr.CodeState || ae.HTTPStatus != 409 {
				t.Errorf("%s 应返回 409 STATE_CONFLICT，实际: %v", c.name, err)
			}
		}
	}
}

// TestValidateRuleContent 规则内容结构校验边界。
func TestValidateRuleContent(t *testing.T) {
	valid := RuleContent{
		Levels:            []RuleLevel{{Voltage: 500, MinMohm: 50}, {Voltage: 1000, MinMohm: 100}},
		WeatherMultiplier: map[string]float64{"1": 1, "2": 1, "3": 1.2, "4": 1.5, "5": 2},
	}
	if err := ValidateRuleContent(valid); err != nil {
		t.Fatalf("合法规则校验失败: %v", err)
	}
	// 级次未递增
	bad := valid
	bad.Levels = []RuleLevel{{Voltage: 1000, MinMohm: 50}, {Voltage: 500, MinMohm: 100}}
	if err := ValidateRuleContent(bad); err == nil {
		t.Fatal("级次未递增应被拒绝")
	}
	// 缺天气系数
	bad2 := valid
	bad2.WeatherMultiplier = map[string]float64{"1": 1, "2": 1, "3": 1, "4": 1}
	if err := ValidateRuleContent(bad2); err == nil {
		t.Fatal("缺天气系数应被拒绝")
	}
	// 系数小于 1
	bad3 := valid
	bad3.WeatherMultiplier = map[string]float64{"1": 1, "2": 1, "3": 0.9, "4": 1.5, "5": 2}
	if err := ValidateRuleContent(bad3); err == nil {
		t.Fatal("系数小于 1 应被拒绝")
	}
	// 阈值为零
	bad4 := valid
	bad4.Levels = []RuleLevel{{Voltage: 500, MinMohm: 0}}
	if err := ValidateRuleContent(bad4); err == nil {
		t.Fatal("零阈值应被拒绝")
	}
}

// TestTopologySnapshotContainsSegment 校验区段归属以冻结快照为准：
// 启用后新增的区段即便同回路，也不得被任务接受。
func TestTopologySnapshotContainsSegment(t *testing.T) {
	var nilSnap *TopologySnapshot
	if nilSnap.ContainsSegment("seg-1") {
		t.Fatal("nil 快照不应接受任何区段")
	}
	snap := &TopologySnapshot{CircuitID: "ckt-1", Segments: []SegmentSnap{
		{ID: "seg-1", Seq: 1, Name: "入口段", Required: true},
		{ID: "seg-2", Seq: 2, Name: "中段", Required: false},
	}}
	if !snap.ContainsSegment("seg-1") {
		t.Fatal("快照内区段应被接受")
	}
	if !snap.ContainsSegment("seg-2") {
		t.Fatal("快照内非必测区段也应被接受")
	}
	// 启用后新增的同回路区段不在快照内，必须被拒绝——这是修复的核心点。
	if snap.ContainsSegment("seg-new") {
		t.Fatal("启用后新增区段不在冻结快照内，不应被接受")
	}
	if snap.ContainsSegment("") {
		t.Fatal("空区段 ID 不应被接受")
	}
}
