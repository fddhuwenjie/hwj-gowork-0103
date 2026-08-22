package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

func (h *Handler) createWindow(w http.ResponseWriter, r *http.Request) {
	var req service.CreateWindowReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	req.IdempotencyKey = idemKey(r, req.IdempotencyKey)
	m, err := h.svc.Window.Create(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listWindows(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Window.List(r.Context(), repository.WindowFilter{
		CircuitID: queryString(r, "circuit_id"), Status: queryString(r, "status"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getWindow(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Window.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// windowAction 窗口状态操作通用入口。
func (h *Handler) windowAction(w http.ResponseWriter, r *http.Request,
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

func (h *Handler) submitWindow(w http.ResponseWriter, r *http.Request) {
	h.windowAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Window.Submit(ctx, actor, id, v)
	})
}

func (h *Handler) approveWindow(w http.ResponseWriter, r *http.Request) {
	h.windowAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Window.Approve(ctx, actor, id, v)
	})
}

func (h *Handler) rejectWindow(w http.ResponseWriter, r *http.Request) {
	h.windowAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Window.Reject(ctx, actor, id, v)
	})
}

func (h *Handler) cancelWindow(w http.ResponseWriter, r *http.Request) {
	h.windowAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Window.Cancel(ctx, actor, id, v)
	})
}
