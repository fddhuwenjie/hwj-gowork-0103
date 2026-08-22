package domain

import "airfield/internal/apperr"

// 本文件集中定义各领域对象的状态机：给定当前状态与目标状态，
// 判断转换是否在结构上合法（不含需要查询其他数据的前置条件，
// 那些条件在服务层校验）。

// transition 描述一条合法转换。
type transition struct{ from, to string }

func allowed(table []transition, from, to string) bool {
	for _, t := range table {
		if t.from == from && t.to == to {
			return true
		}
	}
	return false
}

// 各实体合法转换表。
var (
	regionTransitions = []transition{
		{string(ActiveStatusActive), string(ActiveStatusDisabled)},
	}
	ccrTransitions = []transition{
		{string(CCRActive), string(CCRMaintenance)},
		{string(CCRMaintenance), string(CCRActive)},
		{string(CCRActive), string(CCRDisabled)},
		{string(CCRMaintenance), string(CCRDisabled)},
	}
	circuitTransitions = []transition{
		{string(ActiveStatusActive), string(ActiveStatusDisabled)},
	}
	segmentTransitions = []transition{
		{string(ActiveStatusActive), string(ActiveStatusDisabled)},
	}
	isolationTransitions = []transition{
		{string(IsolationApplied), string(IsolationIsolated)},
		{string(IsolationIsolated), string(IsolationRestored)},
		{string(IsolationApplied), string(IsolationVoided)},
	}
	ruleTransitions = []transition{
		{string(RuleDraft), string(RuleActive)},
		{string(RuleActive), string(RuleRetired)},
	}
	instrumentTransitions = []transition{
		{string(ActiveStatusActive), string(ActiveStatusDisabled)},
	}
	certTransitions = []transition{
		{string(CertValid), string(CertRevoked)},
	}
	windowTransitions = []transition{
		{string(WindowDraft), string(WindowSubmitted)},
		{string(WindowSubmitted), string(WindowApproved)},
		{string(WindowSubmitted), string(WindowRejected)},
		{string(WindowDraft), string(WindowCancelled)},
		{string(WindowSubmitted), string(WindowCancelled)},
		{string(WindowApproved), string(WindowCancelled)},
		{string(WindowApproved), string(WindowExpired)},
	}
	taskTransitions = []transition{
		{string(TaskDraft), string(TaskInProgress)},
		{string(TaskInProgress), string(TaskCompleted)},
		{string(TaskDraft), string(TaskCancelled)},
	}
	readingTransitions = []transition{
		{string(ReadingDraft), string(ReadingSealed)},
		{string(ReadingDraft), string(ReadingArchived)},
	}
	anomalyTransitions = []transition{
		{string(AnomalyOpen), string(AnomalyInMaintenance)},
		{string(AnomalyInMaintenance), string(AnomalyClosed)},
		{string(AnomalyOpen), string(AnomalyClosed)},
	}
	reviewTransitions = []transition{
		{string(ReviewSubmitted), string(ReviewApproved)},
		{string(ReviewSubmitted), string(ReviewRejected)},
		{string(ReviewSubmitted), string(ReviewVoided)},
	}
	releaseTransitions = []transition{
		{string(ReleaseIssued), string(ReleaseRevoked)},
		{string(ReleaseIssued), string(ReleaseExpired)},
	}
	jobTransitions = []transition{
		{string(JobPending), string(JobRunning)},
		{string(JobRunning), string(JobDone)},
		{string(JobRunning), string(JobFailed)},
		{string(JobRunning), string(JobPending)}, // 崩溃恢复
		{string(JobFailed), string(JobPending)},  // 失败重试
	}
)

// CheckTransition 校验 from→to 是否属于实体的合法转换，非法时返回 409 错误。
func CheckTransition(entity string, table []transition, from, to string) error {
	if from == to {
		return apperr.Statef("%s 已处于状态 %s，无需重复转换", entity, from)
	}
	if !allowed(table, from, to) {
		return apperr.Statef("%s 不允许从状态 %s 转换为 %s", entity, from, to)
	}
	return nil
}

// ---- 各实体转换校验入口 ----

// CheckRegionTransition 校验区域状态转换。
func CheckRegionTransition(from, to ActiveStatus) error {
	return CheckTransition("机场区域", regionTransitions, string(from), string(to))
}

// CheckCCRTransition 校验调光器状态转换。
func CheckCCRTransition(from, to CCRStatus) error {
	return CheckTransition("恒流调光器", ccrTransitions, string(from), string(to))
}

// CheckCircuitTransition 校验回路状态转换。
func CheckCircuitTransition(from, to ActiveStatus) error {
	return CheckTransition("灯光回路", circuitTransitions, string(from), string(to))
}

// CheckSegmentTransition 校验区段状态转换。
func CheckSegmentTransition(from, to ActiveStatus) error {
	return CheckTransition("回路区段", segmentTransitions, string(from), string(to))
}

// CheckIsolationTransition 校验隔离许可状态转换。
func CheckIsolationTransition(from, to IsolationStatus) error {
	return CheckTransition("隔离许可", isolationTransitions, string(from), string(to))
}

// CheckRuleTransition 校验规则版本状态转换。
func CheckRuleTransition(from, to RuleStatus) error {
	return CheckTransition("判定规则版本", ruleTransitions, string(from), string(to))
}

// CheckInstrumentTransition 校验仪器状态转换。
func CheckInstrumentTransition(from, to ActiveStatus) error {
	return CheckTransition("测试仪器", instrumentTransitions, string(from), string(to))
}

// CheckCertTransition 校验校准证书状态转换。
func CheckCertTransition(from, to CertStatus) error {
	return CheckTransition("校准证书", certTransitions, string(from), string(to))
}

// CheckWindowTransition 校验测试窗口状态转换。
func CheckWindowTransition(from, to WindowStatus) error {
	return CheckTransition("测试窗口", windowTransitions, string(from), string(to))
}

// CheckTaskTransition 校验测试任务状态转换。
func CheckTaskTransition(from, to TaskStatus) error {
	return CheckTransition("测试任务", taskTransitions, string(from), string(to))
}

// CheckReadingTransition 校验读数状态转换。
func CheckReadingTransition(from, to ReadingStatus) error {
	return CheckTransition("读数", readingTransitions, string(from), string(to))
}

// CheckAnomalyTransition 校验异常工单状态转换。
func CheckAnomalyTransition(from, to AnomalyStatus) error {
	return CheckTransition("异常工单", anomalyTransitions, string(from), string(to))
}

// CheckReviewTransition 校验送电复核状态转换。
func CheckReviewTransition(from, to ReviewStatus) error {
	return CheckTransition("送电复核", reviewTransitions, string(from), string(to))
}

// CheckReleaseTransition 校验夜航放行状态转换。
func CheckReleaseTransition(from, to ReleaseStatus) error {
	return CheckTransition("夜航放行", releaseTransitions, string(from), string(to))
}

// CheckJobTransition 校验后台作业状态转换。
func CheckJobTransition(from, to JobStatus) error {
	return CheckTransition("后台作业", jobTransitions, string(from), string(to))
}
