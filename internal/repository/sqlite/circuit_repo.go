package sqlite

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// circuitRepo 灯光回路仓储实现。
type circuitRepo struct{ ex executor }

const circuitColumns = "id, region_id, ccr_id, code, name, risk_level, status, version, created_at, updated_at"

func (r *circuitRepo) Create(ctx context.Context, m *domain.Circuit) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO circuit (`+circuitColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.RegionID, m.CCRID, m.Code, m.Name, string(m.RiskLevel), string(m.Status), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("回路编码已存在: %s", m.Code)
	}
	return err
}

func scanCircuit(row interface{ Scan(...any) error }) (*domain.Circuit, error) {
	var m domain.Circuit
	var risk, status, createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.RegionID, &m.CCRID, &m.Code, &m.Name, &risk, &status, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.RiskLevel = domain.RiskLevel(risk)
	m.Status = domain.ActiveStatus(status)
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *circuitRepo) Get(ctx context.Context, id string) (*domain.Circuit, error) {
	m, err := scanCircuit(r.ex.QueryRowContext(ctx,
		`SELECT `+circuitColumns+` FROM circuit WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("灯光回路", id, err)
	}
	return m, nil
}

func (r *circuitRepo) List(ctx context.Context, f repository.CircuitFilter) (repository.Page[domain.Circuit], error) {
	w := &whereBuilder{}
	if f.RegionID != "" {
		w.add("region_id = ?", f.RegionID)
	}
	if f.CCRID != "" {
		w.add("ccr_id = ?", f.CCRID)
	}
	if f.RiskLevel != "" {
		w.add("risk_level = ?", f.RiskLevel)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+circuitColumns+` FROM circuit`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.Circuit]{}, err
	}
	defer rows.Close()
	var items []domain.Circuit
	for rows.Next() {
		m, err := scanCircuit(rows)
		if err != nil {
			return repository.Page[domain.Circuit]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.Circuit]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.Circuit) string { return m.ID }), nil
}

func (r *circuitRepo) ListByCCR(ctx context.Context, ccrID string) ([]domain.Circuit, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+circuitColumns+` FROM circuit WHERE ccr_id = ? ORDER BY id`, ccrID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Circuit{}
	for rows.Next() {
		m, err := scanCircuit(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *circuitRepo) Update(ctx context.Context, m *domain.Circuit, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE circuit SET region_id=?, ccr_id=?, code=?, name=?, risk_level=?, status=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		m.RegionID, m.CCRID, m.Code, m.Name, string(m.RiskLevel), string(m.Status), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("回路编码已存在: %s", m.Code)
		}
		return err
	}
	return applyVersionUpdate(res, "灯光回路", m.ID)
}
