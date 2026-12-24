package api

import (
	"encoding/json"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/spanbarn/internal/service"
)

// queryHandlers holds session-authenticated query endpoint handlers.
type queryHandlers struct {
	svc *service.QueryService
}

// register mounts the trace, service, dashboard and prompt query endpoints.
// Every route runs as apiRL(auth(cache(handler))); a nil cache leaves the
// response uncached, which detail endpoints want.
func (h *queryHandlers) register(mux *http.ServeMux, env *routeEnv) {
	cache60 := func(next http.Handler) http.Handler { return cacheMiddleware(60, next) }
	read, session := env.readAuth, env.sessionAuth

	routes := []struct {
		path  string
		auth  func(http.Handler) http.Handler
		cache func(http.Handler) http.Handler
		h     http.Handler
	}{
		{"/api/v1/services", read, cache60, http.HandlerFunc(h.handleServices)},
		{"/api/v1/services/", read, cache60, h},
		{"/api/v1/traces", read, cache60, http.HandlerFunc(h.handleTraces)},
		{"/api/v1/spans/search", read, cache60, http.HandlerFunc(h.handleSpanSearch)},
		{"/api/v1/traces/groups", read, nil, http.HandlerFunc(h.handleTraceGroups)},
		{"/api/v1/traces/", read, nil, http.HandlerFunc(h.handleTraceDetail)},
		{"/api/v1/trace-health/orphan-spans", read, cache60, http.HandlerFunc(h.handleOrphanSpans)},
		{"/api/v1/trace-health/rootless-traces", read, cache60, http.HandlerFunc(h.handleRootlessTraces)},
		{"/api/v1/trace-health/single-span-traces", read, cache60, http.HandlerFunc(h.handleSingleSpanTraces)},
		{"/api/v1/trace-health/span-names", read, cache60, http.HandlerFunc(h.handleSpanNames)},
		{"/api/v1/attributes", read, cache60, http.HandlerFunc(h.handleAttributes)},
		{"/api/v1/attributes/compare", read, cache60, http.HandlerFunc(h.handleAttributeCompare)},
		{"/api/v1/heatmap", read, cache60, http.HandlerFunc(h.handleHeatmap)},
		{"/api/v1/environments", read, cache60, http.HandlerFunc(h.handleEnvironments)},
		{"/api/v1/analyze", read, cache60, http.HandlerFunc(h.handleAnalyze)},
		{"/api/v1/analyze/series", read, cache60, http.HandlerFunc(h.handleAnalyzeSeries)},
		{"/api/v1/dependencies", read, cache60, http.HandlerFunc(h.handleDependencies)},
		{"/api/v1/dependencies/traces", read, cache60, http.HandlerFunc(h.handleDependencyTraces)},
		{"/api/v1/database", read, cache60, http.HandlerFunc(h.handleDatabaseQueries)},
		{"/api/v1/database/detail", read, nil, http.HandlerFunc(h.handleDatabaseQueryDetail)},
		{"/api/v1/prompts", read, cache60, http.HandlerFunc(h.handlePrompts)},
		{"/api/v1/span-ledger", read, cache60, http.HandlerFunc(h.handleSpanLedger)},
		{"/api/v1/prompts/detail", read, nil, http.HandlerFunc(h.handlePromptDetail)},
		{"/api/v1/service-map", read, cache60, http.HandlerFunc(h.handleServiceMap)},
		{"/api/v1/dashboard/counts", read, cache60, http.HandlerFunc(h.handleDashboardCounts)},
		{"/api/v1/dashboard/percentiles", read, cache60, http.HandlerFunc(h.handleDashboardPercentiles)},
		{"/api/v1/dashboard/heatmap", read, cache60, http.HandlerFunc(h.handleDashboardHeatmap)},
		// Web vitals are RUM aggregates that the query service does not scope by
		// project, so they stay session-only (not exposed by the read-key CLI).
		{"/api/v1/web-vitals", session, cache60, http.HandlerFunc(h.handleWebVitals)},
		{"/api/v1/web-vitals/timeseries", session, cache60, http.HandlerFunc(h.handleWebVitalsTimeseries)},
	}
	for _, r := range routes {
		next := r.h
		if r.cache != nil {
			next = r.cache(next)
		}
		mux.Handle(r.path, env.apiRL(r.auth(next)))
	}
}

func (h *queryHandlers) handleServices(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.services")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	ctx, ok = scopeEnvironment(ctx, w, r)
	if !ok {
		return
	}

	serverOnly := r.URL.Query().Get("server_only") == "true"

	services, err := h.svc.ListServices(ctx, scope.ProjectID, scope.From, scope.To, serverOnly)
	writeQueryJSON(w, r, services, err)
}

func (h *queryHandlers) handleOperations(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.operations")
	defer span.End()

	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	svcName := pathParam(r.URL.Path, "service")
	if svcName == "" {
		writeError(w, http.StatusBadRequest, "missing service", "")
		return
	}
	span.SetAttributes(attribute.String("service", svcName))

	scope, err := parseQueryScope(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid time range", err.Error())
		return
	}

	ctx, ok := scopeEnvironment(ctx, w, r)
	if !ok {
		return
	}

	kind := r.URL.Query().Get("kind")

	ops, err := h.svc.ListOperations(ctx, scope.ProjectID, svcName, scope.From, scope.To, kind)
	writeQueryJSON(w, r, ops, err)
}

func (h *queryHandlers) handleTimeseries(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.timeseries")
	defer span.End()

	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	svcName := pathParam(r.URL.Path, "service")
	opName := pathParam(r.URL.Path, "operation")
	if svcName == "" || opName == "" {
		writeError(w, http.StatusBadRequest, "missing service or operation", "")
		return
	}
	span.SetAttributes(
		attribute.String("service", svcName),
		attribute.String("operation", opName),
	)

	scope, err := parseQueryScope(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid time range", err.Error())
		return
	}

	// Without an interval the service picks one for the window.
	var interval time.Duration
	if v := r.URL.Query().Get("interval"); v != "" {
		interval = parseInterval(v)
	}

	ctx, ok := scopeEnvironment(ctx, w, r)
	if !ok {
		return
	}

	ts, err := h.svc.GetTimeseries(ctx, scope.ProjectID, svcName, opName, scope.From, scope.To, interval)
	writeQueryJSON(w, r, ts, err)
}

func (h *queryHandlers) handleTraces(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.traces")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	limit := parseIntParam(r, "limit", 50)
	if limit > 200 {
		limit = 200
	}

	hasRoot, orphans := parseStructureFilter(r)
	expr, ok := parseFilterParam(w, r)
	if !ok {
		return
	}
	filter := service.TraceSearchFilter{
		Expr:              expr,
		HasRoot:           hasRoot,
		HasOrphans:        orphans,
		ProjectID:         scope.ProjectID,
		Service:           scope.Service,
		Operation:         r.URL.Query().Get("operation"),
		Status:            r.URL.Query().Get("status"),
		MinDurationUs:     parseInt64Param(r, "min_duration_us", 0),
		MinSpans:          parseIntParam(r, "min_spans", 0),
		RootOnly:          r.URL.Query().Get("root_only") == "true",
		ExcludeOperations: r.URL.Query()["exclude_operation"],
		From:              scope.From,
		To:                scope.To,
		Limit:             limit,
		Offset:            parseIntParam(r, "offset", 0),
		AttrKey:           r.URL.Query().Get("attr_key"),
		AttrValue:         r.URL.Query().Get("attr_value"),
	}

	traces, err := h.svc.SearchTraces(ctx, filter)
	if err != nil {
		writeFilterQueryError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, traces)
}

func (h *queryHandlers) handleTraceGroups(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.trace_groups")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	ctx, ok = scopeEnvironment(ctx, w, r)
	if !ok {
		return
	}

	filter := service.TraceSearchFilter{
		ProjectID:         scope.ProjectID,
		Service:           scope.Service,
		Status:            r.URL.Query().Get("status"),
		MinDurationUs:     parseInt64Param(r, "min_duration_us", 0),
		ExcludeOperations: r.URL.Query()["exclude_operation"],
		From:              scope.From,
		To:                scope.To,
	}

	groups, err := h.svc.ListTraceGroups(ctx, filter)
	writeQueryJSON(w, r, groups, err)
}

func (h *queryHandlers) handleTraceDetail(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.trace_detail")
	defer span.End()

	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", "")
		return
	}

	traceID := pathParam(r.URL.Path, "traceId")
	if traceID == "" {
		writeError(w, http.StatusBadRequest, "missing traceId", "")
		return
	}
	span.SetAttributes(attribute.String("trace_id", traceID))

	detail, err := h.svc.GetTrace(ctx, traceID, parseInt64Param(r, "project_id", 0))
	if err != nil {
		writeServerError(w, r, "query failed", err)
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "trace not found", "")
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *queryHandlers) handleDependencies(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.dependencies")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	ctx, ok = scopeEnvironment(ctx, w, r)
	if !ok {
		return
	}

	deps, coverage, err := h.svc.ListDependencies(ctx, scope.ProjectID, scope.From, scope.To, scope.Service)
	writeQueryJSONCovered(w, r, deps, coverage, err)
}

func (h *queryHandlers) handleDependencyTraces(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.dependency_traces")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	target := r.URL.Query().Get("target")
	targetType := r.URL.Query().Get("target_type")
	if target == "" {
		writeError(w, http.StatusBadRequest, "missing target parameter", "")
		return
	}

	limit := parseIntParam(r, "limit", 20)
	if limit > 100 {
		limit = 100
	}

	traces, err := h.svc.GetDependencyTraces(ctx, scope.ProjectID, target, targetType, scope.From, scope.To, limit)
	writeQueryJSON(w, r, traces, err)
}

func (h *queryHandlers) handleDatabaseQueries(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.database")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	queries, coverage, err := h.svc.ListDatabaseQueries(ctx, scope.ProjectID, scope.From, scope.To, scope.Service)
	writeQueryJSONCovered(w, r, queries, coverage, err)
}

func (h *queryHandlers) handleDatabaseQueryDetail(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.database_detail")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	pattern := r.URL.Query().Get("pattern")
	if pattern == "" {
		writeError(w, http.StatusBadRequest, "missing pattern parameter", "")
		return
	}

	spans, err := h.svc.GetDatabaseQuerySpans(ctx, scope.ProjectID, scope.From, scope.To, pattern, scope.Service)
	writeQueryJSON(w, r, spans, err)
}

func (h *queryHandlers) handleServiceMap(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.service_map")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	ctx, ok = scopeEnvironment(ctx, w, r)
	if !ok {
		return
	}

	sm, err := h.svc.GetServiceMap(ctx, scope.ProjectID, scope.From, scope.To)
	writeQueryJSON(w, r, sm, err)
}

func (h *queryHandlers) handleWebVitals(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.web_vitals")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	vitals, err := h.svc.GetWebVitals(ctx, scope.Service, scope.From, scope.To)
	writeQueryJSON(w, r, vitals, err)
}

func (h *queryHandlers) handleWebVitalsTimeseries(w http.ResponseWriter, r *http.Request) {
	ctx, span := apiTracer.Start(r.Context(), "api.query.web_vitals_timeseries")
	defer span.End()

	scope, ok := parseGetScope(w, r)
	if !ok {
		return
	}

	page := r.URL.Query().Get("page")
	metric := r.URL.Query().Get("metric")
	if metric == "" {
		writeError(w, http.StatusBadRequest, "missing required parameter: metric", "")
		return
	}

	interval := parseInterval(r.URL.Query().Get("interval"))

	ts, err := h.svc.GetWebVitalsTimeseries(ctx, scope.Service, page, metric, scope.From, scope.To, interval)
	writeQueryJSON(w, r, ts, err)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// coveredFromHeader carries Coverage.CoveredFrom for list endpoints whose
// body is a bare JSON array: the header leaves the array as existing clients
// parse it. It is set only when the list read the newest spans of the range.
const coveredFromHeader = "X-Spanbarn-Covered-From"

func writeCoverage(w http.ResponseWriter, c service.Coverage) {
	if c.Truncated && c.CoveredFrom != nil {
		w.Header().Set(coveredFromHeader, c.CoveredFrom.UTC().Format(time.RFC3339))
	}
}

// writeQueryJSON ends a query handler: a service error becomes a 500, anything
// else is written as the 200 JSON body.
func writeQueryJSON(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		writeServerError(w, r, "query failed", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// writeQueryJSONCovered is writeQueryJSON for a list that reports its coverage
// in a header; the header is set only when the read succeeded.
func writeQueryJSONCovered(w http.ResponseWriter, r *http.Request, v any, c service.Coverage, err error) {
	if err == nil {
		writeCoverage(w, c)
	}
	writeQueryJSON(w, r, v, err)
}

// writeListJSON writes a JSON list response for a list endpoint: a query error
// becomes a 500, a nil slice is normalised to [] (so the client always sees an
// array), and the list is written with 200. what names the resource in the
// error message.
func writeListJSON[T any](w http.ResponseWriter, r *http.Request, what string, list []T, err error) {
	if err != nil {
		writeServerError(w, r, "failed to list "+what, err)
		return
	}
	if list == nil {
		list = []T{}
	}
	writeJSON(w, http.StatusOK, list)
}
