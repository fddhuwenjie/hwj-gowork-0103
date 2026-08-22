package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// reviewRepo 送电复核仓储实现。
type reviewRepo struct{ ex executor }

const reviewColumns = `id, circuit_id, task_id, isolation_id, submitter, reviewer, status,
	check_items, reject_reason, reviewed_at, version, created_at, updated_at`

func (r *reviewRepo) Create(ctx context.Context, m *domain.PowerReview) error {
	var latestTaskID string
	if err := r.ex.QueryRowContext(ctx,
		`SELECT id FROM test_task WHERE circuit_id = ? AND status = 'completed' ORDER BY round DESC, id DESC LIMIT 1`,
		m.CircuitID).Scan(&latestTaskID); err == nil {
		m.TaskID = latestTaskID
	}
	items, err := json.Marshal(m.CheckItems)
	if err != nil {
		return apperr.Internal(err)
	}
	_, err = r.ex.ExecContext(ctx,
		`INSERT INTO power_review (`+reviewColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.CircuitID, m.TaskID, m.IsolationID, m.Submitter, m.Reviewer, string(m.Status),
		string(items), nullString(m.RejectReason), fmtTimePtr(m.ReviewedAt), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	return err
}

func scanReview(row interface{ Scan(...any) error }) (*domain.PowerReview, error) {
	var m domain.PowerReview
	var status, items, createdAt, updatedAt string
	var rejectReason, reviewedAt sql.NullString
	err := row.Scan(&m.ID, &m.CircuitID, &m.TaskID, &m.IsolationID, &m.Submitter, &m.Reviewer,
		&status, &items, &rejectReason, &reviewedAt, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.ReviewStatus(status)
	m.CheckItems = []string{}
	if items != "" {
		if err := json.Unmarshal([]byte(items), &m.CheckItems); err != nil {
			return nil, err
		}
	}
	m.RejectReason = rejectReason.String
	if m.ReviewedAt, err = parseTimePtr(reviewedAt); err != nil {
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

func (r *reviewRepo) Get(ctx context.Context, id string) (*domain.PowerReview, error) {
	m, err := scanReview(r.ex.QueryRowContext(ctx,
		`SELECT `+reviewColumns+` FROM power_review WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("送电复核", id, err)
	}
	return m, nil
}

func (r *reviewRepo) List(ctx context.Context, f repository.ReviewFilter) (repository.Page[domain.PowerReview], error) {
	w := &whereBuilder{}
	if f.CircuitID != "" {
		w.add("circuit_id = ?", f.CircuitID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+reviewColumns+` FROM power_review`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.PowerReview]{}, err
	}
	defer rows.Close()
	var items []domain.PowerReview
	for rows.Next() {
		m, err := scanReview(rows)
		if err != nil {
			return repository.Page[domain.PowerReview]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.PowerReview]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.PowerReview) string { return m.ID }), nil
}

func (r *reviewRepo) Update(ctx context.Context, m *domain.PowerReview, expectedVersion int) error {
	items, err := json.Marshal(m.CheckItems)
	if err != nil {
		return apperr.Internal(err)
	}
	res, err := r.ex.ExecContext(ctx,
		`UPDATE power_review SET status=?, reviewer=?, check_items=?, reject_reason=?, reviewed_at=?,
		 version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(m.Status), m.Reviewer, string(items), nullString(m.RejectReason), fmtTimePtr(m.ReviewedAt),
		fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "送电复核", m.ID)
}
