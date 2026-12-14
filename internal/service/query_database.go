package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/deptarget"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// ListDatabaseQueries extracts database query patterns from client spans
// and returns aggregated performance metrics per normalized query.
// It reads the range's newest spanReadLimit spans; Coverage says when that
// was less than the whole range.
func (s *QueryService) ListDatabaseQueries(ctx context.Context, projectID int64, from, to time.Time, svcFilter string) ([]DatabaseQuerySummary, Coverage, error) {
	_, span := tracer.Start(ctx, "query.list_database_queries")
	defer span.End()

	from, to, grain := snapRange(from, to)
	cacheKey := fmt.Sprintf("dbq:%d:%s:%d:%d", projectID, svcFilter, from.Unix(), to.Unix())
	list, err := readCached(ctx, s.cache, cacheKey, grain, func(ctx context.Context) (coveredList[DatabaseQuerySummary], error) {

		sf := repository.SpanFilter{
			ProjectID: projectID,
			Service:   svcFilter,
			From:      from,
			To:        to,
			Limit:     spanReadLimit,
		}

		spans, err := s.traces.QuerySpans(sf)
		if err != nil {
			return coveredList[DatabaseQuerySummary]{}, err
		}

		type queryStats struct {
			callSample
			operation string
			dbSystem  string
			dbName    string
		}
		byPattern := make(map[string]*queryStats)

		for _, sp := range spans {
			pattern, attrs, ok := databaseQueryPattern(sp)
			if !ok {
				continue
			}

			operation, _ := deptarget.StringAttr(attrs, "db.operation")
			if operation == "" {
				operation = extractSQLOperation(pattern)
			}
			dbSystem, _ := deptarget.StringAttr(attrs, "db.system")
			dbName, _ := deptarget.StringAttr(attrs, "db.name")

			st, seen := byPattern[pattern]
			if !seen {
				st = &queryStats{
					operation: strings.ToUpper(operation),
					dbSystem:  dbSystem,
					dbName:    dbName,
				}
				byPattern[pattern] = st
			}
			st.add(sp)
		}

		sr := s.estimator.projectRate(ctx, projectID)
		result := make([]DatabaseQuerySummary, 0, len(byPattern))
		for pattern, st := range byPattern {
			f := st.figures(sr)
			result = append(result, DatabaseQuerySummary{
				Pattern:   pattern,
				Operation: st.operation,
				DBSystem:  st.dbSystem,
				DBName:    st.dbName,
				CallCount: f.calls,
				LatencyStats: LatencyStats{
					ErrorCount: f.errors,
					ErrorRate:  f.errorRate,
					P50Us:      f.p50,
					P95Us:      f.p95,
					P99Us:      f.p99,
				},
				TotalTimeUs: st.totalTime,
			})
		}

		sort.Slice(result, func(i, j int) bool {
			return result[i].TotalTimeUs > result[j].TotalTimeUs
		})

		return coveredList[DatabaseQuerySummary]{Items: result, Coverage: spanCoverage(spans)}, nil
	})
	return list.Items, list.Coverage, err
}

// GetDatabaseQuerySpans returns individual span executions matching a specific
// normalized SQL pattern, enriched with caller context (parent span name +
// service) so you can see which operation triggered each query.
func (s *QueryService) GetDatabaseQuerySpans(ctx context.Context, projectID int64, from, to time.Time, pattern, svcFilter string) ([]DatabaseQuerySpan, error) {
	_, span := tracer.Start(ctx, "query.get_database_query_spans")
	defer span.End()

	sf := repository.SpanFilter{
		ProjectID: projectID,
		Service:   svcFilter,
		From:      from,
		To:        to,
		Limit:     1000,
	}

	spans, err := s.traces.QuerySpans(sf)
	if err != nil {
		return nil, err
	}

	// First pass: collect matching spans and parent IDs to look up.
	type match struct {
		sp           repository.Span
		errorMessage string
	}
	var matches []match
	var parentIDs []string

	for _, sp := range spans {
		errMsg, ok := matchDatabaseQuerySpan(sp, pattern)
		if !ok {
			continue
		}
		matches = append(matches, match{sp: sp, errorMessage: errMsg})
		if sp.ParentSpanID != "" {
			parentIDs = append(parentIDs, sp.ParentSpanID)
		}
	}

	// Second pass: batch-fetch parent spans to get caller name + service.
	callerBySpanID := s.callerSpans(parentIDs)

	result := make([]DatabaseQuerySpan, 0, len(matches))
	for _, m := range matches {
		dqs := DatabaseQuerySpan{
			SpanID:       m.sp.SpanID,
			TraceID:      m.sp.TraceID,
			ParentSpanID: m.sp.ParentSpanID,
			Service:      m.sp.Service,
			DurationUs:   m.sp.DurationUs,
			Status:       m.sp.Status,
			ErrorMessage: m.errorMessage,
			StartTimeUs:  m.sp.StartTimeUs,
			IngestedAt:   m.sp.IngestedAt.Format(time.RFC3339),
		}
		if caller, ok := callerBySpanID[m.sp.ParentSpanID]; ok {
			dqs.CallerName = caller.Name
			dqs.CallerService = caller.Service
		}
		result = append(result, dqs)
	}
	return result, nil
}

// databaseQueryPattern is the one test of what counts as a database query span
// and which pattern it belongs to. The list groups by it and the detail read
// matches on it, so a pattern in the list finds the same spans in the detail.
// A span counts when it is a client span with db.system and a non-empty
// pattern: the normalized db.statement, or the lowercased span name when the
// span has no statement. It returns the parsed attributes for the caller.
func databaseQueryPattern(sp repository.Span) (pattern string, attrs map[string]any, ok bool) {
	if !deptarget.IsClientKind(sp.Kind) {
		return "", nil, false
	}
	attrs = parseAttrs(sp.Attributes)
	if attrs == nil {
		return "", nil, false
	}
	if dbSystem, _ := deptarget.StringAttr(attrs, "db.system"); dbSystem == "" {
		return "", nil, false
	}
	pattern = strings.ToLower(sp.Name)
	if statement, _ := deptarget.StringAttr(attrs, "db.statement"); statement != "" {
		pattern = NormalizeSQL(statement)
	}
	if pattern == "" {
		return "", nil, false
	}
	return pattern, attrs, true
}

// matchDatabaseQuerySpan reports whether sp is a database query span of the
// given pattern, and returns the error message the span carries, if any.
func matchDatabaseQuerySpan(sp repository.Span, pattern string) (errorMessage string, ok bool) {
	p, attrs, ok := databaseQueryPattern(sp)
	if !ok || p != pattern {
		return "", false
	}
	return firstStringAttr(attrs, "exception.message", "error.message", "db.error.message"), true
}

// firstStringAttr returns the first non-empty string attribute among keys.
func firstStringAttr(attrs map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, _ := deptarget.StringAttr(attrs, k); v != "" {
			return v
		}
	}
	return ""
}

// callerSpans fetches the spans with the given ids by span id. A failing lookup
// leaves the callers empty.
func (s *QueryService) callerSpans(spanIDs []string) map[string]repository.Span {
	callers := make(map[string]repository.Span)
	if len(spanIDs) == 0 {
		return callers
	}
	parents, err := s.traces.GetSpansBySpanIDs(spanIDs)
	if err != nil {
		return callers
	}
	for _, p := range parents {
		callers[p.SpanID] = p
	}
	return callers
}

func parseAttrs(attrJSON string) map[string]any {
	if attrJSON == "" || attrJSON == "{}" {
		return nil
	}
	var attrs map[string]any
	if err := json.Unmarshal([]byte(attrJSON), &attrs); err != nil {
		return nil
	}
	return attrs
}

func extractSQLOperation(pattern string) string {
	pattern = strings.TrimSpace(pattern)
	if i := strings.IndexByte(pattern, ' '); i > 0 {
		return pattern[:i]
	}
	return pattern
}

// DatabaseQuerySpan is a single span execution of a database query,
// enriched with caller context from the parent span.
type DatabaseQuerySpan struct {
	SpanID        string `json:"spanId"`
	TraceID       string `json:"traceId"`
	ParentSpanID  string `json:"parentSpanId"`
	Service       string `json:"service"`
	CallerName    string `json:"callerName"`    // parent span's operation name
	CallerService string `json:"callerService"` // parent span's service
	DurationUs    int64  `json:"durationUs"`
	Status        string `json:"status"`
	ErrorMessage  string `json:"errorMessage"`
	StartTimeUs   int64  `json:"startTimeUs"`
	IngestedAt    string `json:"ingestedAt"`
}

// DatabaseQuerySummary holds metrics for a single normalized query pattern.
type DatabaseQuerySummary struct {
	Pattern   string `json:"pattern"`
	Operation string `json:"operation"`
	DBSystem  string `json:"dbSystem"`
	DBName    string `json:"dbName"`
	CallCount int64  `json:"callCount"`
	LatencyStats
	TotalTimeUs int64 `json:"totalTimeUs"`
}
