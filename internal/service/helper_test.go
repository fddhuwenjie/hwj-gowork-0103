package service

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"airfield/internal/apperr"
	"airfield/internal/audit"
	"airfield/internal/clock"
	"airfield/internal/domain"
	"airfield/internal/repository"
	"airfield/internal/repository/sqlite"
)

// testEnv 测试环境：真实临时 SQLite 文件 + 假时钟 + 全套服务。
type testEnv struct {
	t   *testing.T
	db  *sql.DB
	clk *clock.Fake
	svc *Services
}

var baseTime = time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)

// newTestEnv 在临时目录创建真实 SQLite 文件并组装服务。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := sqlite.Migrate(context.Background(), db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	clk := clock.NewFake(baseTime)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := NewServices(Deps{
		Tx:    sqlite.NewStore(db),
		Clk:   clk,
		Log:   logger,
		Audit: audit.NewRecorder(clk),
	})
	env := &testEnv{t: t, db: db, clk: clk, svc: svc}
	t.Cleanup(func() { _ = db.Close() })
	return env
}

func (e *testEnv) ctx() context.Context { return context.Background() }

// ---- 主数据快捷构建 ----

func (e *testEnv) makeRegion(code string) *domain.Region {
	e.t.Helper()
	m, err := e.svc.Region.Create(e.ctx(), "tester", CreateRegionReq{Code: code, Name: "区域" + code})
	if err != nil {
		e.t.Fatalf("创建区域失败: %v", err)
	}
	return m
}

func (e *testEnv) makeCCR(regionID, code string) *domain.CCR {
	e.t.Helper()
	m, err := e.svc.CCR.Create(e.ctx(), "tester", CreateCCRReq{RegionID: regionID, Code: code, Name: "调光器" + code})
	if err != nil {
		e.t.Fatalf("创建调光器失败: %v", err)
	}
	return m
}

func (e *testEnv) makeCircuit(regionID, ccrID, code, risk string) *domain.Circuit {
	e.t.Helper()
	m, err := e.svc.Circuit.Create(e.ctx(), "tester", CreateCircuitReq{
		RegionID: regionID, CCRID: ccrID, Code: code, Name: "回路" + code, RiskLevel: risk,
	})
	if err != nil {
		e.t.Fatalf("创建回路失败: %v", err)
	}
	return m
}

func (e *testEnv) addSegment(circuitID string, seq int, required bool) *domain.Segment {
	e.t.Helper()
	m, err := e.svc.Circuit.AddSegment(e.ctx(), "tester", circuitID, CreateSegmentReq{
		Seq: seq, Name: "区段", LengthM: 800, Required: required,
	})
	if err != nil {
		e.t.Fatalf("添加区段失败: %v", err)
	}
	return m
}

// defaultRuleContent 双电压级次规则：500V≥50MΩ、1000V≥100MΩ。
func defaultRuleContent() domain.RuleContent {
	return domain.RuleContent{
		Levels: []domain.RuleLevel{{Voltage: 500, MinMohm: 50}, {Voltage: 1000, MinMohm: 100}},
		WeatherMultiplier: map[string]float64{
			"1": 1.0, "2": 1.0, "3": 1.2, "4": 1.5, "5": 2.0,
		},
	}
}

func (e *testEnv) makeActiveRule(code string, content domain.RuleContent) *domain.RuleVersion {
	e.t.Helper()
	m, err := e.svc.Rule.Create(e.ctx(), "tester", CreateRuleReq{Code: code, Content: content, CreatedBy: "rule-maker"})
	if err != nil {
		e.t.Fatalf("起草规则失败: %v", err)
	}
	m, err = e.svc.Rule.Activate(e.ctx(), "tester", m.ID, m.Version)
	if err != nil {
		e.t.Fatalf("启用规则失败: %v", err)
	}
	return m
}

func (e *testEnv) reportWeather(regionID string, level int) {
	e.t.Helper()
	_, err := e.svc.Weather.Report(e.ctx(), "tester", regionID, ReportWeatherReq{Level: level, Reporter: "meteo"})
	if err != nil {
		e.t.Fatalf("填报天气失败: %v", err)
	}
}

func (e *testEnv) makeInstrument(code string) *domain.Instrument {
	e.t.Helper()
	m, err := e.svc.Instrument.Create(e.ctx(), "tester", CreateInstrumentReq{Code: code, Name: "绝缘仪" + code})
	if err != nil {
		e.t.Fatalf("创建仪器失败: %v", err)
	}
	_, err = e.svc.Instrument.AddCert(e.ctx(), "tester", m.ID, CreateCertReq{
		CertNo:    "CERT-" + code,
		IssuedAt:  baseTime.Add(-24 * time.Hour).Format(time.RFC3339),
		ExpiresAt: baseTime.Add(720 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		e.t.Fatalf("登记证书失败: %v", err)
	}
	return m
}

func (e *testEnv) makeIsolation(circuitID string) *domain.IsolationPermit {
	e.t.Helper()
	m, err := e.svc.Isolation.Apply(e.ctx(), "op-zhang", ApplyIsolationReq{CircuitID: circuitID, OperatorID: "op-zhang"})
	if err != nil {
		e.t.Fatalf("申请隔离失败: %v", err)
	}
	m, err = e.svc.Isolation.ConfirmIsolate(e.ctx(), "op-li", m.ID, ConfirmIsolateReq{ConfirmerID: "op-li", ExpectedVersion: m.Version})
	if err != nil {
		e.t.Fatalf("确认隔离失败: %v", err)
	}
	return m
}

// makeApprovedWindow 创建并批准窗口；offsetHours/DurationHours 相对基准时间。
func (e *testEnv) makeApprovedWindow(circuitID string, offsetHours, durationHours float64) *domain.TestWindow {
	e.t.Helper()
	start := baseTime.Add(time.Duration(offsetHours * float64(time.Hour)))
	end := start.Add(time.Duration(durationHours * float64(time.Hour)))
	m, err := e.svc.Window.Create(e.ctx(), "planner", CreateWindowReq{
		CircuitID: circuitID, PlannedStart: start.Format(time.RFC3339),
		PlannedEnd: end.Format(time.RFC3339), Applicant: "planner",
	})
	if err != nil {
		e.t.Fatalf("创建窗口失败: %v", err)
	}
	m, err = e.svc.Window.Submit(e.ctx(), "planner", m.ID, m.Version)
	if err != nil {
		e.t.Fatalf("申报窗口失败: %v", err)
	}
	m, err = e.svc.Window.Approve(e.ctx(), "chief", m.ID, m.Version)
	if err != nil {
		e.t.Fatalf("批准窗口失败: %v", err)
	}
	return m
}

// startedFixture 完成到"任务已启用"的全部前置，返回各实体。
type startedFixture struct {
	Region     *domain.Region
	CCR        *domain.CCR
	Circuit    *domain.Circuit
	Segments   []*domain.Segment
	Rule       *domain.RuleVersion
	Instrument *domain.Instrument
	Isolation  *domain.IsolationPermit
	Window     *domain.TestWindow
	Task       *domain.TestTask
}

// makeStartedTask 构建一条已启用任务（含两个必测区段、天气 1 级、默认规则）。
func (e *testEnv) makeStartedTask(suffix string) *startedFixture {
	e.t.Helper()
	f := &startedFixture{}
	f.Region = e.makeRegion("RG-" + suffix)
	f.CCR = e.makeCCR(f.Region.ID, "CCR-"+suffix)
	f.Circuit = e.makeCircuit(f.Region.ID, f.CCR.ID, "CKT-"+suffix, "high")
	f.Segments = []*domain.Segment{e.addSegment(f.Circuit.ID, 1, true), e.addSegment(f.Circuit.ID, 2, true)}
	f.Rule = e.makeActiveRule("RULE-"+suffix, defaultRuleContent())
	e.reportWeather(f.Region.ID, 1)
	f.Instrument = e.makeInstrument("INS-" + suffix)
	f.Isolation = e.makeIsolation(f.Circuit.ID)
	f.Window = e.makeApprovedWindow(f.Circuit.ID, -1, 3)
	task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{
		CircuitID: f.Circuit.ID, WindowID: f.Window.ID,
		IsolationID: f.Isolation.ID, InstrumentID: f.Instrument.ID,
	})
	if err != nil {
		e.t.Fatalf("创建任务失败: %v", err)
	}
	task, err = e.svc.Task.Start(e.ctx(), "planner", task.ID, task.Version)
	if err != nil {
		e.t.Fatalf("启用任务失败: %v", err)
	}
	f.Task = task
	return f
}

// recordAndSeal 采集并封存一条读数。
func (e *testEnv) recordAndSeal(task *domain.TestTask, segmentID string, voltage int, mohm float64) *domain.Reading {
	e.t.Helper()
	rd, err := e.svc.Reading.Record(e.ctx(), "recorder", task.ID, RecordReadingReq{
		SegmentID: segmentID, VoltageLevel: voltage, ResistanceMohm: mohm, RecordedBy: "recorder",
	})
	if err != nil {
		e.t.Fatalf("采集读数失败(%dV): %v", voltage, err)
	}
	rd, err = e.svc.Reading.Seal(e.ctx(), "recorder", rd.ID, rd.Version)
	if err != nil {
		e.t.Fatalf("封存读数失败(%dV): %v", voltage, err)
	}
	return rd
}

// finishAllPass 两个必测区段全部级次合格并完成任务。
func (e *testEnv) finishAllPass(f *startedFixture) *domain.TestTask {
	e.t.Helper()
	for _, seg := range f.Segments {
		e.recordAndSeal(f.Task, seg.ID, 500, 500)
		e.recordAndSeal(f.Task, seg.ID, 1000, 800)
	}
	task, err := e.svc.Task.Finish(e.ctx(), "planner", f.Task.ID, f.Task.Version)
	if err != nil {
		e.t.Fatalf("完成任务失败: %v", err)
	}
	return task
}

// ---- 查询过滤快捷构造 ----

func auditFilter(entityID string) repository.AuditFilter {
	return repository.AuditFilter{EntityID: entityID, ListParams: repository.ListParams{Limit: 100}}
}

func anomalyByTask(taskID string) repository.AnomalyFilter {
	return repository.AnomalyFilter{TaskID: taskID, ListParams: repository.ListParams{Limit: 100}}
}

// assertAppErr 断言错误为指定错误码的应用错误。
func assertAppErr(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误码 %s，但无错误", code)
	}
	ae := apperr.As(err)
	if ae == nil || ae.Code != code {
		t.Fatalf("期望错误码 %s，实际错误 %v", code, err)
	}
}
