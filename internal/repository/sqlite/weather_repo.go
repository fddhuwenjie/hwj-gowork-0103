package sqlite

import (
	"context"

	"airfield/internal/domain"
	"airfield/internal/repository"
)

// weatherRepo 天气等级仓储实现。
type weatherRepo struct{ ex executor }

const weatherColumns = "id, region_id, level, effective_at, reporter, created_at"

func (r *weatherRepo) Create(ctx context.Context, m *domain.WeatherLevel) error {
	_, err := r.ex.ExecContext(ctx,
		`INSERT INTO weather_level (`+weatherColumns+`) VALUES (?,?,?,?,?,?)`,
		m.ID, m.RegionID, m.Level, fmtTime(m.EffectiveAt), m.Reporter, fmtTime(m.CreatedAt))
	return err
}

func scanWeather(row interface{ Scan(...any) error }) (*domain.WeatherLevel, error) {
	var m domain.WeatherLevel
	var effectiveAt, createdAt string
	err := row.Scan(&m.ID, &m.RegionID, &m.Level, &effectiveAt, &m.Reporter, &createdAt)
	if err != nil {
		return nil, err
	}
	if m.EffectiveAt, err = parseTime(effectiveAt); err != nil {
		return nil, err
	}
	if m.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *weatherRepo) Current(ctx context.Context, regionID string) (*domain.WeatherLevel, error) {
	m, err := scanWeather(r.ex.QueryRowContext(ctx,
		`SELECT `+weatherColumns+` FROM weather_level
		 WHERE region_id = ? ORDER BY effective_at DESC, id DESC LIMIT 1`, regionID))
	if err != nil {
		return nil, notFoundOrErr("天气等级", regionID, err)
	}
	return m, nil
}

func (r *weatherRepo) List(ctx context.Context, regionID string, p repository.ListParams) (repository.Page[domain.WeatherLevel], error) {
	w := &whereBuilder{}
	w.add("region_id = ?", regionID)
	w.andCursor(p.Cursor)
	rows, err := r.ex.QueryContext(ctx,
		`SELECT `+weatherColumns+` FROM weather_level`+w.sql()+` ORDER BY id LIMIT ?`,
		append(w.params(), pageWindow(p.Limit))...)
	if err != nil {
		return repository.Page[domain.WeatherLevel]{}, err
	}
	defer rows.Close()
	var items []domain.WeatherLevel
	for rows.Next() {
		m, err := scanWeather(rows)
		if err != nil {
			return repository.Page[domain.WeatherLevel]{}, err
		}
		items = append(items, *m)
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.WeatherLevel]{}, err
	}
	return paginate(items, normalizeLimit(p.Limit), func(m domain.WeatherLevel) string { return m.ID }), nil
}
