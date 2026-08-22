// Package audit 提供结构化审计日志的记录能力。
// 审计条目与业务写入在同一数据库事务内提交，保证可追溯性与一致性。
package audit

import (
	"context"

	"airfield/internal/clock"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// 实体类型常量。
const (
	EntityRegion     = "region"
	EntityCCR        = "ccr"
	EntityCircuit    = "circuit"
	EntitySegment    = "segment"
	EntityIsolation  = "isolation"
	EntityWeather    = "weather"
	EntityRule       = "rule"
	EntityInstrument = "instrument"
	EntityCert       = "cert"
	EntityWindow     = "window"
	EntityTask       = "task"
	EntityReading    = "reading"
	EntityAnomaly    = "anomaly"
	EntityReview     = "power_review"
	EntityRelease    = "night_release"
	EntityJob        = "job"
)

// 动作常量。
const (
	ActionCreate   = "create"
	ActionUpdate   = "update"
	ActionDisable  = "disable"
	ActionSubmit   = "submit"
	ActionApprove  = "approve"
	ActionReject   = "reject"
	ActionCancel   = "cancel"
	ActionExpire   = "expire"
	ActionVoid     = "void"
	ActionActivate = "activate"
	ActionRetire   = "retire"
	ActionRevoke   = "revoke"
	ActionIsolate  = "isolate"
	ActionRestore  = "restore"
	ActionStart    = "start"
	ActionFinish   = "finish"
	ActionSeal     = "seal"
	ActionArchive  = "archive"
	ActionClose    = "close"
	ActionIssue    = "issue"
	ActionRetry    = "retry"
	ActionRun      = "run"
	ActionFail     = "fail"
	ActionRecover  = "recover"
)

// Recorder 审计记录器。
type Recorder struct {
	clk clock.Clock
}

// NewRecorder 创建审计记录器。
func NewRecorder(clk clock.Clock) *Recorder { return &Recorder{clk: clk} }

// Entry 描述一条审计记录。
type Entry struct {
	EntityType string
	EntityID   string
	Action     string
	Actor      string
	FromStatus string
	ToStatus   string
	Detail     map[string]any
}

// Record 在事务内追加一条审计日志。
func (r *Recorder) Record(ctx context.Context, audits repository.AuditRepo, e Entry) error {
	actor := e.Actor
	if actor == "" {
		actor = "system"
	}
	return audits.Append(ctx, &domain.AuditLog{
		ID:         ids.New("aud"),
		EntityType: e.EntityType,
		EntityID:   e.EntityID,
		Action:     e.Action,
		Actor:      actor,
		FromStatus: e.FromStatus,
		ToStatus:   e.ToStatus,
		Detail:     e.Detail,
		CreatedAt:  r.clk.Now(),
	})
}

// RecordStatus 记录一次状态变更（from→to）。
func (r *Recorder) RecordStatus(ctx context.Context, audits repository.AuditRepo,
	entityType, entityID, action, actor, from, to string, detail map[string]any) error {
	return r.Record(ctx, audits, Entry{
		EntityType: entityType, EntityID: entityID, Action: action,
		Actor: actor, FromStatus: from, ToStatus: to, Detail: detail,
	})
}
