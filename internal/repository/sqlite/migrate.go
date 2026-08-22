package sqlite

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations 为按顺序执行的建表/建索引语句，全部幂等（IF NOT EXISTS）。
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS airport_region (
		id TEXT PRIMARY KEY,
		code TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS ccr (
		id TEXT PRIMARY KEY,
		region_id TEXT NOT NULL REFERENCES airport_region(id),
		code TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		model TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS circuit (
		id TEXT PRIMARY KEY,
		region_id TEXT NOT NULL REFERENCES airport_region(id),
		ccr_id TEXT NOT NULL REFERENCES ccr(id),
		code TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		risk_level TEXT NOT NULL,
		status TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_circuit_ccr ON circuit(ccr_id)`,
	`CREATE TABLE IF NOT EXISTS circuit_segment (
		id TEXT PRIMARY KEY,
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		seq INTEGER NOT NULL,
		name TEXT NOT NULL,
		length_m INTEGER NOT NULL DEFAULT 0,
		required INTEGER NOT NULL DEFAULT 1,
		status TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE(circuit_id, seq)
	)`,
	`CREATE TABLE IF NOT EXISTS isolation_permit (
		id TEXT PRIMARY KEY,
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		status TEXT NOT NULL,
		operator_id TEXT NOT NULL,
		confirmer_id TEXT,
		isolated_at TEXT,
		restored_at TEXT,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	// 同一回路同时仅允许一张 applied/isolated 许可
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_isolation_active ON isolation_permit(circuit_id)
		WHERE status IN ('applied','isolated')`,
	`CREATE TABLE IF NOT EXISTS weather_level (
		id TEXT PRIMARY KEY,
		region_id TEXT NOT NULL REFERENCES airport_region(id),
		level INTEGER NOT NULL,
		effective_at TEXT NOT NULL,
		reporter TEXT NOT NULL,
		created_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_weather_region ON weather_level(region_id, effective_at)`,
	`CREATE TABLE IF NOT EXISTS rule_version (
		id TEXT PRIMARY KEY,
		code TEXT NOT NULL UNIQUE,
		status TEXT NOT NULL,
		content TEXT NOT NULL,
		created_by TEXT NOT NULL,
		activated_at TEXT,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	// active 规则全局唯一
	`CREATE UNIQUE INDEX IF NOT EXISTS ux_rule_active ON rule_version(status) WHERE status = 'active'`,
	`CREATE TABLE IF NOT EXISTS instrument (
		id TEXT PRIMARY KEY,
		code TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		model TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS calibration_cert (
		id TEXT PRIMARY KEY,
		instrument_id TEXT NOT NULL REFERENCES instrument(id),
		cert_no TEXT NOT NULL UNIQUE,
		issued_at TEXT NOT NULL,
		expires_at TEXT NOT NULL,
		status TEXT NOT NULL,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_cert_instrument ON calibration_cert(instrument_id)`,
	`CREATE TABLE IF NOT EXISTS test_window (
		id TEXT PRIMARY KEY,
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		planned_start TEXT NOT NULL,
		planned_end TEXT NOT NULL,
		status TEXT NOT NULL,
		applicant TEXT NOT NULL,
		approver TEXT NOT NULL DEFAULT '',
		idempotency_key TEXT UNIQUE,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_window_circuit ON test_window(circuit_id, status)`,
	`CREATE TABLE IF NOT EXISTS test_task (
		id TEXT PRIMARY KEY,
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		window_id TEXT NOT NULL REFERENCES test_window(id),
		isolation_id TEXT NOT NULL REFERENCES isolation_permit(id),
		instrument_id TEXT NOT NULL REFERENCES instrument(id),
		rule_version_id TEXT NOT NULL DEFAULT '',
		round INTEGER NOT NULL DEFAULT 1,
		parent_task_id TEXT,
		status TEXT NOT NULL,
		conclusion TEXT NOT NULL DEFAULT 'pending',
		topology_snapshot TEXT,
		weather_snapshot TEXT,
		rule_snapshot TEXT,
		started_at TEXT,
		finished_at TEXT,
		idempotency_key TEXT UNIQUE,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_task_circuit ON test_task(circuit_id, status)`,
	`CREATE TABLE IF NOT EXISTS reading (
		id TEXT PRIMARY KEY,
		task_id TEXT NOT NULL REFERENCES test_task(id),
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		segment_id TEXT NOT NULL,
		round INTEGER NOT NULL,
		voltage_level INTEGER NOT NULL,
		resistance_mohm REAL NOT NULL,
		judged TEXT NOT NULL DEFAULT 'none',
		threshold_mohm REAL NOT NULL DEFAULT 0,
		status TEXT NOT NULL,
		recorded_by TEXT NOT NULL,
		recorded_at TEXT NOT NULL,
		sealed_at TEXT,
		idempotency_key TEXT UNIQUE,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_reading_task ON reading(task_id, segment_id)`,
	`CREATE TABLE IF NOT EXISTS anomaly_order (
		id TEXT PRIMARY KEY,
		task_id TEXT NOT NULL REFERENCES test_task(id),
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		segment_id TEXT NOT NULL,
		reading_id TEXT,
		title TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		risk_level TEXT NOT NULL,
		status TEXT NOT NULL,
		maintenance_note TEXT,
		closed_by TEXT,
		closed_at TEXT,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_anomaly_circuit ON anomaly_order(circuit_id, status)`,
	`CREATE TABLE IF NOT EXISTS power_review (
		id TEXT PRIMARY KEY,
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		task_id TEXT NOT NULL REFERENCES test_task(id),
		isolation_id TEXT NOT NULL REFERENCES isolation_permit(id),
		submitter TEXT NOT NULL,
		reviewer TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		check_items TEXT NOT NULL DEFAULT '[]',
		reject_reason TEXT,
		reviewed_at TEXT,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS night_release (
		id TEXT PRIMARY KEY,
		circuit_id TEXT NOT NULL REFERENCES circuit(id),
		task_id TEXT NOT NULL REFERENCES test_task(id),
		power_review_id TEXT NOT NULL REFERENCES power_review(id),
		status TEXT NOT NULL,
		issued_by TEXT NOT NULL,
		issued_at TEXT NOT NULL,
		expires_at TEXT NOT NULL,
		revoke_reason TEXT,
		idempotency_key TEXT UNIQUE,
		version INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_release_circuit ON night_release(circuit_id, status)`,
	`CREATE TABLE IF NOT EXISTS audit_log (
		id TEXT PRIMARY KEY,
		entity_type TEXT NOT NULL,
		entity_id TEXT NOT NULL,
		action TEXT NOT NULL,
		actor TEXT NOT NULL,
		from_status TEXT NOT NULL DEFAULT '',
		to_status TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '{}',
		created_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_audit_entity ON audit_log(entity_type, entity_id)`,
	`CREATE TABLE IF NOT EXISTS idempotency_record (
		key TEXT PRIMARY KEY,
		method TEXT NOT NULL,
		path TEXT NOT NULL,
		request_hash TEXT NOT NULL,
		response_status INTEGER NOT NULL,
		response_body TEXT NOT NULL,
		created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS job (
		id TEXT PRIMARY KEY,
		type TEXT NOT NULL,
		payload TEXT NOT NULL DEFAULT '{}',
		status TEXT NOT NULL,
		attempts INTEGER NOT NULL DEFAULT 0,
		max_attempts INTEGER NOT NULL DEFAULT 3,
		next_run_at TEXT NOT NULL,
		last_error TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_job_due ON job(status, next_run_at)`,
}

// Migrate 顺序执行全部迁移语句。
func Migrate(ctx context.Context, db *sql.DB) error {
	for i, stmt := range migrations {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("执行第 %d 条迁移失败: %w", i+1, err)
		}
	}
	return nil
}
