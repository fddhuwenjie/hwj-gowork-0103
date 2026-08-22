package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"airfield/internal/repository"
)

// Store 是 SQLite 仓储与事务管理器的实现。
type Store struct {
	db *sql.DB
}

// NewStore 基于已打开的数据库连接创建 Store。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// buildRepos 基于执行器（DB 或 Tx）组装聚合仓储。
func buildRepos(ex executor) *repository.Repos {
	return &repository.Repos{
		Regions:     &regionRepo{ex: ex},
		CCRs:        &ccrRepo{ex: ex},
		Circuits:    &circuitRepo{ex: ex},
		Segments:    &segmentRepo{ex: ex},
		Isolations:  &isolationRepo{ex: ex},
		Weather:     &weatherRepo{ex: ex},
		Rules:       &ruleRepo{ex: ex},
		Instruments: &instrumentRepo{ex: ex},
		Certs:       &certRepo{ex: ex},
		Windows:     &windowRepo{ex: ex},
		Tasks:       &taskRepo{ex: ex},
		Readings:    &readingRepo{ex: ex},
		Anomalies:   &anomalyRepo{ex: ex},
		Reviews:     &reviewRepo{ex: ex},
		Releases:    &releaseRepo{ex: ex},
		Audits:      &auditRepo{ex: ex},
		Idem:        &idempotencyRepo{ex: ex},
		Jobs:        &jobRepo{ex: ex},
		Queries:     &queryRepo{ex: ex},
	}
}

// Read 返回绑定普通连接的只读仓储集合。
func (s *Store) Read() *repository.Repos { return buildRepos(s.db) }

// WithinTx 开启真实数据库事务执行 fn：fn 返回错误则回滚，panic 同样回滚并重新抛出。
func (s *Store) WithinTx(ctx context.Context, fn func(r *repository.Repos) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(buildRepos(tx)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("提交事务失败: %w", err)
	}
	return nil
}
