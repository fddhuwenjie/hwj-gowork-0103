package httpapi

import "context"

// contextWithRequestID 将请求 ID 写入上下文。
func contextWithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}
