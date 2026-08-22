package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
)

// taskRepo 测试任务仓储实现。
type taskRepo struct{ ex executor }

const taskColumns = `id, circuit_id, window_id, isolation_id, instrument_id, rule_version_id,
	round, parent_task_id, status, conclusion, topology_snapshot, weather_snapshot, rule_snapshot,
	started_at, finished_at, idempotency_key, version, created_at, updated_at`

func (r *taskRepo) Create(ctx context.Context, m *domain.TestTask) error {
	topo, err := marshalJSONOrNil(m.TopologySnapshot)
	if err != nil {
		return err
	}
	weather, err := marshalJSONOrNil(m.WeatherSnapshot)
	if err != nil {
		return err
	}
	rule, err := marshalJSONOrNil(m.RuleSnapshot)
	if err != nil {
		return err
	}
	_, err = r.ex.ExecContext(ctx,
		`INSERT INTO test_task (`+taskColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.CircuitID, m.WindowID, m.IsolationID, m.InstrumentID, m.RuleVersionID,
		m.Round, nullString(m.ParentTaskID), string(m.Status), string(m.Conclusion),
		topo, weather, rule, fmtTimePtr(m.StartedAt), fmtTimePtr(m.FinishedAt),
		nullString(m.IdempotencyKey), m.Version, fmtTime(m.CreatedAt), fmtTime(m.UpdatedAt))
	if isUniqueViolation(err) {
		return apperr.Conflictf("任务幂等键已被使用: %s", m.IdempotencyKey)
	}
	return err
}

// marshalJSONOrNil 快照序列化；nil 快照存 NULL。
func marshalJSONOrNil(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return string(b), nil
}

func scanTask(row interface{ Scan(...any) error }) (*domain.TestTask, error) {
	var m domain.TestTask
	var status, conclusion, createdAt, updatedAt string
	var parentID, topo, weather, rule, idemKey, startedAt, finishedAt sql.NullString
	err := row.Scan(&m.ID, &m.CircuitID, &m.WindowID, &m.IsolationID, &m.InstrumentID, &m.RuleVersionID,
		&m.Round, &parentID, &status, &conclusion, &topo, &weather, &rule,
		&startedAt, &finishedAt, &idemKey, &m.Version, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	m.Status = domain.TaskStatus(status)
	m.Conclusion = domain.Conclusion(conclusion)
	m.ParentTaskID = parentID.String
	if idemKey.Valid {
		m.IdempotencyKey = idemKey.String
	}
	if topo.Valid && topo.String != "" {
		var snap domain.TopologySnapshot
		if err := json.Unmarshal([]byte(topo.String), &snap); err != nil {
			return nil, err
		}
		m.TopologySnapshot = &snap
	}
	if weather.Valid && weather.String != "" {
		var snap domain.WeatherSnapshot
		if err := json.Unmarshal([]byte(weather.String), &snap); err != nil {
			return nil, err
		}
		m.WeatherSnapshot = &snap
	}
	if rule.Valid && rule.String != "" {
		var snap domain.RuleSnapshot
		if err := json.Unmarshal([]byte(rule.String), &snap); err != nil {
			return nil, err
		}
		m.RuleSnapshot = &snap
	}
	if m.StartedAt, err = parseTimePtr(startedAt); err != nil {
		return nil, err
	}
	if m.FinishedAt, err = parseTimePtr(finishedAt); err != nil {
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

func (r *taskRepo) Get(ctx context.Context, id string) (*domain.TestTask, error) {
	m, err := scanTask(r.ex.QueryRowContext(ctx,
		`SELECT `+taskColumns+` FROM test_task WHERE id = ?`, id))
	if err != nil {
		return nil, notFoundOrErr("测试任务", id, err)
	}
	return m, nil
}

func (r *taskRepo) List(ctx context.Context, f repository.TaskFilter) (repository.Page[domain.TestTask], error) {
	w := &whereBuilder{}
	if f.CircuitID != "" {
		w.add("circuit_id = ?", f.CircuitID)
	}
	if f.Status != "" {
		w.add("status = ?", f.Status)
	}
	if f.Conclusion != "" {
		w.add("conclusion = ?", f.Conclusion)
	}
	w.andCursor(f.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+taskColumns+` FROM test_task`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(f.Limit))...)
	if err != nil {
		return repository.Page[domain.TestTask]{}, err
	}
	defer rows.Close()
	var items []domain.TestTask
	for rows.Next() {
		m, err := scanTask(rows)
		if err != nil {
			return repository.Page[domain.TestTask]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.TestTask]{}, err
	}
	return paginate(items, normalizeLimit(f.Limit), func(m domain.TestTask) string { return m.ID }), nil
}

func (r *taskRepo) LatestByCircuit(ctx context.Context, circuitID string) (*domain.TestTask, error) {
	m, err := scanTask(r.ex.QueryRowContext(ctx,
		`SELECT `+taskColumns+` FROM test_task
		 WHERE circuit_id = ? AND status != 'cancelled'
		 ORDER BY round DESC, id DESC LIMIT 1`, circuitID))
	if err != nil {
		return nil, notFoundOrErr("测试任务", circuitID, err)
	}
	return m, nil
}

func (r *taskRepo) InProgressByCCR(ctx context.Context, ccrID, excludeCircuitID string) ([]domain.TestTask, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+prefixCols("t", taskColumns)+` FROM test_task t
		 JOIN circuit c ON c.id = t.circuit_id
		 WHERE c.ccr_id = ? AND t.circuit_id != ? AND t.status = 'in_progress'
		 ORDER BY t.id`, ccrID, excludeCircuitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []domain.TestTask{}
	for rows.Next() {
		m, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *m)
	}
	return items, rows.Err()
}

func (r *taskRepo) Update(ctx context.Context, m *domain.TestTask, expectedVersion int) error {
	topo, err := marshalJSONOrNil(m.TopologySnapshot)
	if err != nil {
		return err
	}
	weather, err := marshalJSONOrNil(m.WeatherSnapshot)
	if err != nil {
		return err
	}
	rule, err := marshalJSONOrNil(m.RuleSnapshot)
	if err != nil {
		return err
	}
	res, err := r.ex.ExecContext(ctx,
		`UPDATE test_task SET status=?, conclusion=?, rule_version_id=?,
		 topology_snapshot=?, weather_snapshot=?, rule_snapshot=?, started_at=?, finished_at=?,
		 version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(m.Status), string(m.Conclusion), m.RuleVersionID,
		topo, weather, rule, fmtTimePtr(m.StartedAt), fmtTimePtr(m.FinishedAt),
		fmtTime(m.UpdatedAt), m.ID, expectedVersion)
	if err != nil {
		return err
	}
	return applyVersionUpdate(res, "测试任务", m.ID)
}
