package httpapi

import (
	"database/sql"
	"log/slog"
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

// Handler 聚合全部资源处理器。
type Handler struct {
	svc *service.Services
	db  *sql.DB
	log *slog.Logger
}

// RegisterRoutes 注册全部路由。
func (h *Handler) RegisterRoutes(rt *Router) {
	// 运维
	rt.GET("/healthz", h.healthz)
	rt.GET("/api/audits", h.listAudits)
	rt.GET("/api/jobs", h.listJobs)
	rt.POST("/api/jobs/{id}/retry", h.retryJob)

	// 主数据
	rt.POST("/api/regions", h.createRegion)
	rt.GET("/api/regions", h.listRegions)
	rt.GET("/api/regions/{id}", h.getRegion)
	rt.PATCH("/api/regions/{id}", h.updateRegion)
	rt.POST("/api/regions/{id}/disable", h.disableRegion)
	rt.POST("/api/regions/{id}/weather", h.reportWeather)
	rt.GET("/api/regions/{id}/weather/current", h.currentWeather)
	rt.GET("/api/regions/{id}/weather", h.listWeather)

	rt.POST("/api/ccrs", h.createCCR)
	rt.GET("/api/ccrs", h.listCCRs)
	rt.GET("/api/ccrs/{id}", h.getCCR)
	rt.PATCH("/api/ccrs/{id}", h.updateCCR)
	rt.POST("/api/ccrs/{id}/maintenance", h.maintenanceCCR)
	rt.POST("/api/ccrs/{id}/activate", h.activateCCR)
	rt.POST("/api/ccrs/{id}/disable", h.disableCCR)

	rt.POST("/api/circuits", h.createCircuit)
	rt.GET("/api/circuits", h.listCircuits)
	rt.GET("/api/circuits/{id}", h.getCircuit)
	rt.PATCH("/api/circuits/{id}", h.updateCircuit)
	rt.POST("/api/circuits/{id}/disable", h.disableCircuit)
	rt.POST("/api/circuits/{id}/segments", h.addSegment)
	rt.GET("/api/circuits/{id}/segments", h.listSegments)
	rt.PATCH("/api/segments/{id}", h.updateSegment)
	rt.POST("/api/segments/{id}/disable", h.disableSegment)

	// 隔离
	rt.POST("/api/isolations", h.applyIsolation)
	rt.GET("/api/isolations", h.listIsolations)
	rt.GET("/api/isolations/{id}", h.getIsolation)
	rt.POST("/api/isolations/{id}/confirm-isolate", h.confirmIsolate)
	rt.POST("/api/isolations/{id}/restore", h.restoreIsolation)
	rt.POST("/api/isolations/{id}/void", h.voidIsolation)

	// 规则与仪器
	rt.POST("/api/rules", h.createRule)
	rt.GET("/api/rules", h.listRules)
	rt.GET("/api/rules/{id}", h.getRule)
	rt.POST("/api/rules/{id}/activate", h.activateRule)
	rt.POST("/api/rules/{id}/retire", h.retireRule)

	rt.POST("/api/instruments", h.createInstrument)
	rt.GET("/api/instruments", h.listInstruments)
	rt.GET("/api/instruments/{id}", h.getInstrument)
	rt.PATCH("/api/instruments/{id}", h.updateInstrument)
	rt.POST("/api/instruments/{id}/disable", h.disableInstrument)
	rt.POST("/api/instruments/{id}/certs", h.addCert)
	rt.GET("/api/instruments/{id}/certs", h.listCerts)
	rt.POST("/api/certs/{id}/revoke", h.revokeCert)

	// 窗口与任务
	rt.POST("/api/windows", h.createWindow)
	rt.GET("/api/windows", h.listWindows)
	rt.GET("/api/windows/{id}", h.getWindow)
	rt.POST("/api/windows/{id}/submit", h.submitWindow)
	rt.POST("/api/windows/{id}/approve", h.approveWindow)
	rt.POST("/api/windows/{id}/reject", h.rejectWindow)
	rt.POST("/api/windows/{id}/cancel", h.cancelWindow)

	rt.POST("/api/tasks", h.createTask)
	rt.GET("/api/tasks", h.listTasks)
	rt.GET("/api/tasks/{id}", h.getTask)
	rt.POST("/api/tasks/{id}/start", h.startTask)
	rt.POST("/api/tasks/{id}/finish", h.finishTask)
	rt.POST("/api/tasks/{id}/cancel", h.cancelTask)
	rt.POST("/api/tasks/{id}/retests", h.createRetest)
	rt.POST("/api/tasks/{id}/readings", h.recordReading)
	rt.GET("/api/tasks/{id}/readings", h.listReadings)
	rt.POST("/api/readings/{id}/seal", h.sealReading)

	// 异常、复核与放行
	rt.POST("/api/anomalies", h.createAnomaly)
	rt.GET("/api/anomalies", h.listAnomalies)
	rt.GET("/api/anomalies/{id}", h.getAnomaly)
	rt.POST("/api/anomalies/{id}/start-maintenance", h.startMaintenance)
	rt.POST("/api/anomalies/{id}/close", h.closeAnomaly)

	rt.POST("/api/power-reviews", h.submitReview)
	rt.GET("/api/power-reviews", h.listReviews)
	rt.GET("/api/power-reviews/{id}", h.getReview)
	rt.POST("/api/power-reviews/{id}/approve", h.approveReview)
	rt.POST("/api/power-reviews/{id}/reject", h.rejectReview)
	rt.POST("/api/power-reviews/{id}/void", h.voidReview)

	rt.POST("/api/releases", h.issueRelease)
	rt.GET("/api/releases", h.listReleases)
	rt.GET("/api/releases/{id}", h.getRelease)
	rt.POST("/api/releases/{id}/revoke", h.revokeRelease)

	// 业务查询
	rt.GET("/api/queries/at-risk-circuits", h.atRiskCircuits)
	rt.GET("/api/queries/unreleased-tasks", h.unreleasedTasks)
	rt.GET("/api/queries/expiring-instruments", h.expiringInstruments)
	rt.GET("/api/queries/ccr-trend", h.ccrTrend)
	rt.GET("/api/queries/rule-diff", h.ruleDiff)

	// 前端静态资源
	rt.GET("/", h.serveIndex)
	rt.GET("/static/{file}", h.serveStatic)
}

// healthz 存活探针：检查数据库连通性。
func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	if err := PingDB(r.Context(), h.db); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unhealthy", "db": "down"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "db": "up"})
}

// listAudits 审计日志查询。
func (h *Handler) listAudits(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Tx().Read().Audits.List(r.Context(), repository.AuditFilter{
		EntityType: queryString(r, "entity_type"),
		EntityID:   queryString(r, "entity_id"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// listJobs 后台作业查询。
func (h *Handler) listJobs(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Job.List(r.Context(), repository.JobFilter{
		Status: queryString(r, "status"), Type: queryString(r, "type"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// retryJob 手动重试失败作业。
func (h *Handler) retryJob(w http.ResponseWriter, r *http.Request) {
	job, err := h.svc.Job.ManualRetry(r.Context(), actorOf(r), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}
