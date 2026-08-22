package sqlite

import (
	"context"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// instrumentRepo 测试仪器仓储实现。
type instrumentRepo struct{ ex executor }

const instrumentColumns = "id, code, name, model, status, version, created_at, updated_at"

func (r *instrumentRepo) Create(ctx context.Context, m *domain.Instrument) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO instrument (`+instrumentColumns+`) VALUES (?,?,?,?,?,?,?,?)`,
		m.ID, m.Code, m.Name, m.Model, string(m.Status), m.Version,
		fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("仪器编码已存在: %s", m.Code)
	}
	return err
}

func scanInstrument(row interface{ Scan(...any) error }) (*domain.Instrument, error) {
	var m domain.Instrument
	var status, createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.Code, &m.Name, &m.Model, &status, &m.Version, &createdAt, &updatedAt)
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

func (r *instrumentRepo) Get(ctx context.Context, id string) (*domain.Instrument, error) {
	m, err := scanInstrument(r.ex.QueryRowContext(ctx,
		`SELECT `+instrumentColumns+` FROM instrument WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("测试仪器", id, err)
	}
	return m, nil
}

func (r *instrumentRepo) List(ctx context.Context, f repository.InstrumentFilter) (repository.Page[domain.Instrument], error) {
	w := &whereBuilder{}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+instrumentColumns+` FROM instrument`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.Instrument]{}, err
	}
	defer rows.Close()
	var items []domain.Instrument
	for rows.Next() {
		m, err := scanInstrument(rows)
		if err != nil {
			return repository.Page[domain.Instrument]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.Instrument]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.Instrument) string { return m.ID }), nil
}

func (r *instrumentRepo) Update(ctx context.Context, m *domain.Instrument, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE instrument SET code=?, name=?, model=?, status=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		m.Code, m.Name, m.Model, string(m.Status), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("仪器编码已存在: %s", m.Code)
		}
		return err
	}
	return applyVersionUpdate(res, "测试仪器", m.ID)
}

// certRepo 校准证书仓储实现。
type certRepo struct{ ex executor }

const certColumns = "id, instrument_id, cert_no, issued_at, expires_at, status, version, created_at, updated_at"

func (r *certRepo) Create(ctx context.Context, m *domain.CalibrationCert) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO calibration_cert (`+certColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		m.ID, m.InstrumentID, m.CertNo, fmtTime(m.IssuedAt), fmtTime(m.ExpiresAt), string(m.Status),
		m.Version, fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("证书编号已存在: %s", m.CertNo)
	}
	return err
}

func scanCert(row interface{ Scan(...any) error }) (*domain.CalibrationCert, error) {
	var m domain.CalibrationCert
	var status, issuedAt, expiresAt, createdAt, updatedAt string
	err := row.Scan(&m.ID, &m.InstrumentID, &m.CertNo, &issuedAt, &expiresAt, &status, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.CertStatus(status)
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

func (r *certRepo) Get(ctx context.Context, id string) (*domain.CalibrationCert, error) {
	m, err := scanCert(r.ex.QueryRowContext(ctx,
		`SELECT `+certColumns+` FROM calibration_cert WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("校准证书", id, err)
	}
	return m, nil
}

func (r *certRepo) ListByInstrument(ctx context.Context, instrumentID string) ([]domain.CalibrationCert, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+certColumns+` FROM calibration_cert WHERE instrument_id = ? ORDER BY expires_at DESC`, instrumentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.CalibrationCert{}
	for rows.Next() {
		m, err := scanCert(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *certRepo) Covering(ctx context.Context, instrumentID string, t time.Time) (*domain.CalibrationCert, error) {
	m, err := scanCert(r.ex.QueryRowContext(ctx,
		`SELECT `+certColumns+` FROM calibration_cert
		 WHERE instrument_id = ? AND status = 'valid' AND issued_at <= ? AND expires_at >= ?
		 ORDER BY expires_at DESC LIMIT 1`,
		instrumentID, fmtTime(t), fmtTime(t)))
	if err != nil {
		return nil, notFoundOrErr("校准证书", instrumentID, err)
	}
	return m, nil
}

func (r *certRepo) Update(ctx context.Context, m *domain.CalibrationCert, expectedVersion int) error {
	res, err := r.ex.ExecContext(ctx,
		`UPDATE calibration_cert SET status=?, issued_at=?, expires_at=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		string(m.Status), fmtTime(m.IssuedAt), fmtTime(m.ExpiresAt), fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "校准证书", m.ID)
}
