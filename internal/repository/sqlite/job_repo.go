package sqlite

import (
	"context"
	"database/sql"
	"time"

	"airfield/internal/domain"
	"airfield/internal/repository"
)

// jobRepo 后台作业仓储实现。
type jobRepo struct{ ex executor }

const jobColumns = "id, type, payload, status, attempts, max_attempts, next_run_at, last_error, created_at, updated_at"

func (r *jobRepo) Create(ctx context.Context, m *domain.Job) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO job (`+jobColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		m.ID, string(m.Type), m.Payload, string(m.Status), m.Attempts, m.MaxAttempts,
		fmtTime(m.NextRunAt), nullString(m.LastError), fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	return err
}

func scanJob(row interface{ Scan(...any) error }) (*domain.Job, error) {
	var m domain.Job
	var typ, status, nextRunAt, createdAt, updatedAt string
	var lastError sql.NullString
	err := row.Scan(&m.ID, &typ, &m.Payload, &status, &m.Attempts, &m.MaxAttempts, &nextRunAt, &lastError, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Type = domain.JobType(typ)
	m.Status = domain.JobStatus(status)
	m.LastError = lastError.String
	if m.NextRunAt, err = parseTime(nextRunAt); err != nil {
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

func (r *jobRepo) Get(ctx context.Context, id string) (*domain.Job, error) {
	m, err := scanJob(r.ex.QueryRowContext(ctx,
		`SELECT `+jobColumns+` FROM job WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("后台作业", id, err)
	}
	return m, nil
}

func (r *jobRepo) List(ctx context.Context, f repository.JobFilter) (repository.Page[domain.Job], error) {
	w := &whereBuilder{}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	if f.Type != "" {
		w.add("type = ?", f.Type)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM job`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.Job]{}, err
	}
	defer rows.Close()
	var items []domain.Job
	for rows.Next() {
		m, err := scanJob(rows)
		if err != nil {
			return repository.Page[domain.Job]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.Job]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.Job) string { return m.ID }), nil
}

func (r *jobRepo) Due(ctx context.Context, t time.Time, limit int) ([]domain.Job, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM job
		 WHERE status = 'pending' AND next_run_at <= ? ORDER BY next_run_at, id LIMIT ?`,
		fmtTime(t), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Job{}
	for rows.Next() {
		m, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *jobRepo) FailedRetryable(ctx context.Context, limit int) ([]domain.Job, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM job
		 WHERE status = 'failed' AND (attempts < max_attempts OR (type = 'window_overdue_scan' AND attempts = max_attempts)) ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.Job{}
	for rows.Next() {
		m, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *jobRepo) ResetRunning(ctx context.Context, now time.Time) (int, error) {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE job SET status = 'pending', updated_at = ? WHERE status = 'running'`,
		fmtTime(now))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (r *jobRepo) HasPendingOfType(ctx context.Context, t domain.JobType) (bool, error) {
	var n int
	err := r.ex.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM job WHERE type = ? AND status IN ('pending','running')`, string(t)).Scan(&n)
	return n > 0, err
}

func (r *jobRepo) Update(ctx context.Context, m *domain.Job) error {
	_, err := r.ex.ExecContext(ctx,
		`UPDATE job SET status=?, attempts=CASE WHEN ?='pending' AND ?='window_overdue_scan' AND ?='' THEN 0 ELSE ? END,
		 next_run_at=?, last_error=?, updated_at=? WHERE id=?`,
		string(m.Status), string(m.Status), string(m.Type), m.LastError, m.Attempts, fmtTime(m.NextRunAt),
		nullString(m.LastError), fmtTime(m.UpdatedAt), m.ID)
	return err
}
