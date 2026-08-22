package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

func (h *Handler) issueRelease(w http.ResponseWriter, r *http.Request) {
	var req service.IssueReleaseReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	req.IdempotencyKey = idemKey(r, req.IdempotencyKey)
	m, err := h.svc.Release.Issue(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listReleases(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Release.List(r.Context(), repository.ReleaseFilter{
		CircuitID: queryString(r, "circuit_id"), Status: queryString(r, "status"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getRelease(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Release.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// revokeReleaseReq 撤销放行请求。
type revokeReleaseReq struct {
	Reason          string `json:"reason"`
	ExpectedVersion int    `json:"expected_version"`
}

func (h *Handler) revokeRelease(w http.ResponseWriter, r *http.Request) {
	var req revokeReleaseReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Release.Revoke(r.Context(), actorOf(r), PathParam(r, "id"), req.Reason, req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}
