package sqlite

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"airfield/internal/domain"
	"airfield/internal/repository"
)

// queryRepo 跨实体业务查询实现。
type queryRepo struct{ ex executor }

// AtRiskCircuits 临近夜航窗口仍未完成复测的回路：
// 已批准窗口将在 [now, until] 内开始，且回路最新一轮任务不存在或结论非 pass。
func (r *queryRepo) AtRiskCircuits(ctx context.Context, now, until time.Time) ([]domain.AtRiskCircuit, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT w.id, w.planned_start, w.planned_end,
		        c.id, c.code, c.risk_level, c.region_id,
		        t.id, t.round, t.conclusion
		 FROM test_window w
		 JOIN circuit c ON c.id = w.circuit_id
		 LEFT JOIN test_task t ON t.id = (
		     SELECT t2.id FROM test_task t2
		     WHERE t2.circuit_id = c.id AND t2.status != 'cancelled'
		     ORDER BY t2.round DESC, t2.id DESC LIMIT 1)
		 WHERE w.status = 'approved' AND w.planned_start >= ? AND w.planned_start <= ?
		 ORDER BY c.risk_level, c.id`,
		fmtTime(now), fmtTime(until))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.AtRiskCircuit{}
	for rows.Next() {
		var item domain.AtRiskCircuit
		var start, end string
		var taskID, conclusion *string
		var round *int
		if err := rows.Scan(&item.WindowID, &start, &end,
			&item.CircuitID, &item.CircuitCode, &item.RiskLevel, &item.RegionID,
			&taskID, &round, &conclusion); err != nil {
			return nil, err
		}
		if item.WindowStart, err = parseTime(start); err != nil {
			return nil, err
		}
		if item.WindowEnd, err = parseTime(end); err != nil {
			return nil, err
		}
		switch {
		case taskID == nil:
			item.Reason = "尚无测试任务"
		case *conclusion != string(domain.ConclusionPass):
			item.LatestTaskID = *taskID
			if round != nil {
				item.LatestRound = *round
			}
			item.LatestConclusion = domain.Conclusion(*conclusion)
			item.Reason = "最新轮次未完成合格复测"
		default:
			continue // 已合格，不属于风险清单
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UnreleasedTasks 未放行任务：任务已完成、无 issued 放行单引用，
// 按（风险等级, 任务 id）键集分页，游标格式 "<rank>|<task_id>"。
func (r *queryRepo) UnreleasedTasks(ctx context.Context, regionID, riskLevel, cursor string, limit int) (repository.Page[domain.UnreleasedTask], error) {
	const rankExpr = `CASE c.risk_level WHEN 'high' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END`
	w := &whereBuilder{}
	w.add("t.status = 'completed'")
	w.add(`NOT EXISTS (SELECT 1 FROM night_release nr WHERE nr.task_id = t.id AND nr.status = 'issued')`)
	if regionID != "" {
		w.add("c.region_id = ?", regionID)
	}
	if riskLevel != "" {
		w.add("c.risk_level = ?", riskLevel)
	}
	if cursor != "" {
		rank, id, err := parseRankCursor(cursor)
		if err != nil {
			return repository.Page[domain.UnreleasedTask]{}, err
		}
		w.add(`(`+rankExpr+` > ? OR (`+rankExpr+` = ? AND t.id > ?))`, rank, rank, id)
	}
	rows, err := r.ex.QueryContext(ctx,
		`SELECT t.id, t.circuit_id, c.code, c.region_id, c.risk_level, t.round, t.conclusion, t.finished_at, `+rankExpr+`
		 FROM test_task t JOIN circuit c ON c.id = t.circuit_id`+w.sql()+
			` ORDER BY `+rankExpr+`, t.id LIMIT ?`,
		append(w.params(), pageWindow(limit))...)
	if err != nil {
		return repository.Page[domain.UnreleasedTask]{}, err
	}
	defer rows.Close()
	type rankedItem struct {
		item domain.UnreleasedTask
		rank int
	}
	var raw []rankedItem
	for rows.Next() {
		var it domain.UnreleasedTask
		var finishedAt *string
		var rank int
		if err := rows.Scan(&it.TaskID, &it.CircuitID, &it.CircuitCode, &it.RegionID,
			&it.RiskLevel, &it.Round, &it.Conclusion, &finishedAt, &rank); err != nil {
			return repository.Page[domain.UnreleasedTask]{}, err
		}
		if finishedAt != nil {
			t, err := parseTime(*finishedAt)
			if err != nil {
				return repository.Page[domain.UnreleasedTask]{}, err
			}
			it.FinishedAt = &t
		}
		raw = append(raw, rankedItem{item: it, rank: rank})
	}
	if err := rows.Err(); err != nil {
		return repository.Page[domain.UnreleasedTask]{}, err
	}
	n := normalizeLimit(limit)
	page := repository.Page[domain.UnreleasedTask]{Items: []domain.UnreleasedTask{}}
	if len(raw) > n {
		last := raw[n-1]
		page.NextCursor = fmt.Sprintf("%d|%s", last.rank, last.item.TaskID)
		raw = raw[:n]
	}
	for _, r := range raw {
		page.Items = append(page.Items, r.item)
	}
	return page, nil
}

// parseRankCursor 解析 "<rank>|<id>" 游标。
func parseRankCursor(cursor string) (int, string, error) {
	idx := strings.Index(cursor, "|")
	if idx <= 0 || idx == len(cursor)-1 {
		return 0, "", fmt.Errorf("无效分页游标: %q", cursor)
	}
	rank, err := strconv.Atoi(cursor[:idx])
	if err != nil {
		return 0, "", fmt.Errorf("无效分页游标: %q", cursor)
	}
	return rank, cursor[idx+1:], nil
}

// ExpiringInstruments 校准即将到期（now 至 until）且被未来任务占用的仪器。
// “未来任务”= 草稿状态且窗口计划开始晚于当前时刻的任务。
func (r *queryRepo) ExpiringInstruments(ctx context.Context, now, until time.Time) ([]domain.ExpiringInstrument, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT i.id, i.code, i.name, cc.cert_no, cc.expires_at,
		        (SELECT GROUP_CONCAT(t.id) FROM test_task t
		          JOIN test_window w ON w.id = t.window_id
		          WHERE t.instrument_id = i.id AND t.status = 'draft' AND w.planned_start > ?) AS future_tasks
		 FROM instrument i
		 JOIN calibration_cert cc ON cc.instrument_id = i.id AND cc.status = 'valid'
		 WHERE i.status = 'active' AND cc.expires_at > ? AND cc.expires_at <= ?
		   AND EXISTS (SELECT 1 FROM test_task t2 JOIN test_window w2 ON w2.id = t2.window_id
		               WHERE t2.instrument_id = i.id AND t2.status = 'draft' AND w2.planned_start > ?)
		 ORDER BY cc.expires_at, i.id`,
		fmtTime(now), fmtTime(now), fmtTime(until), fmtTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ExpiringInstrument{}
	for rows.Next() {
		var item domain.ExpiringInstrument
		var expiresAt string
		var futureTasks *string
		if err := rows.Scan(&item.InstrumentID, &item.InstrumentCode, &item.InstrumentName,
			&item.CertNo, &expiresAt, &futureTasks); err != nil {
			return nil, err
		}
		if item.CertExpiresAt, err = parseTime(expiresAt); err != nil {
			return nil, err
		}
		if futureTasks != nil && *futureTasks != "" {
			item.FutureTaskIDs = strings.Split(*futureTasks, ",")
		} else {
			item.FutureTaskIDs = []string{}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// CCRTrendRaw 同一调光器下各回路已完成任务的最小封存读数，按回路分组、
// 完成时间正序（由旧到新）返回：趋势派生必须以时间正序比较相邻两轮，
// 故 SQL 返回顺序即趋势点顺序。finished_at 为完成时刻定宽字符串，字符串
// 升序即时间升序；同值时以任务 id 升序作为稳定决胜。
func (r *queryRepo) CCRTrendRaw(ctx context.Context, ccrID string) ([]repository.CCRTrendRow, error) {
	rows, err := r.ex.QueryContext(ctx,
		`SELECT c.id, c.code, c.risk_level, t.id, t.round, t.finished_at,
		        (SELECT MIN(rd.resistance_mohm) FROM reading rd
		          WHERE rd.task_id = t.id AND rd.status = 'sealed') AS min_mohm
		 FROM test_task t
		 JOIN circuit c ON c.id = t.circuit_id
		 WHERE c.ccr_id = ? AND t.status = 'completed'
		 ORDER BY c.id, t.finished_at ASC, t.id ASC`, ccrID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []repository.CCRTrendRow{}
	for rows.Next() {
		var row repository.CCRTrendRow
		var finishedAt *string
		var minMohm *float64
		if err := rows.Scan(&row.CircuitID, &row.CircuitCode, &row.RiskLevel,
			&row.TaskID, &row.Round, &finishedAt, &minMohm); err != nil {
			return nil, err
		}
		if finishedAt != nil {
			t, err := parseTime(*finishedAt)
			if err != nil {
				return nil, err
			}
			row.FinishedAt = &t
		}
		if minMohm != nil {
			row.MinMohm = *minMohm
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
