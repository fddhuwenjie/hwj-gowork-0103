package sqlite

import (
	"context"
	"database/sql"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// isolationRepo 隔离许可仓储实现。
type isolationRepo struct{ ex executor }

const isolationColumns = "id, circuit_id, status, operator_id, confirmer_id, isolated_at, restored_at, version, created_at, updated_at"

func (r *isolationRepo) Create(ctx context.Context, m *domain.IsolationPermit) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO isolation_permit (`+isolationColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.CircuitID, string(m.Status), m.OperatorID, nullString(m.ConfirmerID),
		fmtTimePtr(m.IsolatedAt), fmtTimePtr(m.RestoredAt), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("回路已存在未了结的隔离许可")
	}
	return err
}

// nullString 空字符串转 NULL。
func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func scanIsolation(row interface{ Scan(...any) error }) (*domain.IsolationPermit, error) {
	var m domain.IsolationPermit
	var status, createdAt, updatedAt string
	var confirmer, isolatedAt, restoredAt sql.NullString
	err := row.Scan(&m.ID, &m.CircuitID, &status, &m.OperatorID, &confirmer, &isolatedAt, &restoredAt, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.IsolationStatus(status)
	m.ConfirmerID = confirmer.String
	if m.IsolatedAt, err = parseTimePtr(isolatedAt); err != nil {
		return nil, err
	}
	if m.RestoredAt, err = parseTimePtr(restoredAt); err != nil {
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

func (r *isolationRepo) Get(ctx context.Context, id string) (*domain.IsolationPermit, error) {
	m, err := scanIsolation(r.ex.QueryRowContext(ctx,
		`SELECT `+isolationColumns+` FROM isolation_permit WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("隔离许可", id, err)
	}
	return m, nil
}

func (r *isolationRepo) ActiveByCircuit(ctx context.Context, circuitID string) (*domain.IsolationPermit, error) {
	m, err := scanIsolation(r.ex.QueryRowContext(ctx,
		`SELECT `+isolationColumns+` FROM isolation_permit
		 WHERE circuit_id = ? AND status IN ('applied','isolated') ORDER BY id DESC LIMIT 1`, circuitID))
	if err != nil {
		return nil, notFoundOrErr("隔离许可", circuitID, err)
	}
	return m, nil
}

func (r *isolationRepo) List(ctx context.Context, f repository.IsolationFilter) (repository.Page[domain.IsolationPermit], error) {
	w := &whereBuilder{}
	if f.CircuitID != "" {
		w.add("circuit_id = ?", f.CircuitID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+isolationColumns+` FROM isolation_permit`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.IsolationPermit]{}, err
	}
	defer rows.Close()
	var items []domain.IsolationPermit
	for rows.Next() {
		m, err := scanIsolation(rows)
		if err != nil {
			return repository.Page[domain.IsolationPermit]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.IsolationPermit]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.IsolationPermit) string { return m.ID }), nil
}

func (r *isolationRepo) Update(ctx context.Context, m *domain.IsolationPermit, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE isolation_permit SET status=?, operator_id=?, confirmer_id=?, isolated_at=?, restored_at=?,
		 version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(m.Status), m.OperatorID, nullString(m.ConfirmerID),
		fmtTimePtr(m.IsolatedAt), fmtTimePtr(m.RestoredAt), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("回路已存在未了结的隔离许可")
		}
		return err
	}
	return applyVersionUpdate(res, "隔离许可", m.ID)
}
