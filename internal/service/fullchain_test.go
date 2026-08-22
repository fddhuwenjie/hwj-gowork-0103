package service

import (
	"testing"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
)

// TestFullChainPass 完整正常链：建档→规则→天气→隔离→窗口→任务→读数→完成合格
// →恢复隔离→送电复核→夜航放行→撤销。
func TestFullChainPass(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("A1")

	// 快照冻结校验
	if f.Task.TopologySnapshot == nil || len(f.Task.TopologySnapshot.Segments) != 2 {
		t.Fatalf("拓扑快照未冻结: %+v", f.Task.TopologySnapshot)
	}
	if f.Task.WeatherSnapshot == nil || f.Task.WeatherSnapshot.Level != 1 {
		t.Fatalf("天气快照未冻结: %+v", f.Task.WeatherSnapshot)
	}
	if f.Task.RuleSnapshot == nil || f.Task.RuleSnapshot.Code != f.Rule.Code {
		t.Fatalf("规则快照未冻结: %+v", f.Task.RuleSnapshot)
	}

	done := env.finishAllPass(f)
	if done.Conclusion != domain.ConclusionPass {
		t.Fatalf("结论应为 pass，实际 %s", done.Conclusion)
	}

	// 恢复隔离（无异常、无进行中任务，允许）
	iso, err := env.svc.Isolation.Restore(env.ctx(), "op-zhang", f.Isolation.ID, f.Isolation.Version)
	if err != nil {
		t.Fatalf("恢复隔离失败: %v", err)
	}
	if iso.Status != domain.IsolationRestored {
		t.Fatalf("隔离状态应为 restored，实际 %s", iso.Status)
	}

	// 送电复核：提交与批准（双人分离）
	review, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, IsolationID: f.Isolation.ID,
		Submitter: "sub-wang", CheckItems: []string{"绝缘复测合格", "隔离已恢复"},
	})
	if err != nil {
		t.Fatalf("提交复核失败: %v", err)
	}
	review, err = env.svc.Review.Approve(env.ctx(), "rev-zhao", review.ID, ReviewActionReq{
		Reviewer: "rev-zhao", ExpectedVersion: review.Version,
	})
	if err != nil {
		t.Fatalf("批准复核失败: %v", err)
	}

	// 夜航放行签发
	rel, err := env.svc.Release.Issue(env.ctx(), "duty-liu", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: done.ID, PowerReviewID: review.ID,
		IssuedBy:  "duty-liu",
		ExpiresAt: baseTime.Add(12 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("签发放行失败: %v", err)
	}
	if rel.Status != domain.ReleaseIssued {
		t.Fatalf("放行状态应为 issued，实际 %s", rel.Status)
	}

	// 撤销放行
	rel, err = env.svc.Release.Revoke(env.ctx(), "duty-liu", rel.ID, "天气恶化", rel.Version)
	if err != nil {
		t.Fatalf("撤销放行失败: %v", err)
	}
	if rel.Status != domain.ReleaseRevoked {
		t.Fatalf("放行状态应为 revoked，实际 %s", rel.Status)
	}

	// 审计链完整性：每个关键对象都有审计记录
	audits, err := env.svc.Tx().Read().Audits.List(env.ctx(), auditFilter(rel.ID))
	if err != nil || len(audits.Items) < 2 {
		t.Fatalf("放行单审计记录不足: %v, %+v", err, audits)
	}
}

// TestFailChainWithRetest 异常链：读数不合格→异常工单→隔离不可恢复→维护关闭
// →创建复测→复测合格→完成放行。
func TestFailChainWithRetest(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("B1")

	// 区段 1 合格，区段 2 的 1000V 不合格（80 < 100）
	env.recordAndSeal(f.Task, f.Segments[0].ID, 500, 500)
	env.recordAndSeal(f.Task, f.Segments[0].ID, 1000, 600)
	env.recordAndSeal(f.Task, f.Segments[1].ID, 500, 300)
	failReading := env.recordAndSeal(f.Task, f.Segments[1].ID, 1000, 80)
	if failReading.Judged != domain.JudgedFail {
		t.Fatalf("读数应判不合格，实际 %s", failReading.Judged)
	}

	// 异常工单已自动生成
	anoms, err := env.svc.Anomaly.List(env.ctx(), anomalyByTask(f.Task.ID))
	if err != nil || len(anoms.Items) != 1 {
		t.Fatalf("应自动生成 1 张异常工单: %v, %+v", err, anoms)
	}
	order := anoms.Items[0]

	// 异常未关闭：禁止恢复隔离
	if _, err := env.svc.Isolation.Restore(env.ctx(), "op-zhang", f.Isolation.ID, f.Isolation.Version); err == nil {
		t.Fatal("异常未关闭时恢复隔离应被拒绝")
	} else if apperr.As(err).Code != apperr.CodeState {
		t.Fatalf("应返回状态冲突，实际 %v", err)
	}

	// 异常未关闭：禁止直接创建复测
	if _, err := env.svc.Task.CreateRetest(env.ctx(), "planner", f.Task.ID, CreateRetestReq{}); err == nil {
		t.Fatal("异常未关闭时创建复测应被拒绝")
	}

	// 完成任务（结论 fail）
	done, err := env.svc.Task.Finish(env.ctx(), "planner", f.Task.ID, f.Task.Version)
	if err != nil {
		t.Fatalf("完成任务失败: %v", err)
	}
	if done.Conclusion != domain.ConclusionFail {
		t.Fatalf("结论应为 fail，实际 %s", done.Conclusion)
	}

	// 迟到读数：归档到原轮次，不改变结论
	late, err := env.svc.Reading.Record(env.ctx(), "recorder", done.ID, RecordReadingReq{
		SegmentID: f.Segments[1].ID, VoltageLevel: 1000, ResistanceMohm: 999, RecordedBy: "recorder",
	})
	if err != nil {
		t.Fatalf("迟到读数应允许归档: %v", err)
	}
	if late.Status != domain.ReadingArchived {
		t.Fatalf("迟到读数应为 archived，实际 %s", late.Status)
	}
	recheck, _ := env.svc.Task.Get(env.ctx(), done.ID)
	if recheck.Conclusion != domain.ConclusionFail {
		t.Fatal("迟到读数不得改变任务结论")
	}

	// 维护接单→关闭并同事务创建复测
	orderPtr, err := env.svc.Anomaly.StartMaintenance(env.ctx(), "mnt-qian", order.ID, order.Version)
	if err != nil {
		t.Fatalf("维护接单失败: %v", err)
	}
	closeRes, err := env.svc.Anomaly.Close(env.ctx(), "mnt-qian", orderPtr.ID, CloseAnomalyReq{
		MaintenanceNote: "更换受潮接头", ClosedBy: "mnt-qian",
		ExpectedVersion: orderPtr.Version, CreateRetest: true,
	})
	if err != nil {
		t.Fatalf("关闭工单失败: %v", err)
	}
	if closeRes.Retest == nil || closeRes.Retest.Round != 2 {
		t.Fatalf("应创建第 2 轮复测: %+v", closeRes.Retest)
	}

	// 复测：启用→合格读数→完成
	retest, err := env.svc.Task.Start(env.ctx(), "planner", closeRes.Retest.ID, closeRes.Retest.Version)
	if err != nil {
		t.Fatalf("启用复测失败: %v", err)
	}
	for _, seg := range f.Segments {
		env.recordAndSeal(retest, seg.ID, 500, 600)
		env.recordAndSeal(retest, seg.ID, 1000, 700)
	}
	retest, err = env.svc.Task.Finish(env.ctx(), "planner", retest.ID, retest.Version)
	if err != nil {
		t.Fatalf("完成复测失败: %v", err)
	}
	if retest.Conclusion != domain.ConclusionPass {
		t.Fatalf("复测结论应为 pass，实际 %s", retest.Conclusion)
	}

	// 恢复隔离→复核→放行（使用最新轮次任务）
	iso, _ := env.svc.Isolation.Get(env.ctx(), f.Isolation.ID)
	iso, err = env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version)
	if err != nil {
		t.Fatalf("恢复隔离失败: %v", err)
	}
	review, err := env.svc.Review.Submit(env.ctx(), "sub-wang", SubmitReviewReq{
		CircuitID: f.Circuit.ID, TaskID: retest.ID, IsolationID: iso.ID,
		Submitter: "sub-wang", CheckItems: []string{"复测合格"},
	})
	if err != nil {
		t.Fatalf("提交复核失败: %v", err)
	}
	review, err = env.svc.Review.Approve(env.ctx(), "rev-zhao", review.ID, ReviewActionReq{
		Reviewer: "rev-zhao", ExpectedVersion: review.Version,
	})
	if err != nil {
		t.Fatalf("批准复核失败: %v", err)
	}
	if _, err := env.svc.Release.Issue(env.ctx(), "duty-liu", IssueReleaseReq{
		CircuitID: f.Circuit.ID, TaskID: retest.ID, PowerReviewID: review.ID,
		IssuedBy: "duty-liu", ExpiresAt: baseTime.Add(12 * time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("复测合格后应可放行: %v", err)
	}
}

// TestRestoreBlockedByInProgressTaskAndMaintenanceAnomaly 回归测试：
// 任务仍处于 in_progress、异常工单从 open 转为 in_maintenance 后，
// 恢复隔离必须被两道前置（未关闭异常、进行中任务）共同拒绝，
// 不得因状态集合漏判而提前解除现场安全阻断。
func TestRestoreBlockedByInProgressTaskAndMaintenanceAnomaly(t *testing.T) {
	env := newTestEnv(t)
	f := env.makeStartedTask("M1")
	iso := f.Isolation

	// 任务仍处于进行中：恢复隔离必须被拒绝（进行中任务独立阻断）。
	if _, err := env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version); err == nil {
		t.Fatal("存在进行中任务时恢复隔离应被拒绝")
	}

	// 制造一张异常工单，并将其从 open 接单转为 in_maintenance（仍未关闭）。
	order, err := env.svc.Anomaly.Create(env.ctx(), "tester", CreateAnomalyReq{
		TaskID: f.Task.ID, SegmentID: f.Segments[0].ID, Title: "巡检异常",
	})
	if err != nil {
		t.Fatalf("登记异常失败: %v", err)
	}
	mnt, err := env.svc.Anomaly.StartMaintenance(env.ctx(), "mnt", order.ID, order.Version)
	if err != nil {
		t.Fatalf("维护接单失败: %v", err)
	}
	if mnt.Status != domain.AnomalyInMaintenance {
		t.Fatalf("异常应处于 in_maintenance，实际 %s", mnt.Status)
	}

	// 异常为 in_maintenance（未关闭）：恢复隔离必须被拒绝（未关闭异常阻断）。
	// 即便任务同属阻断，异常这道前置也不得漏判而提前放行。
	if _, err := env.svc.Isolation.Restore(env.ctx(), "op-zhang", iso.ID, iso.Version); err == nil {
		t.Fatal("存在未关闭异常工单（in_maintenance）时恢复隔离应被拒绝")
	} else if apperr.As(err).Code != apperr.CodeState {
		t.Fatalf("应返回状态冲突，实际 %v", err)
	}
}
