// Package domain 定义领域模型、枚举、状态机与快照结构。
package domain

import "airfield/internal/apperr"

// ---- 通用枚举 ----

// ActiveStatus 表示启用/停用两类主数据状态。
type ActiveStatus string

const (
	ActiveStatusActive   ActiveStatus = "active"
	ActiveStatusDisabled ActiveStatus = "disabled"
)

// Valid 校验启用/停用状态合法性。
func (s ActiveStatus) Valid() bool {
	return s == ActiveStatusActive || s == ActiveStatusDisabled
}

// CCRStatus 恒流调光器状态。
type CCRStatus string

const (
	CCRActive      CCRStatus = "active"
	CCRMaintenance CCRStatus = "maintenance"
	CCRDisabled    CCRStatus = "disabled"
)

// Valid 校验调光器状态合法性。
func (s CCRStatus) Valid() bool {
	return s == CCRActive || s == CCRMaintenance || s == CCRDisabled
}

// RiskLevel 回路/异常风险等级。
type RiskLevel string

const (
	RiskHigh   RiskLevel = "high"
	RiskMedium RiskLevel = "medium"
	RiskLow    RiskLevel = "low"
)

// Valid 校验风险等级合法性。
func (r RiskLevel) Valid() bool {
	return r == RiskHigh || r == RiskMedium || r == RiskLow
}

// Rank 返回风险等级排序值，数值越小风险越高，用于稳定排序。
func (r RiskLevel) Rank() int {
	switch r {
	case RiskHigh:
		return 0
	case RiskMedium:
		return 1
	default:
		return 2
	}
}

// ParseRiskLevel 解析风险等级字符串。
func ParseRiskLevel(s string) (RiskLevel, error) {
	r := RiskLevel(s)
	if !r.Valid() {
		return "", apperr.Validationf("风险等级仅支持 high/medium/low，当前值 %q", s)
	}
	return r, nil
}

// IsolationStatus 隔离许可状态。
type IsolationStatus string

const (
	IsolationApplied  IsolationStatus = "applied"
	IsolationIsolated IsolationStatus = "isolated"
	IsolationRestored IsolationStatus = "restored"
	IsolationVoided   IsolationStatus = "voided"
)

// Valid 校验隔离许可状态合法性。
func (s IsolationStatus) Valid() bool {
	switch s {
	case IsolationApplied, IsolationIsolated, IsolationRestored, IsolationVoided:
		return true
	}
	return false
}

// RuleStatus 判定规则版本状态。
type RuleStatus string

const (
	RuleDraft   RuleStatus = "draft"
	RuleActive  RuleStatus = "active"
	RuleRetired RuleStatus = "retired"
)

// Valid 校验规则状态合法性。
func (s RuleStatus) Valid() bool {
	return s == RuleDraft || s == RuleActive || s == RuleRetired
}

// CertStatus 校准证书状态。
type CertStatus string

const (
	CertValid   CertStatus = "valid"
	CertRevoked CertStatus = "revoked"
)

// Valid 校验证书状态合法性。
func (s CertStatus) Valid() bool { return s == CertValid || s == CertRevoked }

// WindowStatus 测试窗口状态。
type WindowStatus string

const (
	WindowDraft     WindowStatus = "draft"
	WindowSubmitted WindowStatus = "submitted"
	WindowApproved  WindowStatus = "approved"
	WindowRejected  WindowStatus = "rejected"
	WindowCancelled WindowStatus = "cancelled"
	WindowExpired   WindowStatus = "expired"
)

// Valid 校验窗口状态合法性。
func (s WindowStatus) Valid() bool {
	switch s {
	case WindowDraft, WindowSubmitted, WindowApproved, WindowRejected, WindowCancelled, WindowExpired:
		return true
	}
	return false
}

// TaskStatus 测试任务状态。
type TaskStatus string

const (
	TaskDraft      TaskStatus = "draft"
	TaskInProgress TaskStatus = "in_progress"
	TaskCompleted  TaskStatus = "completed"
	TaskCancelled  TaskStatus = "cancelled"
)

// Valid 校验任务状态合法性。
func (s TaskStatus) Valid() bool {
	switch s {
	case TaskDraft, TaskInProgress, TaskCompleted, TaskCancelled:
		return true
	}
	return false
}

// Conclusion 任务结论。
type Conclusion string

const (
	ConclusionPending Conclusion = "pending"
	ConclusionPass    Conclusion = "pass"
	ConclusionFail    Conclusion = "fail"
)

// Valid 校验结论合法性。
func (c Conclusion) Valid() bool {
	return c == ConclusionPending || c == ConclusionPass || c == ConclusionFail
}

// ReadingStatus 读数状态。
type ReadingStatus string

const (
	ReadingDraft    ReadingStatus = "draft"
	ReadingSealed   ReadingStatus = "sealed"
	ReadingArchived ReadingStatus = "archived"
)

// Valid 校验读数状态合法性。
func (s ReadingStatus) Valid() bool {
	return s == ReadingDraft || s == ReadingSealed || s == ReadingArchived
}

// Judged 读数判定结果。
type Judged string

const (
	JudgedNone Judged = "none"
	JudgedPass Judged = "pass"
	JudgedFail Judged = "fail"
)

// AnomalyStatus 异常工单状态。
type AnomalyStatus string

const (
	AnomalyOpen          AnomalyStatus = "open"
	AnomalyInMaintenance AnomalyStatus = "in_maintenance"
	AnomalyClosed        AnomalyStatus = "closed"
)

// Valid 校验异常工单状态合法性。
func (s AnomalyStatus) Valid() bool {
	return s == AnomalyOpen || s == AnomalyInMaintenance || s == AnomalyClosed
}

// Open 判断工单是否未关闭。
func (s AnomalyStatus) Open() bool { return s == AnomalyOpen || s == AnomalyInMaintenance }

// ReviewStatus 送电复核状态。
type ReviewStatus string

const (
	ReviewSubmitted ReviewStatus = "submitted"
	ReviewApproved  ReviewStatus = "approved"
	ReviewRejected  ReviewStatus = "rejected"
	ReviewVoided    ReviewStatus = "voided"
)

// Valid 校验复核状态合法性。
func (s ReviewStatus) Valid() bool {
	switch s {
	case ReviewSubmitted, ReviewApproved, ReviewRejected, ReviewVoided:
		return true
	}
	return false
}

// ReleaseStatus 夜航放行状态。
type ReleaseStatus string

const (
	ReleaseIssued  ReleaseStatus = "issued"
	ReleaseRevoked ReleaseStatus = "revoked"
	ReleaseExpired ReleaseStatus = "expired"
)

// Valid 校验放行状态合法性。
func (s ReleaseStatus) Valid() bool {
	return s == ReleaseIssued || s == ReleaseRevoked || s == ReleaseExpired
}

// JobStatus 后台作业状态。
type JobStatus string

const (
	JobPending JobStatus = "pending"
	JobRunning JobStatus = "running"
	JobDone    JobStatus = "done"
	JobFailed  JobStatus = "failed"
)

// Valid 校验作业状态合法性。
func (s JobStatus) Valid() bool {
	return s == JobPending || s == JobRunning || s == JobDone || s == JobFailed
}

// JobType 后台作业类型。
type JobType string

const (
	JobWindowOverdueScan JobType = "window_overdue_scan" // 逾期窗口扫描
	JobReleaseExpireScan JobType = "release_expire_scan" // 放行到期处理
	JobFailedRetry       JobType = "failed_job_retry"    // 失败作业重试
)

// Valid 校验作业类型合法性。
func (t JobType) Valid() bool {
	return t == JobWindowOverdueScan || t == JobReleaseExpireScan || t == JobFailedRetry
}
