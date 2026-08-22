package httpapi

import (
	"net/http"
)

// atRiskCircuits 临近夜航窗口仍未完成复测的回路。
func (h *Handler) atRiskCircuits(w http.ResponseWriter, r *http.Request) {
	within, err := queryInt(r, "within_hours", 12)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, err := h.svc.Query.AtRiskCircuits(r.Context(), within)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// unreleasedTasks 按区域与风险等级稳定分页的未放行任务。
func (h *Handler) unreleasedTasks(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Query.UnreleasedTasks(r.Context(),
		queryString(r, "region_id"), queryString(r, "risk_level"), cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// expiringInstruments 校准即将到期且已被未来任务占用的仪器。
func (h *Handler) expiringInstruments(w http.ResponseWriter, r *http.Request) {
	days, err := queryInt(r, "days", 30)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, err := h.svc.Query.ExpiringInstruments(r.Context(), days)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ccrTrend 同一调光器关联回路的连续绝缘衰减趋势。
func (h *Handler) ccrTrend(w http.ResponseWriter, r *http.Request) {
	ccrID := queryString(r, "ccr_id")
	if ccrID == "" {
		writeError(w, r, errMissingParam("ccr_id"))
		return
	}
	res, err := h.svc.Query.CCRTrend(r.Context(), ccrID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ruleDiff 规则版本生效前后判定差异。
func (h *Handler) ruleDiff(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Query.RuleDiff(r.Context(),
		queryString(r, "circuit_id"), queryString(r, "from_rule"), queryString(r, "to_rule"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
