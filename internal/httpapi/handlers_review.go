package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

func (h *Handler) submitReview(w http.ResponseWriter, r *http.Request) {
	var req service.SubmitReviewReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	req.IdempotencyKey = idemKey(r, req.IdempotencyKey)
	m, err := h.svc.Review.Submit(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listReviews(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Review.List(r.Context(), repository.ReviewFilter{
		CircuitID: queryString(r, "circuit_id"), Status: queryString(r, "status"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getReview(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Review.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) approveReview(w http.ResponseWriter, r *http.Request) {
	var req service.ReviewActionReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Review.Approve(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) rejectReview(w http.ResponseWriter, r *http.Request) {
	var req service.ReviewActionReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Review.Reject(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) voidReview(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Review.Void(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}
