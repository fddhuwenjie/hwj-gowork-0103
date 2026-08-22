package httpapi

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	"airfield/internal/repository/sqlite"
	"airfield/internal/service"
)

// Server HTTP 服务器封装。
type Server struct {
	httpServer *http.Server
	log        *slog.Logger
}

// NewServer 组装中间件链与路由，创建 HTTP 服务器。
func NewServer(addr string, svc *service.Services, db *sql.DB, log *slog.Logger) *Server {
	h := &Handler{svc: svc, db: db, log: log}
	rt := NewRouter()
	h.RegisterRoutes(rt)
	var chain http.Handler = rt
	chain = withRecover(log, chain)
	chain = withLogging(log, chain)
	chain = withRequestID(chain)
	return &Server{
		httpServer: &http.Server{
			Addr:              addr,
			Handler:           chain,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		},
		log: log,
	}
}

// ListenAndServe 启动服务；返回 http.ErrServerClosed 表示正常关闭。
func (s *Server) ListenAndServe() error {
	s.log.Info("HTTP 服务启动", "addr", s.httpServer.Addr)
	return s.httpServer.ListenAndServe()
}

// Shutdown 优雅关闭 HTTP 服务。
func (s *Server) Shutdown(ctx context.Context) error {
	s.log.Info("HTTP 服务关闭中")
	return s.httpServer.Shutdown(ctx)
}

// PingDB 健康检查数据库连通性。
func PingDB(ctx context.Context, db *sql.DB) error {
	return sqlite.Ping(ctx, db)
}
