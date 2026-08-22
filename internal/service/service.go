// Package service 实现业务编排层：组合仓储、状态机与规则引擎，
// 所有多步写入通过 TxManager 在真实数据库事务内完成。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/clock"
	"airfield/internal/repository"
)

// Deps 服务层公共依赖。
type Deps struct {
	Tx    repository.TxManager
	Clk   clock.Clock
	Log   *slog.Logger
	Audit *audit.Recorder
}

// Services 聚合全部业务服务。
type Services struct {
	d          Deps
	Region     *RegionService
	CCR        *CCRService
	Circuit    *CircuitService
	Isolation  *IsolationService
	Weather    *WeatherService
	Rule       *RuleService
	Instrument *InstrumentService
	Window     *WindowService
	Task       *TaskService
	Reading    *ReadingService
	Anomaly    *AnomalyService
	Review     *ReviewService
	Release    *ReleaseService
	Query      *QueryService
	Job        *JobService
}

// NewServices 组装全部业务服务。
func NewServices(d Deps) *Services {
	s := &Services{
		d:          d,
		Region:     &RegionService{d: d},
		CCR:        &CCRService{d: d},
		Circuit:    &CircuitService{d: d},
		Isolation:  &IsolationService{d: d},
		Weather:    &WeatherService{d: d},
		Rule:       &RuleService{d: d},
		Instrument: &InstrumentService{d: d},
		Window:     &WindowService{d: d},
		Reading:    &ReadingService{d: d},
		Anomaly:    &AnomalyService{d: d},
		Review:     &ReviewService{d: d},
		Release:    &ReleaseService{d: d},
		Query:      &QueryService{d: d},
	}
	s.Task = &TaskService{d: d}
	s.Anomaly.task = s.Task
	s.Job = &JobService{d: d, window: s.Window, release: s.Release}
	return s
}

// Tx 返回事务管理器（供只读仓储访问与运维接口使用）。
func (s *Services) Tx() repository.TxManager { return s.d.Tx }

// Clk 返回注入时钟。
func (s *Services) Clk() clock.Clock { return s.d.Clk }

// requestHash 计算请求体的规范化哈希，用于幂等重放比对。
func requestHash(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", apperr.Internal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// idempotent 在事务内执行业务幂等控制：
//   - key 为空时直接执行 fn；
//   - key 已存在且请求体哈希一致：反序列化已存响应返回（重放，不重复执行）；
//   - key 已存在但请求体哈希不同：返回幂等冲突；
//   - 否则执行 fn，并把响应与键一并存入同一事务。
//
// scope 用于区分同一键在不同接口下的命名空间（"METHOD path"）。
func idempotent[T any](ctx context.Context, d Deps, r *repository.Repos,
	scope, key string, req any, fn func() (T, error)) (T, error) {
	var zero T
	if key == "" {
		return fn()
	}
	hash, err := requestHash(req)
	if err != nil {
		return zero, err
	}
	rec, err := r.Idem.Get(ctx, scope+":"+key)
	if err != nil {
		return zero, err
	}
	if rec != nil {
		if rec.RequestHash != hash {
			return zero, apperr.Idempotency(key)
		}
		var out T
		if err := json.Unmarshal([]byte(rec.ResponseBody), &out); err != nil {
			return zero, apperr.Internal(err)
		}
		return out, nil
	}
	out, err := fn()
	if err != nil {
		return zero, err
	}
	body, err := json.Marshal(out)
	if err != nil {
		return zero, apperr.Internal(err)
	}
	if err := r.Idem.Put(ctx, &repository.IdempotencyRecord{
		Key:            scope + ":" + key,
		Method:         scope,
		Path:           scope,
		RequestHash:    hash,
		ResponseStatus: 200,
		ResponseBody:   string(body),
		CreatedAt:      d.Clk.Now(),
	}); err != nil {
		return zero, err
	}
	return out, nil
}

// expectedVersion 校验乐观锁版本参数。
func expectedVersion(v int) error {
	if v < 1 {
		return apperr.Validation("expected_version 必须为不小于 1 的整数")
	}
	return nil
}
