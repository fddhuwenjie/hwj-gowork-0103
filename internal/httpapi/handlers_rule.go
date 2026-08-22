package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

func (h *Handler) createRule(w http.ResponseWriter, r *http.Request) {
	var req service.CreateRuleReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Rule.Create(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listRules(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Rule.List(r.Context(), repository.RuleFilter{
		Status: queryString(r, "status"), ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getRule(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Rule.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) activateRule(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Rule.Activate(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) retireRule(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Rule.Retire(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}
