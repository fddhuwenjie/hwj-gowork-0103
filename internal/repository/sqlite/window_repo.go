package sqlite

import (
	"context"
	"strings"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// windowRepo 测试窗口仓储实现。
type windowRepo struct{ ex executor }

const windowColumns = "id, circuit_id, planned_start, planned_end, status, applicant, approver, idempotency_key, version, created_at, updated_at"

func (r *windowRepo) Create(ctx context.Context, m *domain.TestWindow) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO test_window (`+windowColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.CircuitID, fmtTime(m.PlannedStart), fmtTime(m.PlannedEnd), string(m.Status),
		m.Applicant, m.Approver, nullString(m.IdempotencyKey), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("窗口幂等键已被使用: %s", m.IdempotencyKey)
	}
	return err
}

func scanWindow(row interface{ Scan(...any) error }) (*domain.TestWindow, error) {
	var m domain.TestWindow
	var status, start, end, createdAt, updatedAt string
	var idemKey *string
	err := row.Scan(&m.ID, &m.CircuitID, &start, &end, &status, &m.Applicant, &m.Approver, &idemKey, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.WindowStatus(status)
	if idemKey != nil {
		m.IdempotencyKey = *idemKey
	}
	if m.PlannedStart, err = parseTime(start); err != nil {
		return nil, err
	}
	if m.PlannedEnd, err = parseTime(end); err != nil {
		return nil, err
	}
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *windowRepo) Get(ctx context.Context, id string) (*domain.TestWindow, error) {
	m, err := scanWindow(r.ex.QueryRowContext(ctx,
		`SELECT `+windowColumns+` FROM test_window WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("测试窗口", id, err)
	}
	return m, nil
}

func (r *windowRepo) List(ctx context.Context, f repository.WindowFilter) (repository.Page[domain.TestWindow], error) {
	w := &whereBuilder{}
	if f.CircuitID != "" {
		w.add("circuit_id = ?", f.CircuitID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+windowColumns+` FROM test_window`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.TestWindow]{}, err
	}
	defer rows.Close()
	var items []domain.TestWindow
	for rows.Next() {
		m, err := scanWindow(rows)
		if err != nil {
			return repository.Page[domain.TestWindow]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.TestWindow]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.TestWindow) string { return m.ID }), nil
}

// prefixCols 为逗号分隔的列清单统一添加表别名前缀。
func prefixCols(alias, cols string) string {
	parts := strings.Split(cols, ", ")
	for i := range parts {
		parts[i] = alias + "." + parts[i]
	}
	return strings.Join(parts, ", ")
}

// OverlappingApproved 查找互斥冲突窗口：同一回路或共用同一调光器的回路，
// 已批准且时间段 [start,end) 与之重叠的窗口（排除自身）。
func (r *windowRepo) OverlappingApproved(ctx context.Context, windowID string, start, end time.Time) ([]domain.TestWindow, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+prefixCols("w", windowColumns)+` FROM test_window w
		 JOIN circuit c1 ON c1.id = w.circuit_id
		 JOIN test_window self ON self.id = ?
		 JOIN circuit c2 ON c2.id = self.circuit_id
		 WHERE w.id != ? AND w.status = 'approved'
		   AND (w.circuit_id = self.circuit_id OR c1.ccr_id = c2.ccr_id)
		   AND w.planned_start < ? AND w.planned_end > ?
		 ORDER BY w.id`,
		windowID, windowID, fmtTime(end), fmtTime(start))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.TestWindow{}
	for rows.Next() {
		m, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

// ExpiredApproved 返回计划结束时间早于 t 的已批准窗口。
func (r *windowRepo) ExpiredApproved(ctx context.Context, t time.Time, limit int) ([]domain.TestWindow, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+windowColumns+` FROM test_window
		 WHERE status = 'approved' AND planned_end < ? ORDER BY planned_end LIMIT ?`,
		fmtTime(t), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.TestWindow{}
	for rows.Next() {
		m, err := scanWindow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *windowRepo) Update(ctx context.Context, m *domain.TestWindow, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE test_window SET planned_start=?, planned_end=?, status=?, applicant=?, approver=?,
		 version=version+1, updated_at=? WHERE id=? AND version=?`,
		fmtTime(m.PlannedStart), fmtTime(m.PlannedEnd), string(m.Status), m.Applicant, m.Approver,
		fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "测试窗口", m.ID)
}
