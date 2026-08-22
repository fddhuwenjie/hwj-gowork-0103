package sqlite

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// regionRepo 机场区域仓储实现。
type regionRepo struct{ ex executor }

const regionColumns = "id, code, name, description, status, version, created_at, updated_at"

func (r *regionRepo) Create(ctx context.Context, m *domain.Region) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO airport_region (`+regionColumns+`) VALUES (?,?,?,?,?,?,?,?)`,
		m.ID, m.Code, m.Name, m.Description, string(m.Status), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("区域编码已存在: %s", m.Code)
	}
	return err
}

func scanRegion(row interface{ Scan(...any) error }) (*domain.Region, error) {
	var m domain.Region
	var status string
	var createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.Code, &m.Name, &m.Description, &status, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.ActiveStatus(status)
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *regionRepo) Get(ctx context.Context, id string) (*domain.Region, error) {
	m, err := scanRegion(r.ex.QueryRowContext(ctx,
		`SELECT `+regionColumns+` FROM airport_region WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("机场区域", id, err)
	}
	return m, nil
}

func (r *regionRepo) GetByCode(ctx context.Context, code string) (*domain.Region, error) {
	m, err := scanRegion(r.ex.QueryRowContext(ctx,
		`SELECT `+regionColumns+` FROM airport_region WHERE code = ?`, code))
	if err != nil {
		return nil, notFoundOrErr("机场区域", code, err)
	}
	return m, nil
}

func (r *regionRepo) List(ctx context.Context, f repository.RegionFilter) (repository.Page[domain.Region], error) {
	w := &whereBuilder{}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+regionColumns+` FROM airport_region`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.Region]{}, err
	}
	defer rows.Close()
	var items []domain.Region
	for rows.Next() {
		m, err := scanRegion(rows)
		if err != nil {
			return repository.Page[domain.Region]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.Region]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.Region) string { return m.ID }), nil
}

func (r *regionRepo) Update(ctx context.Context, m *domain.Region, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE airport_region SET code=?, name=?, description=?, status=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		m.Code, m.Name, m.Description, string(m.Status), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("区域编码已存在: %s", m.Code)
		}
		return err
	}
	return applyVersionUpdate(res, "机场区域", m.ID)
}

// paginate 通用游标分页截断：items 长度超过 limit 时生成下一页游标。
func paginate[T any](items []T, limit int, idOf func(T) string) repository.Page[T] {
	p := repository.Page[T]{}
	if len(items) > limit {
		p.NextCursor = idOf(items[limit-1])
		items = items[:limit]
	}
	if items == nil {
		items = []T{}
	}
	p.Items = items
	return p
}
