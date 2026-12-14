package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/service"
)

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	_, span := apiTracer.Start(r.Context(), "api.ingest.receive", trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()

	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	var batch SpanBatch
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&batch); err != nil {
		if strings.Contains(err.Error(), "http: request body too large") {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large", "")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON", err.Error())
		return
	}

	// Stamp every span with the authenticated project (matches the OTLP path
	// in otlp.go). Zero for the static/admin key or session ingest.
	projectID := GetProjectID(r.Context())

	// Validate and convert each span.
	var errs []string
	records := make([]model.SpanRecord, 0, len(batch.Spans))
	for i, sp := range batch.Spans {
		if err := validateSpan(sp); err != nil {
			errs = append(errs, fmt.Sprintf("span[%d]: %s", i, err.Error()))
			continue
		}

		rec := model.SpanRecord{
			ProjectID:    projectID,
			TraceID:      sp.TraceID,
			SpanID:       sp.SpanID,
			ParentSpanID: sp.ParentSpanID,
			Name:         sp.Name,
			Service:      sp.Service,
			Resource:     sp.Resource,
			Kind:         normalizeKind(sp.Kind),
			Status:       normalizeStatus(sp.Status),
			StartTimeUs:  sp.StartTime,
			DurationUs:   sp.Duration,
			Attributes:   sp.Attributes,
			Events:       sp.Events,
		}

		finishSpanRecord(&rec)

		records = append(records, rec)
	}

	if len(errs) > 0 {
		writeError(w, http.StatusBadRequest, "validation failed", strings.Join(errs, "; "))
		return
	}

	span.SetAttributes(attribute.Int("span_count", len(records)))

	// The JSON API enqueues directly and skips the trace buffer, as it always
	// has; it still counts toward spans_ingested_total.
	s.countIngestedSpans(len(records))
	for _, rec := range records {
		s.ingest.Enqueue(rec)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(IngestResponse{Accepted: len(records)})
}

func validateSpan(sp SpanInput) error {
	var missing []string
	if sp.TraceID == "" {
		missing = append(missing, "traceId")
	}
	if sp.SpanID == "" {
		missing = append(missing, "spanId")
	}
	if sp.Name == "" {
		missing = append(missing, "name")
	}
	if sp.Service == "" {
		missing = append(missing, "service")
	}
	if sp.StartTime == 0 {
		missing = append(missing, "startTime")
	}
	if sp.Duration < 0 {
		missing = append(missing, "duration")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required fields: %s", strings.Join(missing, ", "))
	}
	return nil
}

func normalizeKind(kind string) string {
	if kind == "" {
		return "internal"
	}
	return kind
}

func normalizeStatus(status string) string {
	if status == "" {
		return "unset"
	}
	return status
}

// finishSpanRecord completes a span record built from a client request, the
// same way for the JSON API and for OTLP: it derives the resource from the
// attributes when the client sent none, then collapses the parameter lists.
func finishSpanRecord(rec *model.SpanRecord) {
	if rec.Resource == "" && len(rec.Attributes) > 0 {
		rec.Resource = extractResource(rec.Name, rec.Attributes)
	}
	collapseSpanParams(rec)
}

// collapseSpanParams collapses variable-length bind-placeholder lists (e.g.
// `IN (?,?,?)`) in a span's name and resource so parameterized SQL statements
// group as a single operation instead of one per placeholder count.
func collapseSpanParams(rec *model.SpanRecord) {
	rec.Name = service.CollapseParamLists(rec.Name)
	rec.Resource = service.CollapseParamLists(rec.Resource)
}

// extractResource tries to derive a resource name from span attributes.
// It checks common attribute keys in priority order, then falls back to the
// attribute that identifies the operation for spans of known instrumentation.
func extractResource(spanName string, raw json.RawMessage) string {
	var attrs map[string]any
	if err := json.Unmarshal(raw, &attrs); err != nil {
		return ""
	}
	keys := []string{"http.route", "db.statement", "rpc.method", "aws.operation"}
	if k := fallbackResourceKey(spanName); k != "" {
		keys = append(keys, k)
	}
	for _, k := range keys {
		if v, ok := attrs[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

// fallbackResourceKey names the attribute that stands in for a resource on
// spans that carry none of the common keys. Claude Code tool spans have
// tool_name and its LLM request spans have model; the interaction root has
// neither, so it keeps an empty resource.
func fallbackResourceKey(spanName string) string {
	switch {
	case spanName == "claude_code.llm_request":
		return "model"
	case spanName == "claude_code.tool" || strings.HasPrefix(spanName, "claude_code.tool."):
		return "tool_name"
	}
	return ""
}

func writeError(w http.ResponseWriter, status int, msg, details string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	resp := ErrorResponse{Error: msg}
	if details != "" {
		resp.Details = details
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// queryTimeoutError is the error code of a read that outran its budget; the
// web client retries on it after queryTimeoutRetrySeconds.
const (
	queryTimeoutError        = "query_timeout"
	queryTimeoutRetrySeconds = 2
)

// statusClientClosedRequest is nginx's 499: the client went away before the
// response was ready.
const statusClientClosedRequest = 499

func writeServerError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if errors.Is(err, context.Canceled) {
		// The caller aborted (tab closed, request superseded). Nothing failed
		// on the server, so it is neither an error log nor a 500.
		slog.Debug(msg+": client canceled", "method", r.Method, "path", r.URL.Path)
		writeError(w, statusClientClosedRequest, "client closed request", "")
		return
	}
	attrs := []any{"error", err, "method", r.Method, "path", r.URL.Path}
	if id := getRequestID(r); id != "" {
		attrs = append(attrs, "request_id", id)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		// The read outran its budget. A cached read is still scanning and its
		// result lands in the cache, so the client retries shortly. The
		// response itself must not be cached.
		slog.Info(msg+": read budget exceeded", attrs...)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", strconv.Itoa(queryTimeoutRetrySeconds))
		writeError(w, http.StatusServiceUnavailable, queryTimeoutError, msg)
		return
	}
	slog.Error(msg, attrs...)
	writeError(w, http.StatusInternalServerError, msg, "")
}
