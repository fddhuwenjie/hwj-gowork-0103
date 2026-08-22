package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"airfield/internal/ids"
)

type ctxKeyRequestID string

const requestIDKey ctxKeyRequestID = "request_id"

// RequestID 读取请求 ID。
func RequestID(r *http.Request) string {
	if v, ok := r.Context().Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// statusRecorder 记录响应状态码用于访问日志。
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// withRequestID 注入请求 ID（尊重上游 X-Request-Id）。
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = ids.New("req")
		}
		w.Header().Set("X-Request-Id", id)
		ctx := r.Context()
		ctx = contextWithRequestID(ctx, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// withLogging 输出结构化访问日志。
func withLogging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		log.Info("http 请求",
			"request_id", RequestID(r),
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// withRecover 兜底 panic，输出统一 500 错误。
func withRecover(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				log.Error("处理器 panic", "request_id", RequestID(r), "panic", p)
				writeJSON(w, http.StatusInternalServerError, errorBody{Error: errorDetail{
					Code: "INTERNAL", Message: "服务内部错误", RequestID: RequestID(r),
				}})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
