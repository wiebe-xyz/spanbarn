package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/service"
)

type savedQueryHandlers struct {
	svc *service.SavedQueryService
}

// register mounts the saved query endpoints; wrap adds the rate limit and the auth.
func (h *savedQueryHandlers) register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("/api/v1/saved-queries", wrap(h))
	mux.Handle("/api/v1/saved-queries/", wrap(h))
}

func (h *savedQueryHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")

	switch {
	case path == "/api/v1/saved-queries" && r.Method == http.MethodGet:
		h.handleList(w, r)
	case path == "/api/v1/saved-queries" && r.Method == http.MethodPost:
		h.handleCreate(w, r)
	case strings.HasPrefix(path, "/api/v1/saved-queries/") && r.Method == http.MethodDelete:
		h.handleDelete(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
	}
}

func (h *savedQueryHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	projectID := parseInt64Param(r, "project_id", 1)
	queries, err := h.svc.List(projectID)
	writeListJSON(w, r, "saved queries", queries, err)
}

func (h *savedQueryHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProjectID     int64  `json:"projectId"`
		Name          string `json:"name"`
		Service       string `json:"service"`
		Operation     string `json:"operation"`
		Status        string `json:"status"`
		MinDurationUs int64  `json:"minDurationUs"`
		// Filters is the shared filter model. When it is absent, the four
		// legacy fields above are mapped to it.
		Filters json.RawMessage `json:"filters"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", err.Error())
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required", "")
		return
	}
	if body.ProjectID == 0 {
		body.ProjectID = 1
	}
	expr, err := filter.Parse(string(body.Filters))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid filters", err.Error())
		return
	}
	if expr == nil {
		expr = filter.FromLegacy(body.Service, body.Operation, body.Status, body.MinDurationUs)
	}

	id, err := h.svc.Create(service.SavedQuery{
		ProjectID:     body.ProjectID,
		Name:          body.Name,
		Service:       body.Service,
		Operation:     body.Operation,
		Status:        body.Status,
		MinDurationUs: body.MinDurationUs,
		Filters:       json.RawMessage(filter.Marshal(expr)),
	})
	if err != nil {
		writeServerError(w, r, "failed to create saved query", err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (h *savedQueryHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	if len(parts) < 5 {
		writeError(w, http.StatusBadRequest, "missing id", "")
		return
	}
	id, err := strconv.ParseInt(parts[4], 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id", "")
		return
	}
	if err := h.svc.Delete(id); err != nil {
		writeServerError(w, r, "failed to delete saved query", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
