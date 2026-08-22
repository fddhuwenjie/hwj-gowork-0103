package domain

import "time"

// 本文件定义业务查询的结果结构。

// AtRiskCircuit 临近夜航窗口仍未完成复测的回路。
type AtRiskCircuit struct {
	CircuitID        string     `json:"circuit_id"`
	CircuitCode      string     `json:"circuit_code"`
	RiskLevel        RiskLevel  `json:"risk_level"`
	RegionID         string     `json:"region_id"`
	WindowID         string     `json:"window_id"`
	WindowStart      time.Time  `json:"window_start"`
	WindowEnd        time.Time  `json:"window_end"`
	LatestTaskID     string     `json:"latest_task_id,omitempty"`
	LatestRound      int        `json:"latest_round"`
	LatestConclusion Conclusion `json:"latest_conclusion"`
	Reason           string     `json:"reason"`
}

// UnreleasedTask 未放行任务条目。
type UnreleasedTask struct {
	TaskID      string     `json:"task_id"`
	CircuitID   string     `json:"circuit_id"`
	CircuitCode string     `json:"circuit_code"`
	RegionID    string     `json:"region_id"`
	RiskLevel   RiskLevel  `json:"risk_level"`
	Round       int        `json:"round"`
	Conclusion  Conclusion `json:"conclusion"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// ExpiringInstrument 校准即将到期且被未来任务占用的仪器。
type ExpiringInstrument struct {
	InstrumentID   string    `json:"instrument_id"`
	InstrumentCode string    `json:"instrument_code"`
	InstrumentName string    `json:"instrument_name"`
	CertNo         string    `json:"cert_no"`
	CertExpiresAt  time.Time `json:"cert_expires_at"`
	FutureTaskIDs  []string  `json:"future_task_ids"`
}

// TrendPoint 单轮测试的绝缘趋势点。
type TrendPoint struct {
	TaskID     string     `json:"task_id"`
	Round      int        `json:"round"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// MinMohm 为本轮全部封存读数中的最小绝缘电阻（最薄弱点）。
	MinMohm float64 `json:"min_mohm"`
	// DeltaFromPrev 相对上一轮的衰减量（负值表示下降）。
	DeltaFromPrev *float64 `json:"delta_from_prev,omitempty"`
}

// CCRTrend 同一调光器下各回路的绝缘衰减趋势。
type CCRTrend struct {
	CCRID    string               `json:"ccr_id"`
	Circuits []CircuitTrendSeries `json:"circuits"`
}

// CircuitTrendSeries 单回路的趋势序列。
type CircuitTrendSeries struct {
	CircuitID   string       `json:"circuit_id"`
	CircuitCode string       `json:"circuit_code"`
	RiskLevel   RiskLevel    `json:"risk_level"`
	Points      []TrendPoint `json:"points"`
	Declining   bool         `json:"declining"` // 连续两轮下降判定为衰减
}
