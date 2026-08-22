package sqlite

import (
	"context"
	"encoding/json"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// auditRepo 审计日志仓储实现（仅追加，永不更新或删除）。
type auditRepo struct{ ex executor }

const auditColumns = "id, entity_type, entity_id, action, actor, from_status, to_status, detail, created_at"

func (r *auditRepo) Append(ctx context.Context, m *domain.AuditLog) error {
	detail := "{}"
	if m.Detail != nil {
		b, err := json.Marshal(m.Detail)
		if err != nil {
			return apperr.Internal(err)
		}
		detail = string(b)
	}
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO audit_log (`+auditColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		m.ID, m.EntityType, m.EntityID, m.Action, m.Actor, m.FromStatus, m.ToStatus, detail, fmtTime(m.CreatedAt))
	return err
}

func (r *auditRepo) List(ctx context.Context, f repository.AuditFilter) (repository.Page[domain.AuditLog], error) {
	w := &whereBuilder{}
	if f.EntityType != "" {
		w.add("entity_type = ?", f.EntityType)
	}
	if f.EntityID != "" {
		w.add("entity_id = ?", f.EntityID)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+auditColumns+` FROM audit_log`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.AuditLog]{}, err
	}
	defer rows.Close()
	var items []domain.AuditLog
	for rows.Next() {
		var m domain.AuditLog
		var detail, createdAt string
		if err := rows.Scan(&m.ID, &m.EntityType, &m.EntityID, &m.Action, &m.Actor,
			&m.FromStatus, &m.ToStatus, &detail, &createdAt); err != nil {
			return repository.Page[domain.AuditLog]{}, err
		}
		if detail != "" && detail != "{}" {
			m.Detail = map[string]any{}
			if err := json.Unmarshal([]byte(detail), &m.Detail); err != nil {
				return repository.Page[domain.AuditLog]{}, err
			}
		}
		if m.CreatedAt, err = parseTime(createdAt); err != nil {
			return repository.Page[domain.AuditLog]{}, err
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.AuditLog]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.AuditLog) string { return m.ID }), nil
}
