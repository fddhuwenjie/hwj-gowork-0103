package service

import (
	"context"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/domain"
	"airfield/internal/repository"
	"airfield/internal/rules"
)

// QueryService 业务查询服务。
type QueryService struct{ d Deps }

// AtRiskCircuits 临近夜航窗口仍未完成复测的回路。
func (s *QueryService) AtRiskCircuits(ctx context.Context, withinHours int) ([]domain.AtRiskCircuit, error) {
	if withinHours <= 0 || withinHours > 24*30 {
		withinHours = 12
	}
	now := s.d.Clk.Now()
	return s.d.Tx.Read().Queries.AtRiskCircuits(ctx, now, now.Add(time.Duration(withinHours)*time.Hour))
}

// UnreleasedTasks 按区域与风险等级稳定分页的未放行任务。
func (s *QueryService) UnreleasedTasks(ctx context.Context, regionID, riskLevel, cursor string, limit int) (repository.Page[domain.UnreleasedTask], error) {
	if riskLevel != "" {
		if _, err := domain.ParseRiskLevel(riskLevel); err != nil {
			return repository.Page[domain.UnreleasedTask]{}, err
		}
	}
	return s.d.Tx.Read().Queries.UnreleasedTasks(ctx, regionID, riskLevel, cursor, limit)
}

// ExpiringInstruments 校准即将到期且已被未来任务占用的仪器。
func (s *QueryService) ExpiringInstruments(ctx context.Context, days int) ([]domain.ExpiringInstrument, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	now := s.d.Clk.Now()
	return s.d.Tx.Read().Queries.ExpiringInstruments(ctx, now, now.AddDate(0, 0, days))
}

// CCRTrend 同一调光器关联回路的连续绝缘衰减趋势。
//
// 派生规则：趋势点必须按完成时间正序（由旧到新）排列，逐轮计算相对上一轮的
// 衰减量 DeltaFromPrev；仅当出现连续两轮下降（DeltaFromPrev<0 连续两次）时
// 才将回路标记为 Declining。先降后升、单轮波动等均不告警。
func (s *QueryService) CCRTrend(ctx context.Context, ccrID string) (*domain.CCRTrend, error) {
	if _, err := s.d.Tx.Read().CCRs.Get(ctx, ccrID); err != nil {
		return nil, err
	}
	rows, err := s.d.Tx.Read().Queries.CCRTrendRaw(ctx, ccrID)
	if err != nil {
		return nil, err
	}
	trend := &domain.CCRTrend{CCRID: ccrID, Circuits: []domain.CircuitTrendSeries{}}
	byCircuit := map[string]*domain.CircuitTrendSeries{}
	declStreak := map[string]int{} // 连续下降轮数，逐轮重置；累计达到 2 即连续两轮下降
	var order []string
	for _, row := range rows {
		series, ok := byCircuit[row.CircuitID]
		if !ok {
			series = &domain.CircuitTrendSeries{
				CircuitID: row.CircuitID, CircuitCode: row.CircuitCode,
				RiskLevel: domain.RiskLevel(row.RiskLevel), Points: []domain.TrendPoint{},
			}
			byCircuit[row.CircuitID] = series
			order = append(order, row.CircuitID)
		}
		pt := domain.TrendPoint{TaskID: row.TaskID, Round: row.Round, FinishedAt: row.FinishedAt, MinMohm: row.MinMohm}
		if n := len(series.Points); n > 0 {
			// 相邻两轮按时间正序比较：本轮减上一轮。
			delta := pt.MinMohm - series.Points[n-1].MinMohm
			pt.DeltaFromPrev = &delta
			// 连续下降计数：下降累加，非下降（≥0）清零。
			if delta < 0 {
				declStreak[row.CircuitID]++
				if declStreak[row.CircuitID] >= 2 {
					series.Declining = true
				}
			} else {
				declStreak[row.CircuitID] = 0
			}
		}
		series.Points = append(series.Points, pt)
	}
	for _, id := range order {
		trend.Circuits = append(trend.Circuits, *byCircuit[id])
	}
	return trend, nil
}

// RuleDiff 规则版本生效前后判定差异：
// 取回路最新一轮已完成任务的封存读数，分别用两个规则版本重新判定。
func (s *QueryService) RuleDiff(ctx context.Context, circuitID, fromCode, toCode string) (*rules.DiffResult, error) {
	if circuitID == "" || fromCode == "" || toCode == "" {
		return nil, apperr.Validation("circuit_id、from_rule、to_rule 均为必填参数")
	}
	r := s.d.Tx.Read()
	fromRule, err := r.Rules.GetByCode(ctx, fromCode)
	if err != nil {
		return nil, err
	}
	toRule, err := r.Rules.GetByCode(ctx, toCode)
	if err != nil {
		return nil, err
	}
	task, err := r.Tasks.LatestByCircuit(ctx, circuitID)
	if err != nil {
		return nil, err
	}
	if task.Status != domain.TaskCompleted {
		return nil, apperr.State("回路最新任务尚未完成，无法计算判定差异")
	}
	readings, err := r.Readings.ListByTask(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	sealed := make([]domain.Reading, 0, len(readings))
	for _, rd := range readings {
		if rd.Status == domain.ReadingSealed {
			sealed = append(sealed, rd)
		}
	}
	weatherLevel := 1
	if task.WeatherSnapshot != nil {
		weatherLevel = task.WeatherSnapshot.Level
	}
	res := rules.Diff(fromRule.Code, toRule.Code, fromRule.Content, toRule.Content, weatherLevel, sealed)
	return &res, nil
}
