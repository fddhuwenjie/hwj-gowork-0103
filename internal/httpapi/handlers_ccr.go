package httpapi

import (
	"context"
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

// contextType 是本包内 context.Context 的简写别名。
type contextType = context.Context

func (h *Handler) createCCR(w http.ResponseWriter, r *http.Request) {
	var req service.CreateCCRReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.CCR.Create(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listCCRs(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.CCR.List(r.Context(), repository.CCRFilter{
		RegionID: queryString(r, "region_id"), Status: queryString(r, "status"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getCCR(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.CCR.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) updateCCR(w http.ResponseWriter, r *http.Request) {
	var req service.UpdateCCRReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.CCR.Update(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// ccrAction 调光器状态操作通用入口。
func (h *Handler) ccrAction(w http.ResponseWriter, r *http.Request,
	fn func(ctx contextType, actor, id string, version int) (any, error)) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := fn(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) maintenanceCCR(w http.ResponseWriter, r *http.Request) {
	h.ccrAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.CCR.Maintenance(ctx, actor, id, v)
	})
}

func (h *Handler) activateCCR(w http.ResponseWriter, r *http.Request) {
	h.ccrAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.CCR.Activate(ctx, actor, id, v)
	})
}

func (h *Handler) disableCCR(w http.ResponseWriter, r *http.Request) {
	h.ccrAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.CCR.Disable(ctx, actor, id, v)
	})
}
