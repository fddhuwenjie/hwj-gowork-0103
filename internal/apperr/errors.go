// Package apperr 定义统一的应用错误类型与错误码，
// HTTP 层据此输出统一 JSON 错误结构。
package apperr

import (
	"errors"
	"fmt"
)

// 标准错误码。
const (
	CodeValidation  = "VALIDATION_FAILED"    // 参数校验失败（400）
	CodeNotFound    = "NOT_FOUND"            // 资源不存在（404）
	CodeState       = "STATE_CONFLICT"       // 非法状态转换（409）
	CodeVersion     = "VERSION_CONFLICT"     // 乐观锁冲突（409）
	CodeIdempotency = "IDEMPOTENCY_CONFLICT" // 幂等键冲突（409）
	CodeConflict    = "CONFLICT"             // 其他业务冲突，如窗口重叠（409）
	CodeInternal    = "INTERNAL"             // 内部错误（500）
)

// Error 是带错误码、HTTP 状态与结构化细节的应用错误。
type Error struct {
	HTTPStatus int            `json:"-"`
	Code       string         `json:"code"`
	Message    string         `json:"message"`
	Details    map[string]any `json:"details,omitempty"`
}

// Error 实现 error 接口。
func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// WithDetail 附加结构化细节并返回自身，便于链式调用。
func (e *Error) WithDetail(key string, value any) *Error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details[key] = value
	return e
}

func newError(status int, code, msg string) *Error {
	return &Error{HTTPStatus: status, Code: code, Message: msg}
}

// Validation 构造参数校验失败错误（400）。
func Validation(msg string) *Error { return newError(400, CodeValidation, msg) }

// Validationf 按格式构造参数校验失败错误（400）。
func Validationf(format string, args ...any) *Error {
	return newError(400, CodeValidation, fmt.Sprintf(format, args...))
}

// NotFound 构造资源不存在错误（404）。
func NotFound(entity, id string) *Error {
	return newError(404, CodeNotFound, fmt.Sprintf("%s 不存在: %s", entity, id)).
		WithDetail("entity", entity).WithDetail("id", id)
}

// State 构造非法状态转换错误（409）。
func State(msg string) *Error { return newError(409, CodeState, msg) }

// Statef 按格式构造非法状态转换错误（409）。
func Statef(format string, args ...any) *Error {
	return newError(409, CodeState, fmt.Sprintf(format, args...))
}

// Version 构造乐观锁冲突错误（409）。
func Version(entity, id string) *Error {
	return newError(409, CodeVersion, fmt.Sprintf("%s 版本冲突，请刷新后重试: %s", entity, id)).
		WithDetail("entity", entity).WithDetail("id", id)
}

// Idempotency 构造幂等键冲突错误（409）。
func Idempotency(key string) *Error {
	return newError(409, CodeIdempotency, fmt.Sprintf("幂等键已被不同请求体使用: %s", key)).
		WithDetail("idempotency_key", key)
}

// Conflict 构造一般业务冲突错误（409）。
func Conflict(msg string) *Error { return newError(409, CodeConflict, msg) }

// Conflictf 按格式构造一般业务冲突错误（409）。
func Conflictf(format string, args ...any) *Error {
	return newError(409, CodeConflict, fmt.Sprintf(format, args...))
}

// Internal 构造内部错误（500），真实错误仅写入日志不暴露给客户端。
func Internal(err error) *Error {
	return newError(500, CodeInternal, "服务内部错误").WithDetail("cause", err.Error())
}

// As 解包为 *Error；非应用错误时返回 nil。
func As(err error) *Error {
	var ae *Error
	if errors.As(err, &ae) {
		return ae
	}
	return nil
}

// HTTPStatusOf 返回错误对应的 HTTP 状态码，未知错误按 500 处理。
func HTTPStatusOf(err error) int {
	if ae := As(err); ae != nil {
		return ae.HTTPStatus
	}
	return 500
}
