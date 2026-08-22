package sqlite

import (
	"context"

	"airfield/internal/apperr"
	"airfield/internal/domain"
)

// segmentRepo 回路区段仓储实现。
type segmentRepo struct{ ex executor }

const segmentColumns = "id, circuit_id, seq, name, length_m, required, status, version, created_at, updated_at"

func (r *segmentRepo) Create(ctx context.Context, m *domain.Segment) error {
	required := 0
	if m.Required {
		required = 1
	}
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO circuit_segment (`+segmentColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.CircuitID, m.Seq, m.Name, m.LengthM, required, string(m.Status), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("回路内区段序号已存在: %d", m.Seq)
	}
	return err
}

func scanSegment(row interface{ Scan(...any) error }) (*domain.Segment, error) {
	var m domain.Segment
	var required int
	var status, createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.CircuitID, &m.Seq, &m.Name, &m.LengthM, &required, &status, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Required = required == 1
	m.Status = domain.ActiveStatus(status)
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if m.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *segmentRepo) Get(ctx context.Context, id string) (*domain.Segment, error) {
	m, err := scanSegment(r.ex.QueryRowContext(ctx,
		`SELECT `+segmentColumns+` FROM circuit_segment WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("回路区段", id, err)
	}
	return m, nil
}

func (r *segmentRepo) ListByCircuit(ctx context.Context, circuitID string, onlyActive bool) ([]domain.Segment, error) {
	query := `SELECT ` + segmentColumns + ` FROM circuit_segment WHERE circuit_id = ?`
	args := []any{circuitID}
	if onlyActive {
		query += ` AND status = 'active'`
	}
	query += ` ORDER BY seq`
	rows, err := r.ex.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Segment{}
	for rows.Next() {
		m, err := scanSegment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *segmentRepo) Update(ctx context.Context, m *domain.Segment, expectedVersion int) error {
	required := 0
	if m.Required {
		required = 1
	}
	res, err := r.ex.ExecContext(ctx,
		`UPDATE circuit_segment SET seq=?, name=?, length_m=?, required=?, status=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		m.Seq, m.Name, m.LengthM, required, string(m.Status), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("回路内区段序号已存在: %d", m.Seq)
		}
		return err
	}
	return applyVersionUpdate(res, "回路区段", m.ID)
}
