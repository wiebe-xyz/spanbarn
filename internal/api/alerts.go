package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/spanbarn/internal/metrics"
	"github.com/wiebe-xyz/spanbarn/internal/service"
)

// validMetricAggs are the supported metric-threshold aggregations.
var validMetricAggs = map[string]bool{"rate": true, "avg": true, "p95": true, "last": true}

// marshalLabelFilters serialises request label filters to the stored JSON string.
func marshalLabelFilters(m map[string]string) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// validateAlertType reports whether t is a known alert type.
func validateAlertType(t string) bool {
	return t == "latency" || t == "error_rate" || t == "metric_threshold"
}

// alertHandlers holds session-authenticated alert endpoint handlers.
type alertHandlers struct {
	svc *service.AlertService
}

// register mounts the alert endpoints; wrap adds the rate limit and the auth.
func (h *alertHandlers) register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("/api/v1/alerts", wrap(h))
	mux.Handle("/api/v1/alerts/", wrap(h))
}

type alertRequest struct {
	ProjectID        int64             `json:"projectId"`
	Environment      string            `json:"environment"`
	Service          string            `json:"service"`
	Operation        string            `json:"operation"`
	Type             string            `json:"type"`
	Threshold        float64           `json:"threshold"`
	ComparisonWindow int               `json:"comparisonWindow"`
	ForMinutes       int               `json:"forMinutes"`
	CooldownMinutes  int               `json:"cooldownMinutes"`
	WebhookURL       string            `json:"webhookUrl"`
	Email            string            `json:"email"`
	Enabled          bool              `json:"enabled"`
	MetricName       string            `json:"metricName"`
	MetricAgg        string            `json:"metricAgg"`
	LabelFilters     map[string]string `json:"labelFilters"`
}

type alertResponse struct {
	ID               int64             `json:"id"`
	ProjectID        int64             `json:"projectId"`
	Environment      string            `json:"environment"`
	Service          string            `json:"service"`
	Operation        string            `json:"operation"`
	Type             string            `json:"type"`
	Threshold        float64           `json:"threshold"`
	ComparisonWindow int               `json:"comparisonWindow"`
	ForMinutes       int               `json:"forMinutes"`
	CooldownMinutes  int               `json:"cooldownMinutes"`
	WebhookURL       string            `json:"webhookUrl"`
	Email            string            `json:"email"`
	Enabled          bool              `json:"enabled"`
	MetricName       string            `json:"metricName,omitempty"`
	MetricAgg        string            `json:"metricAgg,omitempty"`
	LabelFilters     map[string]string `json:"labelFilters,omitempty"`
	LastTriggeredAt  *string           `json:"lastTriggeredAt,omitempty"`
	CreatedAt        string            `json:"createdAt"`
}

func toAlertResponse(a service.Alert) alertResponse {
	resp := alertResponse{
		ID:               a.ID,
		ProjectID:        a.ProjectID,
		Environment:      a.Environment,
		Service:          a.Service,
		Operation:        a.Operation,
		Type:             a.Type,
		Threshold:        a.Threshold,
		ComparisonWindow: a.ComparisonWindow,
		ForMinutes:       a.ForMinutes,
		CooldownMinutes:  a.CooldownMinutes,
		WebhookURL:       a.WebhookURL,
		Email:            a.Email,
		Enabled:          a.Enabled,
		MetricName:       a.MetricName,
		MetricAgg:        a.MetricAgg,
		LabelFilters:     metrics.ParseAttributes([]byte(a.LabelFilters)),
		CreatedAt:        a.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	if a.LastTriggeredAt.Valid {
		s := a.LastTriggeredAt.Time.Format("2006-01-02T15:04:05Z07:00")
		resp.LastTriggeredAt = &s
	}
	return resp
}

// ServeHTTP dispatches alert routes based on URL path and method.
func (h *alertHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")

	// /api/v1/alerts => parts = [api, v1, alerts]
	// /api/v1/alerts/123 => parts = [api, v1, alerts, 123]

	switch {
	case len(parts) == 3:
		// /api/v1/alerts
		switch r.Method {
		case http.MethodGet:
			h.handleList(w, r)
		case http.MethodPost:
			h.handleCreate(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		}
	case len(parts) == 4:
		// /api/v1/alerts/{id}
		id, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid alert ID", "")
			return
		}
		switch r.Method {
		case http.MethodPut:
			h.handleUpdate(w, r, id)
		case http.MethodDelete:
			h.handleDelete(w, r, id)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		}
	default:
		writeError(w, http.StatusNotFound, "not found", "")
	}
}

func (h *alertHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	_, span := apiTracer.Start(r.Context(), "api.alerts.list")
	defer span.End()

	projectID := parseInt64Param(r, "project_id", 0)

	alerts, err := h.svc.List(projectID)
	if err != nil {
		writeServerError(w, r, "failed to list alerts", err)
		return
	}

	resp := make([]alertResponse, len(alerts))
	for i, a := range alerts {
		resp[i] = toAlertResponse(a)
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *alertHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	_, span := apiTracer.Start(r.Context(), "api.alerts.create")
	defer span.End()

	var req alertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", err.Error())
		return
	}

	if msg := normalizeCreateAlertRequest(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg, "")
		return
	}

	alert := service.Alert{
		ProjectID:        req.ProjectID,
		Environment:      req.Environment,
		Service:          req.Service,
		Operation:        req.Operation,
		Type:             req.Type,
		Threshold:        req.Threshold,
		ComparisonWindow: req.ComparisonWindow,
		ForMinutes:       req.ForMinutes,
		CooldownMinutes:  req.CooldownMinutes,
		WebhookURL:       req.WebhookURL,
		Email:            req.Email,
		Enabled:          req.Enabled,
		MetricName:       req.MetricName,
		MetricAgg:        req.MetricAgg,
		LabelFilters:     marshalLabelFilters(req.LabelFilters),
	}

	id, err := h.svc.Create(alert)
	if err != nil {
		writeServerError(w, r, "failed to create alert", err)
		return
	}

	// Fetch the created alert to return full response.
	if created, ok := h.findAlert(req.ProjectID, id); ok {
		writeJSON(w, http.StatusCreated, toAlertResponse(created))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// findAlert looks up one alert of a project by id.
func (h *alertHandlers) findAlert(projectID, id int64) (service.Alert, bool) {
	alerts, err := h.svc.List(projectID)
	if err != nil {
		return service.Alert{}, false
	}
	for _, a := range alerts {
		if a.ID == id {
			return a, true
		}
	}
	return service.Alert{}, false
}

// maxForMinutes caps how long a metric alert can ask the value to stay over the
// threshold, which also caps how far back one evaluation reads.
const maxForMinutes = 24 * 60

// validateForMinutes returns the client error message, or "" when n is valid.
func validateForMinutes(n int) string {
	if n < 0 || n > maxForMinutes {
		return "forMinutes must be between 0 and 1440"
	}
	return ""
}

// normalizeCreateAlertRequest validates a create request and fills in its
// defaults. It returns the client error message, or "" when the request is valid.
func normalizeCreateAlertRequest(req *alertRequest) string {
	if req.ProjectID == 0 || req.Type == "" {
		return "projectId and type are required"
	}
	if !validateAlertType(req.Type) {
		return "type must be 'latency', 'error_rate', or 'metric_threshold'"
	}
	if req.Type == "metric_threshold" {
		if req.MetricName == "" {
			return "metricName is required for metric_threshold alerts"
		}
		if req.MetricAgg == "" {
			req.MetricAgg = "last"
		}
		if !validMetricAggs[req.MetricAgg] {
			return "metricAgg must be one of rate, avg, p95, last"
		}
	} else if req.Service == "" {
		return "service is required for this alert type"
	}
	if msg := validateForMinutes(req.ForMinutes); msg != "" {
		return msg
	}
	if req.ComparisonWindow <= 0 {
		req.ComparisonWindow = 10
	}
	if req.CooldownMinutes <= 0 {
		req.CooldownMinutes = 30
	}
	return ""
}

func (h *alertHandlers) handleUpdate(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.alerts.update")
	defer span.End()
	span.SetAttributes(attribute.Int64("alert.id", id))

	var req alertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", err.Error())
		return
	}

	if req.Type != "" && !validateAlertType(req.Type) {
		writeError(w, http.StatusBadRequest, "type must be 'latency', 'error_rate', or 'metric_threshold'", "")
		return
	}
	if req.Type == "metric_threshold" {
		if req.MetricAgg == "" {
			req.MetricAgg = "last"
		}
		if !validMetricAggs[req.MetricAgg] {
			writeError(w, http.StatusBadRequest, "metricAgg must be one of rate, avg, p95, last", "")
			return
		}
	}

	if msg := validateForMinutes(req.ForMinutes); msg != "" {
		writeError(w, http.StatusBadRequest, msg, "")
		return
	}

	alert := service.Alert{
		ID:               id,
		Environment:      req.Environment,
		Service:          req.Service,
		Operation:        req.Operation,
		Type:             req.Type,
		Threshold:        req.Threshold,
		ComparisonWindow: req.ComparisonWindow,
		ForMinutes:       req.ForMinutes,
		CooldownMinutes:  req.CooldownMinutes,
		WebhookURL:       req.WebhookURL,
		Email:            req.Email,
		Enabled:          req.Enabled,
		MetricName:       req.MetricName,
		MetricAgg:        req.MetricAgg,
		LabelFilters:     marshalLabelFilters(req.LabelFilters),
	}

	if err := h.svc.Update(alert); err != nil {
		writeServerError(w, r, "failed to update alert", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *alertHandlers) handleDelete(w http.ResponseWriter, r *http.Request, id int64) {
	_, span := apiTracer.Start(r.Context(), "api.alerts.delete")
	defer span.End()
	span.SetAttributes(attribute.Int64("alert.id", id))

	if err := h.svc.Delete(id); err != nil {
		writeServerError(w, r, "failed to delete alert", err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
