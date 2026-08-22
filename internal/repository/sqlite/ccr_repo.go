package sqlite

import (
	"context"
	"strings"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// ccrRepo 恒流调光器仓储实现。
type ccrRepo struct{ ex executor }

const ccrColumns = "id, region_id, code, name, model, status, version, created_at, updated_at"

// isUniqueViolation 判断 SQLite 唯一约束冲突。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed")
}

func (r *ccrRepo) Create(ctx context.Context, m *domain.CCR) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO ccr (`+ccrColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		m.ID, m.RegionID, m.Code, m.Name, m.Model, string(m.Status), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("调光器编码已存在: %s", m.Code)
	}
	return err
}

func scanCCR(row interface{ Scan(...any) error }) (*domain.CCR, error) {
	var m domain.CCR
	var status, createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.RegionID, &m.Code, &m.Name, &m.Model, &status, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.CCRStatus(status)
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *ccrRepo) Get(ctx context.Context, id string) (*domain.CCR, error) {
	m, err := scanCCR(r.ex.QueryRowContext(ctx,
		`SELECT `+ccrColumns+` FROM ccr WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("恒流调光器", id, err)
	}
	return m, nil
}

func (r *ccrRepo) List(ctx context.Context, f repository.CCRFilter) (repository.Page[domain.CCR], error) {
	w := &whereBuilder{}
	if f.RegionID != "" {
		w.add("region_id = ?", f.RegionID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+ccrColumns+` FROM ccr`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.CCR]{}, err
	}
	defer rows.Close()
	var items []domain.CCR
	for rows.Next() {
		m, err := scanCCR(rows)
		if err != nil {
			return repository.Page[domain.CCR]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.CCR]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.CCR) string { return m.ID }), nil
}

func (r *ccrRepo) Update(ctx context.Context, m *domain.CCR, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE ccr SET region_id=?, code=?, name=?, model=?, status=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		m.RegionID, m.Code, m.Name, m.Model, string(m.Status), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("调光器编码已存在: %s", m.Code)
		}
		return err
	}
	return applyVersionUpdate(res, "恒流调光器", m.ID)
}
