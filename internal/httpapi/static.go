package httpapi

import (
	"embed"
	"net/http"
	"strings"

	"airfield/internal/apperr"
)

// staticFS 内嵌前端静态资源（HTML/CSS/JavaScript），由同一 Go 服务托管。
//
//go:embed all:web
var staticFS embed.FS

// serveIndex 返回前端单页入口。
func (h *Handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("web/index.html")
	if err != nil {
		writeError(w, r, apperr.Internal(err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// staticContentTypes 静态资源内容类型。
var staticContentTypes = map[string]string{
	".css":  "text/css; charset=utf-8",
	".js":   "application/javascript; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".svg":  "image/svg+xml",
	".png":  "image/png",
}

// serveStatic 返回 /static/ 下的静态文件（仅限 web 目录内）。
func (h *Handler) serveStatic(w http.ResponseWriter, r *http.Request) {
	name := PathParam(r, "file")
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") {
		writeError(w, r, apperr.NotFound("静态资源", name))
		return
	}
	data, err := staticFS.ReadFile("web/" + name)
	if err != nil {
		writeError(w, r, apperr.NotFound("静态资源", name))
		return
	}
	ct := "application/octet-stream"
	for ext, mime := range staticContentTypes {
		if strings.HasSuffix(name, ext) {
			ct = mime
			break
		}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// errMissingParam 构造缺少必填查询参数的错误。
func errMissingParam(name string) *apperr.Error {
	return apperr.Validationf("缺少必填查询参数: %s", name)
}
