// Package httpapi 提供 HTTP JSON 接口层：路由、中间件、统一响应与全部资源处理器。
package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"airfield/internal/apperr"
)

// errorBody 统一错误响应结构。
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"request_id"`
}

// writeJSON 输出 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError 输出统一错误响应；未知错误按 500 处理且不回显内部细节。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	ae := apperr.As(err)
	if ae == nil {
		ae = apperr.Internal(err)
		ae.Details = nil
	}
	writeJSON(w, ae.HTTPStatus, errorBody{Error: errorDetail{
		Code: ae.Code, Message: ae.Message, Details: ae.Details, RequestID: RequestID(r),
	}})
}

// decodeBody 解码请求体；空 body 视为错误。
func decodeBody(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return apperr.Validationf("请求体不是合法 JSON: %s", err.Error())
	}
	return nil
}

// queryString 读取查询字符串参数。
func queryString(r *http.Request, key string) string {
	return r.URL.Query().Get(key)
}

// queryInt 读取整数查询参数，非法值返回校验错误。
func queryInt(r *http.Request, key string, def int) (int, error) {
	s := r.URL.Query().Get(key)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, apperr.Validationf("查询参数 %s 必须为整数，当前值 %q", key, s)
	}
	return n, nil
}

// pageParams 解析游标分页参数。
func pageParams(r *http.Request) (cursor string, limit int, err error) {
	limit, err = queryInt(r, "limit", 20)
	if err != nil {
		return "", 0, err
	}
	if limit < 1 || limit > 100 {
		return "", 0, apperr.Validation("limit 必须在 1-100 之间")
	}
	return queryString(r, "cursor"), limit, nil
}

// actorOf 提取操作者标识（X-Actor 头），缺省 anonymous。
func actorOf(r *http.Request) string {
	if v := r.Header.Get("X-Actor"); v != "" {
		return v
	}
	return "anonymous"
}

// idemKey 提取幂等键：优先请求头 Idempotency-Key，其次请求体内字段（由处理器合并）。
func idemKey(r *http.Request, bodyKey string) string {
	if v := r.Header.Get("Idempotency-Key"); v != "" {
		return v
	}
	return bodyKey
}
