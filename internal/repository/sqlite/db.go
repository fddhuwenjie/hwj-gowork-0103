// Package sqlite 提供 repository 接口的 SQLite 实现。
// 使用 database/sql 与 modernc.org/sqlite 纯 Go 嵌入式驱动，
// 数据库落盘于 DB_PATH 指定的文件，禁止内存模式。
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // 注册 "sqlite" 驱动
)

// Open 打开（不存在则创建）SQLite 数据库文件并设置生产可用参数。
// path 必须是文件路径，拒绝内存模式；父目录不存在时自动创建。
func Open(path string) (*sql.DB, error) {
	if path == "" || path == ":memory:" || strings.Contains(path, "mode=memory") {
		return nil, fmt.Errorf("数据库路径必须是可复用文件，禁止 :memory:")
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建数据库目录失败: %w", err)
		}
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// 单进程服务：串行化连接，配合 WAL 与 busy_timeout 避免 SQLITE_BUSY，
	// 同时保证事务内读己之写的可见性。
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("数据库连通性检查失败: %w", err)
	}
	return db, nil
}

// Ping 供健康检查使用。
func Ping(ctx context.Context, db *sql.DB) error {
	return db.PingContext(ctx)
}
