package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"airfield/internal/apperr"
)

// timeLayout 统一的时间存储格式：UTC、毫秒定宽，保证字符串排序即时间排序。
const timeLayout = "2006-01-02T15:04:05.000Z"

// fmtTime 将时间编码为存储字符串。
func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// fmtTimePtr 编码可空时间。
func fmtTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

// parseTime 解码存储字符串为时间。
func parseTime(s string) (time.Time, error) {
	t, err := time.ParseInLocation(timeLayout, s, time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("解析存储时间失败 %q: %w", s, err)
	}
	return t, nil
}

// parseTimePtr 解码可空时间。
func parseTimePtr(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := parseTime(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// executor 抽象 *sql.DB 与 *sql.Tx，使仓储可同时服务于普通查询与事务。
type executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// notFoundOrErr 将 sql.ErrNoRows 映射为 404 应用错误。
func notFoundOrErr(entity, id string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.NotFound(entity, id)
	}
	return err
}

// applyVersionUpdate 执行乐观锁更新：0 行受影响说明版本不匹配或记录不存在。
func applyVersionUpdate(res sql.Result, entity, id string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.Version(entity, id)
	}
	return nil
}

// pageWindow 计算 LIMIT 子句的取数条数（多取一条用于判断是否还有下一页）。
func pageWindow(limit int) int {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return limit + 1
}

// normalizeLimit 归一化分页大小。
func normalizeLimit(limit int) int {
	if limit <= 0 || limit > 100 {
		return 20
	}
	return limit
}

// whereBuilder 累积 WHERE 条件与参数，统一占位符风格。
type whereBuilder struct {
	clauses []string
	args    []any
}

func (w *whereBuilder) add(clause string, args ...any) {
	w.clauses = append(w.clauses, clause)
	w.args = append(w.args, args...)
}

func (w *whereBuilder) andCursor(cursor string) {
	if cursor != "" {
		w.add("id > ?", cursor)
	}
}

// sql 输出 WHERE 片段（无前缀时返回空串）。
func (w *whereBuilder) sql() string {
	if len(w.clauses) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.clauses, " AND ")
}

func (w *whereBuilder) params() []any { return w.args }
