package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

// versionedReq 携带乐观锁版本的通用动作请求。
type versionedReq struct {
	ExpectedVersion int `json:"expected_version"`
}

// createRegion 创建机场区域。
func (h *Handler) createRegion(w http.ResponseWriter, r *http.Request) {
	var req service.CreateRegionReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Region.Create(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listRegions(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Region.List(r.Context(), repository.RegionFilter{
		Status: queryString(r, "status"), ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getRegion(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Region.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) updateRegion(w http.ResponseWriter, r *http.Request) {
	var req service.UpdateRegionReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Region.Update(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) disableRegion(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Region.Disable(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) reportWeather(w http.ResponseWriter, r *http.Request) {
	var req service.ReportWeatherReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Weather.Report(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) currentWeather(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Weather.Current(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) listWeather(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Weather.List(r.Context(), PathParam(r, "id"), repository.ListParams{Cursor: cursor, Limit: limit})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
