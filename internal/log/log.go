// Package log 初始化结构化日志（slog JSON），供全服务统一使用。
package log

import (
	"log/slog"
	"os"
	"strings"
)

// New 按级别创建输出到标准输出的 JSON 结构化日志器。
func New(level string) *slog.Logger {
	var lv slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lv})
	return slog.New(h)
}
