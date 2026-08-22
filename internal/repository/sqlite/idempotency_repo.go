package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"airfield/internal/repository"
)

// idempotencyRepo 幂等记录仓储实现。
type idempotencyRepo struct{ ex executor }

func (r *idempotencyRepo) Get(ctx context.Context, key string) (*repository.IdempotencyRecord, error) {
	var rec repository.IdempotencyRecord
	var createdAt string
	err := r.ex.QueryRowContext(ctx,
		`SELECT key, method, path, request_hash, response_status, response_body, created_at
		 FROM idempotency_record WHERE key = ?`, key).
		Scan(&rec.Key, &rec.Method, &rec.Path, &rec.RequestHash, &rec.ResponseStatus, &rec.ResponseBody, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if rec.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *idempotencyRepo) Put(ctx context.Context, rec *repository.IdempotencyRecord) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO idempotency_record (key, method, path, request_hash, response_status, response_body, created_at)
		 VALUES (?,?,?,?,?,?,?)`,
		rec.Key, rec.Method, rec.Path, rec.RequestHash, rec.ResponseStatus, rec.ResponseBody, fmtTime(rec.CreatedAt))
	return err
}
