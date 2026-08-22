package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// ruleRepo 判定规则版本仓储实现。
type ruleRepo struct{ ex executor }

const ruleColumns = "id, code, status, content, created_by, activated_at, version, created_at, updated_at"

func (r *ruleRepo) Create(ctx context.Context, m *domain.RuleVersion) error {
	content, err := json.Marshal(m.Content)
	if err != nil {
		return apperr.Internal(err)
	}
	_, err = r.ex.ExecContext(ctx,
		`INSERT INTO rule_version (`+ruleColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		m.ID, m.Code, string(m.Status), string(content), m.CreatedBy,
		fmtTimePtr(m.ActivatedAt), m.Version, fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("规则编码已存在: %s", m.Code)
	}
	if err != nil {
		return apperr.Internal(err)
	}
	return nil
}

func scanRule(row interface{ Scan(...any) error }) (*domain.RuleVersion, error) {
	var m domain.RuleVersion
	var status, content, createdAt, updatedAt string
	var activatedAt sql.NullString
	err := row.Scan(&m.ID, &m.Code, &status, &content, &m.CreatedBy, &activatedAt, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.RuleStatus(status)
	if err := json.Unmarshal([]byte(content), &m.Content); err != nil {
		return nil, err
	}
	if m.ActivatedAt, err = parseTimePtr(activatedAt); err != nil {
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

func (r *ruleRepo) Get(ctx context.Context, id string) (*domain.RuleVersion, error) {
	m, err := scanRule(r.ex.QueryRowContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_version WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("判定规则版本", id, err)
	}
	return m, nil
}

func (r *ruleRepo) GetByCode(ctx context.Context, code string) (*domain.RuleVersion, error) {
	m, err := scanRule(r.ex.QueryRowContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_version WHERE code = ?`, code))
	if err != nil {
		return nil, notFoundOrErr("判定规则版本", code, err)
	}
	return m, nil
}

func (r *ruleRepo) Active(ctx context.Context) (*domain.RuleVersion, error) {
	m, err := scanRule(r.ex.QueryRowContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_version WHERE status = 'active' LIMIT 1`))
	if err != nil {
		return nil, notFoundOrErr("判定规则版本", "active", err)
	}
	return m, nil
}

func (r *ruleRepo) List(ctx context.Context, f repository.RuleFilter) (repository.Page[domain.RuleVersion], error) {
	w := &whereBuilder{}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+ruleColumns+` FROM rule_version`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.RuleVersion]{}, err
	}
	defer rows.Close()
	var items []domain.RuleVersion
	for rows.Next() {
		m, err := scanRule(rows)
		if err != nil {
			return repository.Page[domain.RuleVersion]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.RuleVersion]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.RuleVersion) string { return m.ID }), nil
}

func (r *ruleRepo) Update(ctx context.Context, m *domain.RuleVersion, expectedVersion int) error {
	content, err := json.Marshal(m.Content)
	if err != nil {
		return apperr.Internal(err)
	}
	res, err := r.ex.ExecContext(ctx,
		`UPDATE rule_version SET code=?, status=?, content=?, created_by=?, activated_at=?, version=version+1, updated_at=?
		 WHERE id=? AND version=?`,
		m.Code, string(m.Status), string(content), m.CreatedBy, fmtTimePtr(m.ActivatedAt),
		fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflictf("规则编码冲突或已存在生效版本: %s", m.Code)
		}
		return err
	}
	return applyVersionUpdate(res, "判定规则版本", m.ID)
}
