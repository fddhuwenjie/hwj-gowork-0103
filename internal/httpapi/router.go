package httpapi

import (
	"context"
	"net/http"
	"strings"

	"airfield/internal/apperr"
)

// go.mod 语言版本为 go 1.21，net/http.ServeMux 的增强模式（方法前缀与通配符）
// 在该语言版本下被禁用，因此这里实现一个轻量路由器：
// 支持 "POST /api/regions/{id}" 形式的路径模板与路径参数提取。

type ctxKey string

const ctxKeyParams ctxKey = "path_params"

// PathParam 从请求上下文中读取路径参数。
func PathParam(r *http.Request, name string) string {
	if m, ok := r.Context().Value(ctxKeyParams).(map[string]string); ok {
		return m[name]
	}
	return ""
}

type route struct {
	method string
	parts  []string
	h      http.HandlerFunc
}

// Router 轻量 HTTP 路由器。
type Router struct {
	routes []route
}

// NewRouter 创建路由器。
func NewRouter() *Router { return &Router{} }

// Handle 注册路由。pattern 形如 "/api/regions/{id}/disable"。
func (rt *Router) Handle(method, pattern string, h http.HandlerFunc) {
	rt.routes = append(rt.routes, route{method: method, parts: splitPath(pattern), h: h})
}

// GET/POST/PATCH 便捷注册。
func (rt *Router) GET(pattern string, h http.HandlerFunc)   { rt.Handle(http.MethodGet, pattern, h) }
func (rt *Router) POST(pattern string, h http.HandlerFunc)  { rt.Handle(http.MethodPost, pattern, h) }
func (rt *Router) PATCH(pattern string, h http.HandlerFunc) { rt.Handle(http.MethodPatch, pattern, h) }

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// match 判断请求路径是否匹配模板，匹配时返回路径参数。
func matchParts(parts []string, path string) (map[string]string, bool) {
	segs := splitPath(path)
	if len(segs) != len(parts) {
		return nil, false
	}
	params := map[string]string{}
	for i, p := range parts {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			params[p[1:len(p)-1]] = segs[i]
			continue
		}
		if p != segs[i] {
			return nil, false
		}
	}
	return params, true
}

// ServeHTTP 实现 http.Handler。
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	methodMatched := false
	for _, rt0 := range rt.routes {
		params, ok := matchParts(rt0.parts, r.URL.Path)
		if !ok {
			continue
		}
		if rt0.method != r.Method {
			methodMatched = true
			continue
		}
		ctx := context.WithValue(r.Context(), ctxKeyParams, params)
		rt0.h(w, r.WithContext(ctx))
		return
	}
	if methodMatched {
		writeError(w, r, apperr.Validation("该路径不支持此请求方法").WithDetail("hint", "method_not_allowed"))
		return
	}
	writeError(w, r, apperr.NotFound("路由", r.Method+" "+r.URL.Path))
}
