package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

func (h *Handler) createInstrument(w http.ResponseWriter, r *http.Request) {
	var req service.CreateInstrumentReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Instrument.Create(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listInstruments(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Instrument.List(r.Context(), repository.InstrumentFilter{
		Status: queryString(r, "status"), ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getInstrument(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Instrument.Get(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) updateInstrument(w http.ResponseWriter, r *http.Request) {
	var req service.UpdateInstrumentReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Instrument.Update(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) disableInstrument(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Instrument.Disable(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) addCert(w http.ResponseWriter, r *http.Request) {
	var req service.CreateCertReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Instrument.AddCert(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listCerts(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Instrument.ListCerts(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) revokeCert(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Instrument.RevokeCert(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}
