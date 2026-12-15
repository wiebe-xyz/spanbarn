package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/service"
)

const (
	projectsStatsFresh = 1 * time.Hour
	projectsStatsStale = 24 * time.Hour
)

type projectHandlers struct {
	svc      *service.ProjectService
	settings *service.SettingsService
	cache    *cache.Cache
}

// register mounts the project endpoints; wrap adds the rate limit and the auth.
func (h *projectHandlers) register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("/api/v1/projects", wrap(h))
	mux.Handle("/api/v1/projects/", wrap(h))
}

// projectIDHandler handles a request addressed to one project.
type projectIDHandler func(w http.ResponseWriter, r *http.Request, id int64)

func (h *projectHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/projects")
	path = strings.TrimPrefix(path, "/")

	if path == "" {
		if r.Method == http.MethodGet {
			h.handleList(w, r)
			return
		}
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	if path == "stats" && r.Method == http.MethodGet {
		h.handleStats(w, r)
		return
	}

	parts := strings.SplitN(path, "/", 2)
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id", "")
		return
	}

	sub := ""
	if len(parts) == 2 {
		sub = parts[1]
	}
	byMethod := h.idRoutes(sub)
	if byMethod == nil {
		writeError(w, http.StatusNotFound, "not found", "")
		return
	}
	handler, ok := byMethod[r.Method]
	if !ok {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}
	if !projectKeyMayReach(w, r, id) {
		return
	}
	handler(w, r, id)
}

// idRoutes returns the handlers by HTTP method for /projects/{id}/{sub}, or nil
// when sub is not a known sub-resource. An empty sub is the project itself.
func (h *projectHandlers) idRoutes(sub string) map[string]projectIDHandler {
	if keyID, ok := strings.CutPrefix(sub, "apikeys/"); ok {
		return map[string]projectIDHandler{http.MethodDelete: h.revokeAPIKey(keyID)}
	}
	switch sub {
	case "":
		return map[string]projectIDHandler{http.MethodDelete: h.handleDelete}
	case "approve":
		return map[string]projectIDHandler{http.MethodPost: h.handleApprove}
	case "apikeys":
		return map[string]projectIDHandler{
			http.MethodGet:  h.handleListAPIKeys,
			http.MethodPost: h.handleCreateAPIKey,
		}
	case "e2e":
		return map[string]projectIDHandler{
			http.MethodPost:   h.handleEnableE2E,
			http.MethodDelete: h.handleDisableE2E,
		}
	case "verbose":
		return map[string]projectIDHandler{
			http.MethodPost:   h.handleEnableVerbose,
			http.MethodDelete: h.handleDisableVerbose,
		}
	}
	return nil
}

func (h *projectHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	_, span := apiTracer.Start(r.Context(), "api.projects.list")
	defer span.End()

	projects, err := h.svc.List()
	projects = filterProjectsForKey(r.Context(), projects)
	writeListJSON(w, r, "projects", filterProjectsForOrganization(r.Context(), projects), err)
}

func (h *projectHandlers) handleDelete(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.delete")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", id))

	if err := h.svc.Delete(id); err != nil {
		writeError(w, http.StatusNotFound, "project not found", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *projectHandlers) handleApprove(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.approve")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", id))

	project, err := h.svc.Approve(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "project not found", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(project)
}

func (h *projectHandlers) handleStats(w http.ResponseWriter, r *http.Request) {
	_, span := apiTracer.Start(r.Context(), "api.projects.stats")
	defer span.End()

	key := "projects:stats:24h"
	keyProject := GetProjectID(r.Context())
	if keyProject != 0 {
		key += ":" + strconv.FormatInt(keyProject, 10)
	}
	serveSWR(w, r, h.cache, key, projectsStatsFresh, projectsStatsStale,
		func(_ context.Context) ([]service.ProjectUsageStats, error) {
			stats, err := h.svc.UsageStats(24)
			return filterStatsForKey(keyProject, stats), err
		})
}

type apiKeyResponse struct {
	ID         int64   `json:"id"`
	ProjectID  int64   `json:"projectId"`
	Name       string  `json:"name"`
	Scope      string  `json:"scope"`
	LastUsedAt *string `json:"lastUsedAt"`
	CreatedAt  string  `json:"createdAt"`
}

func (h *projectHandlers) handleListAPIKeys(w http.ResponseWriter, r *http.Request, projectID int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.list_api_keys")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", projectID))

	keys, err := h.svc.APIKeys(projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list api keys", "")
		return
	}
	out := make([]apiKeyResponse, 0, len(keys))
	for _, k := range keys {
		r := apiKeyResponse{
			ID:        k.ID,
			ProjectID: k.ProjectID,
			Name:      k.Name,
			Scope:     k.Scope,
			CreatedAt: k.CreatedAt.Format("2006-01-02T15:04:05Z"),
		}
		if k.LastUsedAt.Valid {
			t := k.LastUsedAt.Time.Format("2006-01-02T15:04:05Z")
			r.LastUsedAt = &t
		}
		out = append(out, r)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

type verboseRequest struct {
	DurationMinutes int `json:"durationMinutes"`
}

type verboseResponse struct {
	ProjectID    int64  `json:"projectId"`
	VerboseUntil string `json:"verboseUntil"`
}

// handleEnableVerbose sets verbose (record-in-detail) mode for a project.
// POST /api/v1/projects/{id}/verbose with body {"durationMinutes": 60}
// Stores boring.verbose_until.project.{id} = Unix timestamp of expiry.
func (h *projectHandlers) handleEnableVerbose(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.enable_verbose")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", id))

	var req verboseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", err.Error())
		return
	}
	if req.DurationMinutes <= 0 {
		req.DurationMinutes = 60
	}
	if req.DurationMinutes > 1440 { // cap at 24h
		req.DurationMinutes = 1440
	}

	until := time.Now().Add(time.Duration(req.DurationMinutes) * time.Minute)
	key := fmt.Sprintf("boring.verbose_until.project.%d", id)
	if err := h.settings.Set(key, strconv.FormatInt(until.Unix(), 10)); err != nil {
		writeServerError(w, r, "failed to set verbose mode", err)
		return
	}
	writeJSON(w, http.StatusOK, verboseResponse{
		ProjectID:    id,
		VerboseUntil: until.UTC().Format(time.RFC3339),
	})
}

// handleDisableVerbose clears verbose mode for a project.
// DELETE /api/v1/projects/{id}/verbose
func (h *projectHandlers) handleDisableVerbose(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.disable_verbose")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", id))

	key := fmt.Sprintf("boring.verbose_until.project.%d", id)
	if err := h.settings.Delete(key); err != nil {
		writeServerError(w, r, "failed to clear verbose mode", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *projectHandlers) handleEnableE2E(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.enable_e2e")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", id))

	if err := h.svc.SetE2E(id, true); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to enable e2e", "")
		return
	}
	p, err := h.svc.ByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}

func (h *projectHandlers) handleDisableE2E(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.projects.disable_e2e")
	defer span.End()
	span.SetAttributes(attribute.Int64("project.id", id))

	if err := h.svc.SetE2E(id, false); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to disable e2e", "")
		return
	}
	p, err := h.svc.ByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}
