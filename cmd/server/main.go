// Command server 是机场助航灯光回路绝缘测试与夜航放行服务的单进程入口。
// 配置来源：PORT（端口）、DB_PATH（SQLite 数据库文件，必填）。
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"airfield/internal/audit"
	"airfield/internal/clock"
	"airfield/internal/config"
	"airfield/internal/httpapi"
	"airfield/internal/jobs"
	"airfield/internal/log"
	"airfield/internal/repository/sqlite"
	"airfield/internal/service"
)

func main() {
	if err := run(); err != nil {
		// 启动失败直接输出并退出非零
		_, _ = os.Stderr.WriteString("服务启动失败: " + err.Error() + "\n")
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := log.New(cfg.LogLevel)
	logger.Info("配置加载完成", "port", cfg.Port, "db_path", cfg.DBPath,
		"job_interval", cfg.JobInterval.String())

	// 数据库：打开可复用文件并执行迁移
	db, err := sqlite.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := sqlite.Migrate(context.Background(), db); err != nil {
		return err
	}
	logger.Info("数据库迁移完成", "db_path", cfg.DBPath)

	// 组装领域服务（注入真实时钟）
	clk := clock.Real{}
	store := sqlite.NewStore(db)
	svc := service.NewServices(service.Deps{
		Tx:    store,
		Clk:   clk,
		Log:   logger,
		Audit: audit.NewRecorder(clk),
	})

	// 后台作业调度：重启恢复中断作业并登记周期作业
	scheduler := jobs.NewScheduler(svc.Job, logger, cfg.JobInterval)
	if err := scheduler.Start(context.Background()); err != nil {
		return err
	}

	// HTTP 服务
	server := httpapi.NewServer(cfg.Addr(), svc, db, logger)

	// 信号驱动的优雅关闭
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()

	select {
	case <-ctx.Done():
		logger.Info("收到退出信号，开始优雅关闭")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}

	scheduler.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return err
	}
	logger.Info("服务已优雅关闭")
	return nil
}
