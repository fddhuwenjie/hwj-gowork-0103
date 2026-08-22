package sqlite

import (
	"context"
	"database/sql"

	"airfield/internal/domain"
	"airfield/internal/repository"
)

// anomalyRepo 异常工单仓储实现。
type anomalyRepo struct{ ex executor }

const anomalyColumns = `id, task_id, circuit_id, segment_id, reading_id, title, description, risk_level,
	status, maintenance_note, closed_by, closed_at, version, created_at, updated_at`

func (r *anomalyRepo) Create(ctx context.Context, m *domain.AnomalyOrder) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO anomaly_order (`+anomalyColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.TaskID, m.CircuitID, m.SegmentID, nullString(m.ReadingID), m.Title, m.Description,
		string(m.RiskLevel), string(m.Status), nullString(m.MaintenanceNote), nullString(m.ClosedBy),
		fmtTimePtr(m.ClosedAt), m.Version, fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	return err
}

func scanAnomaly(row interface{ Scan(...any) error }) (*domain.AnomalyOrder, error) {
	var m domain.AnomalyOrder
	var risk, status, createdAt, updatedAt string
	var readingID, note, closedBy, closedAt sql.NullString
	err := row.Scan(&m.ID, &m.TaskID, &m.CircuitID, &m.SegmentID, &readingID, &m.Title, &m.Description,
		&risk, &status, &note, &closedBy, &closedAt, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.RiskLevel = domain.RiskLevel(risk)
	m.Status = domain.AnomalyStatus(status)
	m.ReadingID = readingID.String
	m.MaintenanceNote = note.String
	m.ClosedBy = closedBy.String
	if m.ClosedAt, err = parseTimePtr(closedAt); err != nil {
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

func (r *anomalyRepo) Get(ctx context.Context, id string) (*domain.AnomalyOrder, error) {
	m, err := scanAnomaly(r.ex.QueryRowContext(ctx,
		`SELECT `+anomalyColumns+` FROM anomaly_order WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("异常工单", id, err)
	}
	return m, nil
}

func (r *anomalyRepo) List(ctx context.Context, f repository.AnomalyFilter) (repository.Page[domain.AnomalyOrder], error) {
	w := &whereBuilder{}
	if f.CircuitID != "" {
		w.add("circuit_id = ?", f.CircuitID)
	}
	if f.TaskID != "" {
		w.add("task_id = ?", f.TaskID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+anomalyColumns+` FROM anomaly_order`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.AnomalyOrder]{}, err
	}
	defer rows.Close()
	var items []domain.AnomalyOrder
	for rows.Next() {
		m, err := scanAnomaly(rows)
		if err != nil {
			return repository.Page[domain.AnomalyOrder]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.AnomalyOrder]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.AnomalyOrder) string { return m.ID }), nil
}

func (r *anomalyRepo) OpenCountByCircuit(ctx context.Context, circuitID string) (int, error) {
	var n int
	err := r.ex.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM anomaly_order
		 WHERE circuit_id = ? AND status IN ('open','in_maintenance')`,
		circuitID).Scan(&n)
	return n, err
}

func (r *anomalyRepo) OpenCountByTask(ctx context.Context, taskID string) (int, error) {
	var n int
	err := r.ex.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM anomaly_order WHERE task_id = ? AND status IN ('open','in_maintenance')`,
		taskID).Scan(&n)
	return n, err
}

func (r *anomalyRepo) Update(ctx context.Context, m *domain.AnomalyOrder, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE anomaly_order SET status=?, maintenance_note=?, closed_by=?, closed_at=?,
		 version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(m.Status), nullString(m.MaintenanceNote), nullString(m.ClosedBy), fmtTimePtr(m.ClosedAt),
		fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "异常工单", m.ID)
}
