package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// SearchTraces searches for traces matching the given filter.
//
// Grouping happens in SQL via SearchTraceSummaries — the previous
// implementation fetched up to filter.Limit*5 raw spans and grouped them in
// Go, which dominated /traces page latency on busy projects.
func (s *QueryService) SearchTraces(ctx context.Context, filter TraceSearchFilter) ([]TraceSummary, error) {
	_, span := tracer.Start(ctx, "query.search_traces")
	span.SetAttributes(
		attribute.String("service", filter.Service),
		attribute.String("operation", filter.Operation),
		attribute.Int("limit", filter.Limit),
	)
	defer span.End()

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}

	excluded := s.withSavedExclusions(filter)

	sf := repository.SpanFilter{
		ProjectID:         filter.ProjectID,
		Service:           filter.Service,
		Operation:         filter.Operation,
		Status:            filter.Status,
		MinDuration:       filter.MinDurationUs,
		RootOnly:          filter.RootOnly,
		SortErrorsFirst:   filter.SortErrorsFirst,
		ExcludeOperations: excluded,
		HasRoot:           filter.HasRoot,
		HasOrphans:        filter.HasOrphans,
		Expr:              filter.Expr,
		From:              filter.From,
		To:                filter.To,
		Limit:             limit,
		Offset:            filter.Offset,
	}

	rows, err := s.repo.SearchTraceSummaries(sf, filter.MinSpans)
	if err != nil {
		return nil, err
	}

	result := make([]TraceSummary, 0, len(rows))
	for _, r := range rows {
		status := "ok"
		if r.HasError {
			status = "error"
		}
		result = append(result, TraceSummary{
			TraceID:        r.TraceID,
			RootSpanName:   r.RootName,
			RootService:    r.RootService,
			DurationUs:     r.RootDuration,
			SpanCount:      r.SpanCount,
			Status:         status,
			StartTime:      time.UnixMicro(r.StartTimeUs),
			RootModel:      r.RootModel,
			PromptCount:    r.PromptCount,
			HasRoot:        r.HasRoot,
			OrphanCount:    r.OrphanCount,
			SpansAvailable: r.SpansAvailable,
		})
	}
	return result, nil
}

// ListTraceGroups returns per-operation aggregates over root spans for the grouped traces view.
// Results are sorted by error count descending, then by total count descending.
// They are cached per filter, with the range snapped to its grain.
func (s *QueryService) ListTraceGroups(ctx context.Context, filter TraceSearchFilter) ([]TraceGroupSummary, error) {
	_, span := tracer.Start(ctx, "query.list_trace_groups")
	span.SetAttributes(
		attribute.String("service", filter.Service),
		attribute.String("status", filter.Status),
	)
	defer span.End()

	var grain time.Duration
	filter.From, filter.To, grain = snapRange(filter.From, filter.To)
	env := environmentOf(ctx)
	key := fmt.Sprintf("tracegroups:%d:%q:%q:%d:%q:%d:%d:%q", filter.ProjectID, filter.Service, filter.Status,
		filter.MinDurationUs, strings.Join(filter.ExcludeOperations, ","), filter.From.Unix(), filter.To.Unix(), env)
	filter.Environment = env
	return readCached(ctx, s.cache, key, grain, func(ctx context.Context) ([]TraceGroupSummary, error) {
		return s.listTraceGroupsUncached(ctx, filter)
	})
}

func (s *QueryService) listTraceGroupsUncached(ctx context.Context, filter TraceSearchFilter) ([]TraceGroupSummary, error) {
	excluded := s.withSavedExclusions(filter)

	sf := repository.SpanFilter{
		ProjectID:         filter.ProjectID,
		Service:           filter.Service,
		Status:            filter.Status,
		MinDuration:       filter.MinDurationUs,
		Environment:       filter.Environment,
		ExcludeOperations: excluded,
		From:              filter.From,
		To:                filter.To,
	}

	if strings.EqualFold(filter.Status, "error") {
		return s.listErrorTraceGroups(ctx, sf)
	}

	groups, source, err := s.rootSpanGroups(ctx, sf)
	if err != nil {
		return nil, err
	}

	rates := s.newOpRates(ctx, filter.ProjectID)
	out := make([]TraceGroupSummary, 0, len(groups))
	for _, g := range groups {
		effective := estimateSpans(g.Count, g.ErrorCount, g.Weights, rates.rate(g.Operation))
		errorRate := 0.0
		if effective > 0 {
			errorRate = float64(g.ErrorCount) / float64(effective)
		}
		out = append(out, TraceGroupSummary{
			Operation:  g.Operation,
			Service:    g.Service,
			Count:      effective,
			ErrorCount: g.ErrorCount,
			ErrorRate:  errorRate,
			P50Us:      g.Hist.Percentile(50),
			P95Us:      g.Hist.Percentile(95),
			P99Us:      g.Hist.Percentile(99),
			Source:     source,
		})
	}

	sortTraceGroups(out)
	return out, nil
}

// sortTraceGroups puts errors first, then the larger groups. Ties sort by
// operation and service, so both sources list equal groups in one order.
func sortTraceGroups(out []TraceGroupSummary) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].ErrorCount != out[j].ErrorCount {
			return out[i].ErrorCount > out[j].ErrorCount
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Operation != out[j].Operation {
			return out[i].Operation < out[j].Operation
		}
		return out[i].Service < out[j].Service
	})
}

// listErrorTraceGroups groups every trace with an error span by its root
// operation, over the whole window. Root spans alone would miss a trace whose
// error is in a child span (a failed client call under an ok page load), and
// the raw span table holds only the interesting window.
func (s *QueryService) listErrorTraceGroups(ctx context.Context, sf repository.SpanFilter) ([]TraceGroupSummary, error) {
	groups, err := s.repo.QueryErrorTraceGroups(ctx, sf)
	if err != nil {
		return nil, err
	}
	out := make([]TraceGroupSummary, 0, len(groups))
	for _, g := range groups {
		n := int64(len(g.Durations))
		p50, p95, p99 := computePercentiles(g.Durations)
		ops := make([]ErrorOperation, 0, len(g.ErrorOperations))
		for _, op := range g.ErrorOperations {
			ops = append(ops, ErrorOperation{Operation: op.Operation, Service: op.Service, Traces: op.Traces, ExampleTraceID: op.ExampleTraceID})
		}
		sort.SliceStable(ops, func(i, j int) bool { return ops[i].Traces > ops[j].Traces })
		out = append(out, TraceGroupSummary{
			Operation: g.Operation, Service: g.Service,
			Count: n, ErrorCount: n, ErrorRate: 1,
			P50Us: p50, P95Us: p95, P99Us: p99,
			ExampleTraceID: g.ExampleTraceID, ErrorOperations: ops,
			Source: SourceSpans,
		})
	}
	sortTraceGroups(out)
	return out, nil
}

// GetTrace returns full trace detail for a given trace ID.
// GetTrace returns a trace's spans. When projectID is non-zero, spans are
// scoped to that project (used by project-scoped read API keys); a zero
// projectID returns the trace across all projects (session/dashboard view).
func (s *QueryService) GetTrace(ctx context.Context, traceID string, projectID int64) (*TraceDetail, error) {
	_, span := tracer.Start(ctx, "query.get_trace")
	span.SetAttributes(attribute.String("trace_id", traceID))
	defer span.End()

	read, err := s.repo.ReadTrace(ctx, traceID, projectID, MaxTraceDetailSpans, maxTraceDetailBytes)
	if err != nil {
		return nil, err
	}
	spans := read.Spans

	errorSpans, err := s.repo.QueryErrorSamples(repository.SpanFilter{
		TraceID: traceID,
		Limit:   1000,
	})
	if err != nil {
		s.logger.Warn("failed to query error samples for trace", "error", err)
	} else {
		spans = append(spans, errorSpans...)
	}

	spans = dedupeSpansByID(filterSpansByProject(spans, projectID))
	if len(spans) == 0 {
		return nil, nil
	}

	root := traceRootSpan(spans)
	totalSpans := len(spans)
	spans, truncated := truncateTraceSpans(spans, root)
	if read.Cut {
		truncated, totalSpans = true, max(totalSpans, read.Total)
	}

	return &TraceDetail{
		TraceID:    traceID,
		Spans:      spans,
		DurationUs: root.DurationUs,
		Service:    root.Service,
		Name:       root.Name,
		TotalSpans: totalSpans,
		Truncated:  truncated,
	}, nil
}

// filterSpansByProject keeps the spans of one project. A zero projectID keeps
// all spans.
func filterSpansByProject(spans []repository.Span, projectID int64) []repository.Span {
	if projectID == 0 {
		return spans
	}
	filtered := make([]repository.Span, 0, len(spans))
	for _, sp := range spans {
		if sp.ProjectID == projectID {
			filtered = append(filtered, sp)
		}
	}
	return filtered
}

// dedupeSpansByID keeps the first span of each span id.
func dedupeSpansByID(spans []repository.Span) []repository.Span {
	seen := make(map[string]bool, len(spans))
	var unique []repository.Span
	for _, sp := range spans {
		if !seen[sp.SpanID] {
			seen[sp.SpanID] = true
			unique = append(unique, sp)
		}
	}
	return unique
}

// traceRootSpan returns the first span without a parent, or the first span when
// every span has one. spans must not be empty.
func traceRootSpan(spans []repository.Span) *repository.Span {
	for i := range spans {
		if spans[i].ParentSpanID == "" {
			return &spans[i]
		}
	}
	return &spans[0]
}

// truncateTraceSpans caps spans at MaxTraceDetailSpans and reports whether it
// cut any. The root always stays in the truncated view; otherwise the UI loses
// the trace's identity. Stable order is start_time_us (set by repo).
func truncateTraceSpans(spans []repository.Span, root *repository.Span) ([]repository.Span, bool) {
	if len(spans) <= MaxTraceDetailSpans {
		return spans, false
	}
	rootSpan := *root
	spans = spans[:MaxTraceDetailSpans]
	for i := range spans {
		if spans[i].SpanID == rootSpan.SpanID {
			return spans, true
		}
	}
	spans[0] = rootSpan
	return spans, true
}

// withSavedExclusions merges the caller's excluded operations with the ones
// saved for the filter's project. A failed lookup is logged and the search goes
// on with the caller's list alone, so excluded operations show up again; the
// log line says why.
func (s *QueryService) withSavedExclusions(filter TraceSearchFilter) []string {
	excluded := filter.ExcludeOperations
	if filter.ProjectID == 0 {
		return excluded
	}
	saved, err := s.repo.ExcludedOperations(filter.ProjectID)
	if err != nil {
		s.logger.Error("load saved trace exclusions failed, searching without them",
			"project_id", filter.ProjectID, "error", err)
		return excluded
	}
	seen := make(map[string]bool, len(excluded))
	for _, op := range excluded {
		seen[op] = true
	}
	for _, op := range saved {
		if !seen[op] {
			excluded = append(excluded, op)
		}
	}
	return excluded
}
