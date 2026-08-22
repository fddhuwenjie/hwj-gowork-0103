package httpapi

import (
	"net/http"

	"airfield/internal/repository"
	"airfield/internal/service"
)

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var req service.CreateTaskReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	req.IdempotencyKey = idemKey(r, req.IdempotencyKey)
	m, err := h.svc.Task.Create(r.Context(), actorOf(r), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listTasks(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := h.svc.Task.List(r.Context(), repository.TaskFilter{
		CircuitID: queryString(r, "circuit_id"), Status: queryString(r, "status"),
		Conclusion: queryString(r, "conclusion"),
		ListParams: repository.ListParams{Cursor: cursor, Limit: limit},
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// taskDetail 任务详情响应：任务本体 + 读数汇总。
type taskDetail struct {
	Task     any `json:"task"`
	Readings any `json:"readings"`
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	id := PathParam(r, "id")
	m, err := h.svc.Task.Get(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	readings, err := h.svc.Reading.ListByTask(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, taskDetail{Task: m, Readings: readings})
}

// taskAction 任务状态操作通用入口。
func (h *Handler) taskAction(w http.ResponseWriter, r *http.Request,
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

func (h *Handler) startTask(w http.ResponseWriter, r *http.Request) {
	h.taskAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Task.Start(ctx, actor, id, v)
	})
}

func (h *Handler) finishTask(w http.ResponseWriter, r *http.Request) {
	h.taskAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Task.Finish(ctx, actor, id, v)
	})
}

func (h *Handler) cancelTask(w http.ResponseWriter, r *http.Request) {
	h.taskAction(w, r, func(ctx contextType, actor, id string, v int) (any, error) {
		return h.svc.Task.Cancel(ctx, actor, id, v)
	})
}

func (h *Handler) createRetest(w http.ResponseWriter, r *http.Request) {
	var req service.CreateRetestReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	req.IdempotencyKey = idemKey(r, req.IdempotencyKey)
	m, err := h.svc.Task.CreateRetest(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) recordReading(w http.ResponseWriter, r *http.Request) {
	var req service.RecordReadingReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	req.IdempotencyKey = idemKey(r, req.IdempotencyKey)
	m, err := h.svc.Reading.Record(r.Context(), actorOf(r), PathParam(r, "id"), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) listReadings(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Reading.ListByTask(r.Context(), PathParam(r, "id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) sealReading(w http.ResponseWriter, r *http.Request) {
	var req versionedReq
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	m, err := h.svc.Reading.Seal(r.Context(), actorOf(r), PathParam(r, "id"), req.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}
