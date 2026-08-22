package service

import (
	"context"

	"airfield/internal/audit"
	"airfield/internal/domain"
	"airfield/internal/ids"
	"airfield/internal/repository"
)

// WeatherService 天气等级服务。
type WeatherService struct{ d Deps }

// ReportWeatherReq 填报天气等级请求。
type ReportWeatherReq struct {
	Level       int    `json:"level"`
	EffectiveAt string `json:"effective_at"` // RFC3339，为空取当前时间
	Reporter    string `json:"reporter"`
}

// Report 填报区域天气等级。
func (s *WeatherService) Report(ctx context.Context, actor, regionID string, req ReportWeatherReq) (*domain.WeatherLevel, error) {
	if err := domain.ValidateWeatherLevel(req.Level); err != nil {
		return nil, err
	}
	if err := domain.RequireString("填报人", req.Reporter, 64); err != nil {
		return nil, err
	}
	effectiveAt := s.d.Clk.Now()
	if req.EffectiveAt != "" {
		t, err := domain.ParseTime("生效时刻", req.EffectiveAt)
		if err != nil {
			return nil, err
		}
		effectiveAt = t
	}
	now := s.d.Clk.Now()
	m := &domain.WeatherLevel{
		ID: ids.New("wth"), RegionID: regionID, Level: req.Level,
		EffectiveAt: effectiveAt, Reporter: req.Reporter, CreatedAt: now,
	}
	err := s.d.Tx.WithinTx(ctx, func(r *repository.Repos) error {
		if _, err := r.Regions.Get(ctx, regionID); err != nil {
			return err
		}
		if err := r.Weather.Create(ctx, m); err != nil {
			return err
		}
		return s.d.Audit.Record(ctx, r.Audits, audit.Entry{
			EntityType: audit.EntityWeather, EntityID: m.ID, Action: audit.ActionCreate,
			Actor: actor, Detail: map[string]any{"region_id": regionID, "level": req.Level},
		})
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Current 查询区域当前天气等级。
func (s *WeatherService) Current(ctx context.Context, regionID string) (*domain.WeatherLevel, error) {
	return s.d.Tx.Read().Weather.Current(ctx, regionID)
}

// List 分页查询区域天气记录。
func (s *WeatherService) List(ctx context.Context, regionID string, p repository.ListParams) (repository.Page[domain.WeatherLevel], error) {
	return s.d.Tx.Read().Weather.List(ctx, regionID, p)
}
