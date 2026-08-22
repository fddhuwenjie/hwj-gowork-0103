package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"airfield/internal/audit"
	"airfield/internal/clock"
	"airfield/internal/repository/sqlite"
	"airfield/internal/service"
)

// apiEnv HTTP 端到端测试环境。
type apiEnv struct {
	t      *testing.T
	server *httptest.Server
}

var apiBaseTime = time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "api.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if err := sqlite.Migrate(context.Background(), db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	clk := clock.NewFake(apiBaseTime)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := service.NewServices(service.Deps{
		Tx: sqlite.NewStore(db), Clk: clk, Log: logger, Audit: audit.NewRecorder(clk),
	})
	h := &Handler{svc: svc, db: db, log: logger}
	rt := NewRouter()
	h.RegisterRoutes(rt)
	srv := httptest.NewServer(withRequestID(rt))
	env := &apiEnv{t: t, server: srv}
	t.Cleanup(func() { srv.Close(); _ = db.Close() })
	return env
}

// do 发起请求并解析响应。
func (e *apiEnv) do(method, path string, body any, headers map[string]string) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Actor", "api-tester")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (e *apiEnv) mustCreate(path string, body any) map[string]any {
	e.t.Helper()
	code, out := e.do(http.MethodPost, path, body, nil)
	if code != http.StatusCreated {
		e.t.Fatalf("创建失败 %s: %d %+v", path, code, out)
	}
	return out
}

// TestHealthz 存活探针。
func TestHealthz(t *testing.T) {
	env := newAPIEnv(t)
	code, out := env.do(http.MethodGet, "/healthz", nil, nil)
	if code != http.StatusOK || out["status"] != "ok" {
		t.Fatalf("健康检查异常: %d %+v", code, out)
	}
}

// TestUnifiedError 统一错误结构：校验失败 400、未知路由 404、状态冲突 409。
func TestUnifiedError(t *testing.T) {
	env := newAPIEnv(t)
	// 参数校验失败
	code, out := env.do(http.MethodPost, "/api/regions", map[string]any{"code": "", "name": ""}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("应为 400，实际 %d", code)
	}
	errObj, ok := out["error"].(map[string]any)
	if !ok || errObj["code"] != "VALIDATION_FAILED" || errObj["request_id"] == "" {
		t.Fatalf("错误结构不统一: %+v", out)
	}
	// 未知路由
	code, out = env.do(http.MethodGet, "/api/nonexistent", nil, nil)
	if code != http.StatusNotFound || out["error"].(map[string]any)["code"] != "NOT_FOUND" {
		t.Fatalf("应为 404 NOT_FOUND: %d %+v", code, out)
	}
	// 非法 JSON
	req, _ := http.NewRequest(http.MethodPost, env.server.URL+"/api/regions", bytes.NewReader([]byte("{")))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应为 400，实际 %d", resp.StatusCode)
	}
}

// TestHTTPChain 通过 HTTP 走通 建档→隔离→窗口→任务→读数→完成 主链。
func TestHTTPChain(t *testing.T) {
	env := newAPIEnv(t)
	region := env.mustCreate("/api/regions", map[string]any{"code": "RG-H1", "name": "东区"})
	ccr := env.mustCreate("/api/ccrs", map[string]any{"region_id": region["id"], "code": "CCR-H1", "name": "一号调光器"})
	circuit := env.mustCreate("/api/circuits", map[string]any{
		"region_id": region["id"], "ccr_id": ccr["id"], "code": "CKT-H1", "name": "东跑道回路", "risk_level": "high",
	})
	seg := env.mustCreate("/api/circuits/"+circuit["id"].(string)+"/segments",
		map[string]any{"seq": 1, "name": "入口段", "length_m": 600, "required": true})
	rule := env.mustCreate("/api/rules", map[string]any{
		"code": "RULE-H1", "created_by": "admin",
		"content": map[string]any{
			"levels":             []map[string]any{{"voltage": 500, "min_mohm": 50}, {"voltage": 1000, "min_mohm": 100}},
			"weather_multiplier": map[string]float64{"1": 1, "2": 1, "3": 1.2, "4": 1.5, "5": 2},
		},
	})
	code, out := env.do(http.MethodPost, "/api/rules/"+rule["id"].(string)+"/activate", map[string]any{"expected_version": 1}, nil)
	if code != http.StatusOK {
		t.Fatalf("启用规则失败: %d %+v", code, out)
	}
	env.mustCreate("/api/regions/"+region["id"].(string)+"/weather", map[string]any{"level": 1, "reporter": "meteo"})
	inst := env.mustCreate("/api/instruments", map[string]any{"code": "INS-H1", "name": "绝缘仪"})
	env.mustCreate("/api/instruments/"+inst["id"].(string)+"/certs", map[string]any{
		"cert_no":    "CERT-H1",
		"issued_at":  apiBaseTime.Add(-24 * time.Hour).Format(time.RFC3339),
		"expires_at": apiBaseTime.Add(720 * time.Hour).Format(time.RFC3339),
	})
	iso := env.mustCreate("/api/isolations", map[string]any{"circuit_id": circuit["id"], "operator_id": "op-a"})
	code, out = env.do(http.MethodPost, "/api/isolations/"+iso["id"].(string)+"/confirm-isolate",
		map[string]any{"confirmer_id": "op-b", "expected_version": 1}, nil)
	if code != http.StatusOK {
		t.Fatalf("双人确认失败: %d %+v", code, out)
	}
	win := env.mustCreate("/api/windows", map[string]any{
		"circuit_id":    circuit["id"],
		"planned_start": apiBaseTime.Add(-time.Hour).Format(time.RFC3339),
		"planned_end":   apiBaseTime.Add(2 * time.Hour).Format(time.RFC3339),
		"applicant":     "planner",
	})
	env.do(http.MethodPost, "/api/windows/"+win["id"].(string)+"/submit", map[string]any{"expected_version": 1}, nil)
	code, out = env.do(http.MethodPost, "/api/windows/"+win["id"].(string)+"/approve", map[string]any{"expected_version": 2}, nil)
	if code != http.StatusOK {
		t.Fatalf("批准窗口失败: %d %+v", code, out)
	}
	task := env.mustCreate("/api/tasks", map[string]any{
		"circuit_id": circuit["id"], "window_id": win["id"],
		"isolation_id": iso["id"], "instrument_id": inst["id"],
	})
	code, out = env.do(http.MethodPost, "/api/tasks/"+task["id"].(string)+"/start", map[string]any{"expected_version": 1}, nil)
	if code != http.StatusOK {
		t.Fatalf("启用任务失败: %d %+v", code, out)
	}
	for _, v := range []int{500, 1000} {
		rd := env.mustCreate("/api/tasks/"+task["id"].(string)+"/readings", map[string]any{
			"segment_id": seg["id"], "voltage_level": v, "resistance_mohm": 500, "recorded_by": "rec",
		})
		code, out = env.do(http.MethodPost, "/api/readings/"+rd["id"].(string)+"/seal", map[string]any{"expected_version": 1}, nil)
		if code != http.StatusOK {
			t.Fatalf("封存失败: %d %+v", code, out)
		}
	}
	code, out = env.do(http.MethodPost, "/api/tasks/"+task["id"].(string)+"/finish", map[string]any{"expected_version": 2}, nil)
	if code != http.StatusOK {
		t.Fatalf("完成任务失败: %d %+v", code, out)
	}
	// 任务详情结论合格
	code, out = env.do(http.MethodGet, "/api/tasks/"+task["id"].(string), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("查询任务失败: %d", code)
	}
	taskObj := out["task"].(map[string]any)
	if taskObj["conclusion"] != "pass" {
		t.Fatalf("结论应为 pass: %+v", taskObj)
	}
}

// TestHTTPIdempotencyHeader 通过请求头的幂等键重放。
func TestHTTPIdempotencyHeader(t *testing.T) {
	env := newAPIEnv(t)
	region := env.mustCreate("/api/regions", map[string]any{"code": "RG-K1", "name": "北区"})
	ccr := env.mustCreate("/api/ccrs", map[string]any{"region_id": region["id"], "code": "CCR-K1", "name": "二号"})
	circuit := env.mustCreate("/api/circuits", map[string]any{
		"region_id": region["id"], "ccr_id": ccr["id"], "code": "CKT-K1", "name": "北回路", "risk_level": "low",
	})
	body := map[string]any{
		"circuit_id":    circuit["id"],
		"planned_start": apiBaseTime.Add(time.Hour).Format(time.RFC3339),
		"planned_end":   apiBaseTime.Add(2 * time.Hour).Format(time.RFC3339),
		"applicant":     "planner",
	}
	headers := map[string]string{"Idempotency-Key": "http-key-1"}
	code1, out1 := env.do(http.MethodPost, "/api/windows", body, headers)
	code2, out2 := env.do(http.MethodPost, "/api/windows", body, headers)
	if code1 != http.StatusCreated || code2 != http.StatusCreated {
		t.Fatalf("幂等重放状态码异常: %d %d", code1, code2)
	}
	if out1["id"] != out2["id"] {
		t.Fatalf("幂等重放应返回同一窗口: %v vs %v", out1["id"], out2["id"])
	}
	// 同键不同体 → 409
	body["applicant"] = "other"
	code3, out3 := env.do(http.MethodPost, "/api/windows", body, headers)
	if code3 != http.StatusConflict || out3["error"].(map[string]any)["code"] != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("应返回幂等冲突: %d %+v", code3, out3)
	}
}

// TestHTTPOptimisticLock HTTP 层乐观锁冲突。
func TestHTTPOptimisticLock(t *testing.T) {
	env := newAPIEnv(t)
	region := env.mustCreate("/api/regions", map[string]any{"code": "RG-L1", "name": "西区"})
	code, out := env.do(http.MethodPatch, "/api/regions/"+region["id"].(string),
		map[string]any{"name": "西区改名", "expected_version": 99}, nil)
	if code != http.StatusConflict || out["error"].(map[string]any)["code"] != "VERSION_CONFLICT" {
		t.Fatalf("应返回乐观锁冲突: %d %+v", code, out)
	}
}

// TestFrontendServed 前端页面与静态资源由同一服务托管。
func TestFrontendServed(t *testing.T) {
	env := newAPIEnv(t)
	for path, ct := range map[string]string{
		"/":                 "text/html",
		"/static/app.js":    "application/javascript",
		"/static/style.css": "text/css",
	} {
		resp, err := http.Get(env.server.URL + path)
		if err != nil {
			t.Fatalf("请求 %s 失败: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s 应为 200，实际 %d", path, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); !bytes.Contains([]byte(got), []byte(ct)) {
			t.Fatalf("%s Content-Type 异常: %s", path, got)
		}
	}
}
