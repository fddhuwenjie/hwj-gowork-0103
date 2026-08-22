package sqlite

import (
	"context"
	"database/sql"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// releaseRepo 夜航放行仓储实现。
type releaseRepo struct{ ex executor }

const releaseColumns = `id, circuit_id, task_id, power_review_id, status, issued_by, issued_at,
	expires_at, revoke_reason, idempotency_key, version, created_at, updated_at`

func (r *releaseRepo) Create(ctx context.Context, m *domain.NightRelease) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO night_release (`+releaseColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.CircuitID, m.TaskID, m.PowerReviewID, string(m.Status), m.IssuedBy,
		fmtTime(m.IssuedAt), fmtTime(m.ExpiresAt), nullString(m.RevokeReason),
		nullString(m.IdempotencyKey), m.Version, fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("放行幂等键已被使用: %s", m.IdempotencyKey)
	}
	return err
}

func scanRelease(row interface{ Scan(...any) error }) (*domain.NightRelease, error) {
	var m domain.NightRelease
	var status, issuedAt, expiresAt, createdAt, updatedAt string
	var revokeReason, idemKey sql.NullString
	err := row.Scan(&m.ID, &m.CircuitID, &m.TaskID, &m.PowerReviewID, &status, &m.IssuedBy,
		&issuedAt, &expiresAt, &revokeReason, &idemKey, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.ReleaseStatus(status)
	m.RevokeReason = revokeReason.String
	if idemKey.Valid {
		m.IdempotencyKey = idemKey.String
	}
	if m.IssuedAt, err = parseTime(issuedAt); err != nil {
		return nil, err
	}
	if m.ExpiresAt, err = parseTime(expiresAt); err != nil {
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

func (r *releaseRepo) Get(ctx context.Context, id string) (*domain.NightRelease, error) {
	m, err := scanRelease(r.ex.QueryRowContext(ctx,
		`SELECT `+releaseColumns+` FROM night_release WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("夜航放行", id, err)
	}
	return m, nil
}

func (r *releaseRepo) List(ctx context.Context, f repository.ReleaseFilter) (repository.Page[domain.NightRelease], error) {
	w := &whereBuilder{}
	if f.CircuitID != "" {
		w.add("circuit_id = ?", f.CircuitID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+releaseColumns+` FROM night_release`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.NightRelease]{}, err
	}
	defer rows.Close()
	var items []domain.NightRelease
	for rows.Next() {
		m, err := scanRelease(rows)
		if err != nil {
			return repository.Page[domain.NightRelease]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.NightRelease]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.NightRelease) string { return m.ID }), nil
}

func (r *releaseRepo) IssuedByCircuit(ctx context.Context, circuitID string) (*domain.NightRelease, error) {
	m, err := scanRelease(r.ex.QueryRowContext(ctx,
		`SELECT `+releaseColumns+` FROM night_release
		 WHERE circuit_id = ? AND status = 'issued' ORDER BY id DESC LIMIT 1`, circuitID))
	if err != nil {
		return nil, notFoundOrErr("夜航放行", circuitID, err)
	}
	return m, nil
}

func (r *releaseRepo) Expirable(ctx context.Context, t time.Time, limit int) ([]domain.NightRelease, error) {
	queryUntil := t.Add(15 * time.Minute)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+releaseColumns+` FROM night_release
		 WHERE status = 'issued' AND expires_at <= ? ORDER BY expires_at LIMIT ?`,
		fmtTime(queryUntil), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.NightRelease{}
	for rows.Next() {
		m, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *releaseRepo) Update(ctx context.Context, m *domain.NightRelease, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE night_release SET status=?, revoke_reason=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		string(m.Status), nullString(m.RevokeReason), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "夜航放行", m.ID)
}
