package sqlite

import (
	"context"
	"database/sql"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
)

// readingRepo 分级施压读数仓储实现。
type readingRepo struct{ ex executor }

const readingColumns = `id, task_id, circuit_id, segment_id, round, voltage_level, resistance_mohm,
	judged, threshold_mohm, status, recorded_by, recorded_at, sealed_at, idempotency_key, version, created_at, updated_at`

func (r *readingRepo) Create(ctx context.Context, m *domain.Reading) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO reading (`+readingColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.TaskID, m.CircuitID, m.SegmentID, m.Round, m.VoltageLevel, m.ResistanceMohm,
		string(m.Judged), m.ThresholdMohm, string(m.Status), m.RecordedBy, fmtTime(m.RecordedAt),
		fmtTimePtr(m.SealedAt), nullString(m.IdempotencyKey), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("读数幂等键已被使用: %s", m.IdempotencyKey)
	}
	return err
}

func scanReading(row interface{ Scan(...any) error }) (*domain.Reading, error) {
	var m domain.Reading
	var judged, status, recordedAt, createdAt, updatedAt string
	var sealedAt, idemKey sql.NullString
	err := row.Scan(&m.ID, &m.TaskID, &m.CircuitID, &m.SegmentID, &m.Round, &m.VoltageLevel,
		&m.ResistanceMohm, &judged, &m.ThresholdMohm, &status, &m.RecordedBy, &recordedAt,
		&sealedAt, &idemKey, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Judged = domain.Judged(judged)
	m.Status = domain.ReadingStatus(status)
	if idemKey.Valid {
		m.IdempotencyKey = idemKey.String
	}
	if m.RecordedAt, err = parseTime(recordedAt); err != nil {
		return nil, err
	}
	if m.SealedAt, err = parseTimePtr(sealedAt); err != nil {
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

func (r *readingRepo) Get(ctx context.Context, id string) (*domain.Reading, error) {
	m, err := scanReading(r.ex.QueryRowContext(ctx,
		`SELECT `+readingColumns+` FROM reading WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("读数", id, err)
	}
	return m, nil
}

func (r *readingRepo) ListByTask(ctx context.Context, taskID string) ([]domain.Reading, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+readingColumns+` FROM reading
		 WHERE task_id = ? AND status IN ('sealed','draft')
		 ORDER BY segment_id, voltage_level, id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Reading{}
	for rows.Next() {
		m, err := scanReading(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *readingRepo) LevelsOfSegment(ctx context.Context, taskID, segmentID string) ([]int, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT DISTINCT voltage_level FROM reading
		 WHERE task_id = ? AND segment_id = ? AND status != 'archived' ORDER BY voltage_level`,
		taskID, segmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	levels := []int{}
	for rows.Next() {
		var lv int
		if err := rows.Scan(&lv); err != nil {
			return nil, err
		}
		levels = append(levels, lv)
	}
	return levels, rows.Err()
}

func (r *readingRepo) LastSealedAt(ctx context.Context, taskID string) (*time.Time, error) {
	var s sql.NullString
	err := r.ex.QueryRowContext(ctx,
		`SELECT MAX(sealed_at) FROM reading WHERE task_id = ? AND status = 'sealed'`, taskID).Scan(&s)
	if err != nil {
		return nil, err
	}
	return parseTimePtr(s)
}

func (r *readingRepo) Update(ctx context.Context, m *domain.Reading, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE reading SET judged=?, threshold_mohm=?, status=?, sealed_at=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		string(m.Judged), m.ThresholdMohm, string(m.Status), fmtTimePtr(m.SealedAt),
		fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "读数", m.ID)
}
