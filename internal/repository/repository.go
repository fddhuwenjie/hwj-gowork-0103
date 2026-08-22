// Package repository 定义全部持久化接口与事务边界。
// 所有写操作通过 TxManager.WithinTx 在真实数据库事务内执行，
// 服务层在事务回调中组合多个仓储操作，任一步失败整体回滚。
package repository

import (
	"context"
	"time"

	"airfield/internal/domain"
)

// Page 是一页查询结果，使用游标实现稳定分页。
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// ListParams 通用分页参数：Cursor 为上一页最后一个条目的游标。
type ListParams struct {
	Cursor string
	Limit  int
}

// ---- 主数据 ----

// RegionFilter 区域查询过滤。
type RegionFilter struct {
	Status string
	ListParams
}

// RegionRepo 机场区域仓储。
type RegionRepo interface {
	Create(ctx context.Context, r *domain.Region) error
	Get(ctx context.Context, id string) (*domain.Region, error)
	GetByCode(ctx context.Context, code string) (*domain.Region, error)
	List(ctx context.Context, f RegionFilter) (Page[domain.Region], error)
	Update(ctx context.Context, r *domain.Region, expectedVersion int) error
}

// CCRFilter 调光器查询过滤。
type CCRFilter struct {
	RegionID string
	Status   string
	ListParams
}

// CCRRepo 恒流调光器仓储。
type CCRRepo interface {
	Create(ctx context.Context, c *domain.CCR) error
	Get(ctx context.Context, id string) (*domain.CCR, error)
	List(ctx context.Context, f CCRFilter) (Page[domain.CCR], error)
	Update(ctx context.Context, c *domain.CCR, expectedVersion int) error
}

// CircuitFilter 回路查询过滤。
type CircuitFilter struct {
	RegionID  string
	CCRID     string
	RiskLevel string
	Status    string
	ListParams
}

// CircuitRepo 灯光回路仓储。
type CircuitRepo interface {
	Create(ctx context.Context, c *domain.Circuit) error
	Get(ctx context.Context, id string) (*domain.Circuit, error)
	List(ctx context.Context, f CircuitFilter) (Page[domain.Circuit], error)
	ListByCCR(ctx context.Context, ccrID string) ([]domain.Circuit, error)
	Update(ctx context.Context, c *domain.Circuit, expectedVersion int) error
}

// SegmentRepo 回路区段仓储。
type SegmentRepo interface {
	Create(ctx context.Context, s *domain.Segment) error
	Get(ctx context.Context, id string) (*domain.Segment, error)
	ListByCircuit(ctx context.Context, circuitID string, onlyActive bool) ([]domain.Segment, error)
	Update(ctx context.Context, s *domain.Segment, expectedVersion int) error
}

// ---- 隔离与天气 ----

// IsolationFilter 隔离许可查询过滤。
type IsolationFilter struct {
	CircuitID string
	Status    string
	ListParams
}

// IsolationRepo 隔离许可仓储。
type IsolationRepo interface {
	Create(ctx context.Context, p *domain.IsolationPermit) error
	Get(ctx context.Context, id string) (*domain.IsolationPermit, error)
	ActiveByCircuit(ctx context.Context, circuitID string) (*domain.IsolationPermit, error)
	List(ctx context.Context, f IsolationFilter) (Page[domain.IsolationPermit], error)
	Update(ctx context.Context, p *domain.IsolationPermit, expectedVersion int) error
}

// WeatherRepo 天气等级仓储。
type WeatherRepo interface {
	Create(ctx context.Context, w *domain.WeatherLevel) error
	Current(ctx context.Context, regionID string) (*domain.WeatherLevel, error)
	List(ctx context.Context, regionID string, p ListParams) (Page[domain.WeatherLevel], error)
}

// ---- 规则与仪器 ----

// RuleFilter 规则版本查询过滤。
type RuleFilter struct {
	Status string
	ListParams
}

// RuleRepo 判定规则版本仓储。
type RuleRepo interface {
	Create(ctx context.Context, r *domain.RuleVersion) error
	Get(ctx context.Context, id string) (*domain.RuleVersion, error)
	GetByCode(ctx context.Context, code string) (*domain.RuleVersion, error)
	Active(ctx context.Context) (*domain.RuleVersion, error)
	List(ctx context.Context, f RuleFilter) (Page[domain.RuleVersion], error)
	Update(ctx context.Context, r *domain.RuleVersion, expectedVersion int) error
}

// InstrumentFilter 仪器查询过滤。
type InstrumentFilter struct {
	Status string
	ListParams
}

// InstrumentRepo 测试仪器仓储。
type InstrumentRepo interface {
	Create(ctx context.Context, i *domain.Instrument) error
	Get(ctx context.Context, id string) (*domain.Instrument, error)
	List(ctx context.Context, f InstrumentFilter) (Page[domain.Instrument], error)
	Update(ctx context.Context, i *domain.Instrument, expectedVersion int) error
}

// CertRepo 校准证书仓储。
type CertRepo interface {
	Create(ctx context.Context, c *domain.CalibrationCert) error
	Get(ctx context.Context, id string) (*domain.CalibrationCert, error)
	ListByInstrument(ctx context.Context, instrumentID string) ([]domain.CalibrationCert, error)
	// Covering 返回在给定时刻处于有效期内的证书（valid 且 issued<=t<=expires）。
	Covering(ctx context.Context, instrumentID string, t time.Time) (*domain.CalibrationCert, error)
	Update(ctx context.Context, c *domain.CalibrationCert, expectedVersion int) error
}

// ---- 窗口与任务 ----

// WindowFilter 窗口查询过滤。
type WindowFilter struct {
	CircuitID string
	Status    string
	ListParams
}

// WindowRepo 测试窗口仓储。
type WindowRepo interface {
	Create(ctx context.Context, w *domain.TestWindow) error
	Get(ctx context.Context, id string) (*domain.TestWindow, error)
	List(ctx context.Context, f WindowFilter) (Page[domain.TestWindow], error)
	// OverlappingApproved 返回与给定时段重叠的已批准窗口（同回路或同调光器回路）。
	OverlappingApproved(ctx context.Context, windowID string, start, end time.Time) ([]domain.TestWindow, error)
	// ExpiredApproved 返回计划结束时间早于 t 的已批准窗口（逾期扫描）。
	ExpiredApproved(ctx context.Context, t time.Time, limit int) ([]domain.TestWindow, error)
	Update(ctx context.Context, w *domain.TestWindow, expectedVersion int) error
}

// TaskFilter 任务查询过滤。
type TaskFilter struct {
	CircuitID  string
	Status     string
	Conclusion string
	ListParams
}

// TaskRepo 测试任务仓储。
type TaskRepo interface {
	Create(ctx context.Context, t *domain.TestTask) error
	Get(ctx context.Context, id string) (*domain.TestTask, error)
	List(ctx context.Context, f TaskFilter) (Page[domain.TestTask], error)
	// LatestByCircuit 返回回路最新一轮任务（按 round 最大、创建时间最新）。
	LatestByCircuit(ctx context.Context, circuitID string) (*domain.TestTask, error)
	// InProgressByCCR 返回同调光器下其他回路的进行中任务。
	InProgressByCCR(ctx context.Context, ccrID, excludeCircuitID string) ([]domain.TestTask, error)
	Update(ctx context.Context, t *domain.TestTask, expectedVersion int) error
}

// ReadingRepo 读数仓储。
type ReadingRepo interface {
	Create(ctx context.Context, r *domain.Reading) error
	Get(ctx context.Context, id string) (*domain.Reading, error)
	ListByTask(ctx context.Context, taskID string) ([]domain.Reading, error)
	// LevelsOfSegment 返回任务内某区段已记录（非归档）的级次列表。
	LevelsOfSegment(ctx context.Context, taskID, segmentID string) ([]int, error)
	// LastSealedAt 返回任务最后一条封存读数的时刻。
	LastSealedAt(ctx context.Context, taskID string) (*time.Time, error)
	Update(ctx context.Context, r *domain.Reading, expectedVersion int) error
}

// ---- 异常、复核与放行 ----

// AnomalyFilter 异常工单查询过滤。
type AnomalyFilter struct {
	CircuitID string
	TaskID    string
	Status    string
	ListParams
}

// AnomalyRepo 异常工单仓储。
type AnomalyRepo interface {
	Create(ctx context.Context, a *domain.AnomalyOrder) error
	Get(ctx context.Context, id string) (*domain.AnomalyOrder, error)
	List(ctx context.Context, f AnomalyFilter) (Page[domain.AnomalyOrder], error)
	// OpenCountByCircuit 回路未关闭工单数。
	OpenCountByCircuit(ctx context.Context, circuitID string) (int, error)
	// OpenCountByTask 任务未关闭工单数。
	OpenCountByTask(ctx context.Context, taskID string) (int, error)
	Update(ctx context.Context, a *domain.AnomalyOrder, expectedVersion int) error
}

// ReviewFilter 送电复核查询过滤。
type ReviewFilter struct {
	CircuitID string
	Status    string
	ListParams
}

// ReviewRepo 送电复核仓储。
type ReviewRepo interface {
	Create(ctx context.Context, r *domain.PowerReview) error
	Get(ctx context.Context, id string) (*domain.PowerReview, error)
	List(ctx context.Context, f ReviewFilter) (Page[domain.PowerReview], error)
	Update(ctx context.Context, r *domain.PowerReview, expectedVersion int) error
}

// ReleaseFilter 夜航放行查询过滤。
type ReleaseFilter struct {
	CircuitID string
	Status    string
	ListParams
}

// ReleaseRepo 夜航放行仓储。
type ReleaseRepo interface {
	Create(ctx context.Context, r *domain.NightRelease) error
	Get(ctx context.Context, id string) (*domain.NightRelease, error)
	List(ctx context.Context, f ReleaseFilter) (Page[domain.NightRelease], error)
	// IssuedByCircuit 返回回路当前有效（issued）放行单。
	IssuedByCircuit(ctx context.Context, circuitID string) (*domain.NightRelease, error)
	// Expirable 返回已签发且 expires_at 早于 t 的放行单。
	Expirable(ctx context.Context, t time.Time, limit int) ([]domain.NightRelease, error)
	Update(ctx context.Context, r *domain.NightRelease, expectedVersion int) error
}

// ---- 审计、幂等与作业 ----

// AuditFilter 审计日志查询过滤。
type AuditFilter struct {
	EntityType string
	EntityID   string
	ListParams
}

// AuditRepo 审计日志仓储（仅追加与查询）。
type AuditRepo interface {
	Append(ctx context.Context, a *domain.AuditLog) error
	List(ctx context.Context, f AuditFilter) (Page[domain.AuditLog], error)
}

// IdempotencyRecord 幂等记录。
type IdempotencyRecord struct {
	Key            string    `json:"key"`
	Method         string    `json:"method"`
	Path           string    `json:"path"`
	RequestHash    string    `json:"request_hash"`
	ResponseStatus int       `json:"response_status"`
	ResponseBody   string    `json:"response_body"`
	CreatedAt      time.Time `json:"created_at"`
}

// IdempotencyRepo 幂等记录仓储。
type IdempotencyRepo interface {
	// Get 按键查询，不存在返回 nil, nil。
	Get(ctx context.Context, key string) (*IdempotencyRecord, error)
	// Put 在同一事务内保存幂等记录。
	Put(ctx context.Context, rec *IdempotencyRecord) error
}

// JobFilter 作业查询过滤。
type JobFilter struct {
	Status string
	Type   string
	ListParams
}

// JobRepo 后台作业仓储。
type JobRepo interface {
	Create(ctx context.Context, j *domain.Job) error
	Get(ctx context.Context, id string) (*domain.Job, error)
	List(ctx context.Context, f JobFilter) (Page[domain.Job], error)
	// Due 返回到期 pending 作业（next_run_at <= t，按时间升序）。
	Due(ctx context.Context, t time.Time, limit int) ([]domain.Job, error)
	// FailedRetryable 返回失败且未超重试上限的作业。
	FailedRetryable(ctx context.Context, limit int) ([]domain.Job, error)
	// ResetRunning 进程启动时将中断的 running 作业重置为 pending。
	ResetRunning(ctx context.Context, now time.Time) (int, error)
	// HasPendingOfType 判断是否已存在同类型 pending/running 作业（周期作业防重）。
	HasPendingOfType(ctx context.Context, t domain.JobType) (bool, error)
	Update(ctx context.Context, j *domain.Job) error
}

// ---- 业务查询 ----

// QueryRepo 跨实体的业务查询仓储。
type QueryRepo interface {
	// AtRiskCircuits 临近夜航窗口（now 至 until 之间开始）仍未完成合格复测的回路。
	AtRiskCircuits(ctx context.Context, now, until time.Time) ([]domain.AtRiskCircuit, error)
	// UnreleasedTasks 已完成且未有有效放行单的任务，按风险等级与 id 稳定分页。
	UnreleasedTasks(ctx context.Context, regionID, riskLevel, cursor string, limit int) (Page[domain.UnreleasedTask], error)
	// ExpiringInstruments 校准在 [now, until] 内到期且被未来（未开始）任务占用的仪器。
	ExpiringInstruments(ctx context.Context, now, until time.Time) ([]domain.ExpiringInstrument, error)
	// CCRTrendRaw 同一调光器下各回路已完成任务的封存读数原始数据。
	CCRTrendRaw(ctx context.Context, ccrID string) ([]CCRTrendRow, error)
}

// CCRTrendRow 趋势查询原始行。
type CCRTrendRow struct {
	CircuitID   string
	CircuitCode string
	RiskLevel   string
	TaskID      string
	Round       int
	FinishedAt  *time.Time
	MinMohm     float64
}

// ---- 聚合仓储与事务 ----

// Repos 聚合全部仓储；WithinTx 回调内拿到的 Repos 绑定同一事务连接。
type Repos struct {
	Regions     RegionRepo
	CCRs        CCRRepo
	Circuits    CircuitRepo
	Segments    SegmentRepo
	Isolations  IsolationRepo
	Weather     WeatherRepo
	Rules       RuleRepo
	Instruments InstrumentRepo
	Certs       CertRepo
	Windows     WindowRepo
	Tasks       TaskRepo
	Readings    ReadingRepo
	Anomalies   AnomalyRepo
	Reviews     ReviewRepo
	Releases    ReleaseRepo
	Audits      AuditRepo
	Idem        IdempotencyRepo
	Jobs        JobRepo
	Queries     QueryRepo
}

// TxManager 事务管理器。
type TxManager interface {
	// WithinTx 在真实数据库事务中执行 fn；fn 返回错误则回滚，否则提交。
	WithinTx(ctx context.Context, fn func(r *Repos) error) error
	// Read 提供只读仓储访问（非事务）。
	Read() *Repos
}
