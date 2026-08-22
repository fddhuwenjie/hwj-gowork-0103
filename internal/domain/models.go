package domain

import "time"

// Region 机场区域。
type Region struct {
	ID          string       `json:"id"`
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Status      ActiveStatus `json:"status"`
	Version     int          `json:"version"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// CCR 恒流调光器。
type CCR struct {
	ID        string    `json:"id"`
	RegionID  string    `json:"region_id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Model     string    `json:"model"`
	Status    CCRStatus `json:"status"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Circuit 灯光回路。
type Circuit struct {
	ID        string       `json:"id"`
	RegionID  string       `json:"region_id"`
	CCRID     string       `json:"ccr_id"`
	Code      string       `json:"code"`
	Name      string       `json:"name"`
	RiskLevel RiskLevel    `json:"risk_level"`
	Status    ActiveStatus `json:"status"`
	Version   int          `json:"version"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// Segment 回路区段。
type Segment struct {
	ID        string       `json:"id"`
	CircuitID string       `json:"circuit_id"`
	Seq       int          `json:"seq"`
	Name      string       `json:"name"`
	LengthM   int          `json:"length_m"`
	Required  bool         `json:"required"`
	Status    ActiveStatus `json:"status"`
	Version   int          `json:"version"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// IsolationPermit 隔离许可。
type IsolationPermit struct {
	ID          string          `json:"id"`
	CircuitID   string          `json:"circuit_id"`
	Status      IsolationStatus `json:"status"`
	OperatorID  string          `json:"operator_id"`
	ConfirmerID string          `json:"confirmer_id,omitempty"`
	IsolatedAt  *time.Time      `json:"isolated_at,omitempty"`
	RestoredAt  *time.Time      `json:"restored_at,omitempty"`
	Version     int             `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// WeatherLevel 天气等级记录。
type WeatherLevel struct {
	ID          string    `json:"id"`
	RegionID    string    `json:"region_id"`
	Level       int       `json:"level"` // 1~5，5 最恶劣
	EffectiveAt time.Time `json:"effective_at"`
	Reporter    string    `json:"reporter"`
	CreatedAt   time.Time `json:"created_at"`
}

// RuleLevel 单个电压级次的判定阈值。
type RuleLevel struct {
	Voltage int     `json:"voltage"`  // 施压电压（V）
	MinMohm float64 `json:"min_mohm"` // 最小绝缘电阻（MΩ）
}

// RuleContent 判定规则内容。
type RuleContent struct {
	Levels            []RuleLevel        `json:"levels"`             // 电压级次，升序
	WeatherMultiplier map[string]float64 `json:"weather_multiplier"` // 天气等级(1~5)->修正系数
}

// RuleVersion 判定规则版本。
type RuleVersion struct {
	ID          string      `json:"id"`
	Code        string      `json:"code"`
	Status      RuleStatus  `json:"status"`
	Content     RuleContent `json:"content"`
	CreatedBy   string      `json:"created_by"`
	ActivatedAt *time.Time  `json:"activated_at,omitempty"`
	Version     int         `json:"version"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// Instrument 测试仪器。
type Instrument struct {
	ID        string       `json:"id"`
	Code      string       `json:"code"`
	Name      string       `json:"name"`
	Model     string       `json:"model"`
	Status    ActiveStatus `json:"status"`
	Version   int          `json:"version"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// CalibrationCert 校准证书。
type CalibrationCert struct {
	ID           string     `json:"id"`
	InstrumentID string     `json:"instrument_id"`
	CertNo       string     `json:"cert_no"`
	IssuedAt     time.Time  `json:"issued_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	Status       CertStatus `json:"status"`
	Version      int        `json:"version"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// TestWindow 测试窗口。
type TestWindow struct {
	ID             string       `json:"id"`
	CircuitID      string       `json:"circuit_id"`
	PlannedStart   time.Time    `json:"planned_start"`
	PlannedEnd     time.Time    `json:"planned_end"`
	Status         WindowStatus `json:"status"`
	Applicant      string       `json:"applicant"`
	Approver       string       `json:"approver,omitempty"`
	IdempotencyKey string       `json:"idempotency_key,omitempty"`
	Version        int          `json:"version"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// TestTask 测试任务。
type TestTask struct {
	ID               string            `json:"id"`
	CircuitID        string            `json:"circuit_id"`
	WindowID         string            `json:"window_id"`
	IsolationID      string            `json:"isolation_id"`
	InstrumentID     string            `json:"instrument_id"`
	RuleVersionID    string            `json:"rule_version_id"`
	Round            int               `json:"round"`
	ParentTaskID     string            `json:"parent_task_id,omitempty"`
	Status           TaskStatus        `json:"status"`
	Conclusion       Conclusion        `json:"conclusion"`
	TopologySnapshot *TopologySnapshot `json:"topology_snapshot,omitempty"`
	WeatherSnapshot  *WeatherSnapshot  `json:"weather_snapshot,omitempty"`
	RuleSnapshot     *RuleSnapshot     `json:"rule_snapshot,omitempty"`
	StartedAt        *time.Time        `json:"started_at,omitempty"`
	FinishedAt       *time.Time        `json:"finished_at,omitempty"`
	IdempotencyKey   string            `json:"idempotency_key,omitempty"`
	Version          int               `json:"version"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// Reading 分级施压读数。
type Reading struct {
	ID             string        `json:"id"`
	TaskID         string        `json:"task_id"`
	CircuitID      string        `json:"circuit_id"`
	SegmentID      string        `json:"segment_id"`
	Round          int           `json:"round"`
	VoltageLevel   int           `json:"voltage_level"`
	ResistanceMohm float64       `json:"resistance_mohm"`
	Judged         Judged        `json:"judged"`
	ThresholdMohm  float64       `json:"threshold_mohm"`
	Status         ReadingStatus `json:"status"`
	RecordedBy     string        `json:"recorded_by"`
	RecordedAt     time.Time     `json:"recorded_at"`
	SealedAt       *time.Time    `json:"sealed_at,omitempty"`
	IdempotencyKey string        `json:"idempotency_key,omitempty"`
	Version        int           `json:"version"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// AnomalyOrder 异常工单。
type AnomalyOrder struct {
	ID              string        `json:"id"`
	TaskID          string        `json:"task_id"`
	CircuitID       string        `json:"circuit_id"`
	SegmentID       string        `json:"segment_id"`
	ReadingID       string        `json:"reading_id,omitempty"`
	Title           string        `json:"title"`
	Description     string        `json:"description"`
	RiskLevel       RiskLevel     `json:"risk_level"`
	Status          AnomalyStatus `json:"status"`
	MaintenanceNote string        `json:"maintenance_note,omitempty"`
	ClosedBy        string        `json:"closed_by,omitempty"`
	ClosedAt        *time.Time    `json:"closed_at,omitempty"`
	Version         int           `json:"version"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

// PowerReview 送电复核单。
type PowerReview struct {
	ID           string       `json:"id"`
	CircuitID    string       `json:"circuit_id"`
	TaskID       string       `json:"task_id"`
	IsolationID  string       `json:"isolation_id"`
	Submitter    string       `json:"submitter"`
	Reviewer     string       `json:"reviewer,omitempty"`
	Status       ReviewStatus `json:"status"`
	CheckItems   []string     `json:"check_items"`
	RejectReason string       `json:"reject_reason,omitempty"`
	ReviewedAt   *time.Time   `json:"reviewed_at,omitempty"`
	Version      int          `json:"version"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// NightRelease 夜航放行单。
type NightRelease struct {
	ID             string        `json:"id"`
	CircuitID      string        `json:"circuit_id"`
	TaskID         string        `json:"task_id"`
	PowerReviewID  string        `json:"power_review_id"`
	Status         ReleaseStatus `json:"status"`
	IssuedBy       string        `json:"issued_by"`
	IssuedAt       time.Time     `json:"issued_at"`
	ExpiresAt      time.Time     `json:"expires_at"`
	RevokeReason   string        `json:"revoke_reason,omitempty"`
	IdempotencyKey string        `json:"idempotency_key,omitempty"`
	Version        int           `json:"version"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// AuditLog 审计日志（仅追加）。
type AuditLog struct {
	ID         string         `json:"id"`
	EntityType string         `json:"entity_type"`
	EntityID   string         `json:"entity_id"`
	Action     string         `json:"action"`
	Actor      string         `json:"actor"`
	FromStatus string         `json:"from_status,omitempty"`
	ToStatus   string         `json:"to_status,omitempty"`
	Detail     map[string]any `json:"detail,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
}

// Job 后台作业。
type Job struct {
	ID          string    `json:"id"`
	Type        JobType   `json:"type"`
	Payload     string    `json:"payload"`
	Status      JobStatus `json:"status"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	NextRunAt   time.Time `json:"next_run_at"`
	LastError   string    `json:"last_error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
