// Package config 负责从环境变量加载服务配置。
// 支持的环境变量：
//   - PORT：HTTP 监听端口，默认 8080；
//   - DB_PATH：SQLite 数据库文件路径（必填，禁止 :memory:）；
//   - JOB_INTERVAL_SECONDS：后台作业调度间隔秒数，默认 15；
//   - SHUTDOWN_TIMEOUT_SECONDS：优雅关闭超时秒数，默认 10；
//   - LOG_LEVEL：日志级别（debug/info/warn/error），默认 info。
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 是服务的全部运行配置。
type Config struct {
	Port            int           // HTTP 监听端口
	DBPath          string        // SQLite 数据库文件路径
	JobInterval     time.Duration // 后台作业调度间隔
	ShutdownTimeout time.Duration // 优雅关闭超时
	LogLevel        string        // 日志级别
}

const (
	defaultPort           = 8080
	defaultJobIntervalSec = 15
	defaultShutdownSec    = 10
)

// Load 从环境变量加载配置并做合法性校验。
func Load() (Config, error) {
	cfg := Config{
		Port:            defaultPort,
		JobInterval:     time.Duration(defaultJobIntervalSec) * time.Second,
		ShutdownTimeout: time.Duration(defaultShutdownSec) * time.Second,
		LogLevel:        "info",
	}

	if v := strings.TrimSpace(os.Getenv("PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			return cfg, fmt.Errorf("PORT 必须是 1-65535 的整数，当前值 %q", v)
		}
		cfg.Port = p
	}

	cfg.DBPath = strings.TrimSpace(os.Getenv("DB_PATH"))
	if cfg.DBPath == "" {
		return cfg, fmt.Errorf("DB_PATH 不能为空，必须指向可复用的 SQLite 数据库文件")
	}
	if cfg.DBPath == ":memory:" || strings.Contains(cfg.DBPath, "mode=memory") {
		return cfg, fmt.Errorf("DB_PATH 禁止使用内存数据库，必须落盘以便重启恢复")
	}

	if v := strings.TrimSpace(os.Getenv("JOB_INTERVAL_SECONDS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return cfg, fmt.Errorf("JOB_INTERVAL_SECONDS 必须是正整数，当前值 %q", v)
		}
		cfg.JobInterval = time.Duration(n) * time.Second
	}

	if v := strings.TrimSpace(os.Getenv("SHUTDOWN_TIMEOUT_SECONDS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return cfg, fmt.Errorf("SHUTDOWN_TIMEOUT_SECONDS 必须是正整数，当前值 %q", v)
		}
		cfg.ShutdownTimeout = time.Duration(n) * time.Second
	}

	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		switch strings.ToLower(v) {
		case "debug", "info", "warn", "error":
			cfg.LogLevel = strings.ToLower(v)
		default:
			return cfg, fmt.Errorf("LOG_LEVEL 仅支持 debug/info/warn/error，当前值 %q", v)
		}
	}

	return cfg, nil
}

// Addr 返回 HTTP 监听地址。
func (c Config) Addr() string {
	return fmt.Sprintf(":%d", c.Port)
}
