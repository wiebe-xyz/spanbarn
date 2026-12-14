package repository

import (
	"fmt"
	"strings"
	"time"
)

// appendCommonWhere appends the optional span filters shared by the span/trace
// query methods — project, service, operation, status, minimum duration and the
// ingested_at time range — as parameterised predicates. Method-specific filters
// (trace ID, operation exclusions) are added separately by the caller. All
// predicates are ANDed, so the append order does not affect results.
func (f SpanFilter) appendCommonWhere(where []string, args []any) ([]string, []any) {
	if f.ProjectID != 0 {
		where = append(where, "project_id = ?")
		args = append(args, f.ProjectID)
	}
	if f.Service != "" {
		where = append(where, "service = ?")
		args = append(args, f.Service)
	}
	if f.Operation != "" {
		where = append(where, "name = ?")
		args = append(args, f.Operation)
	}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	if f.MinDuration > 0 {
		where = append(where, "duration_us >= ?")
		args = append(args, f.MinDuration)
	}
	if !f.From.IsZero() {
		where = append(where, "ingested_at >= ?")
		args = append(args, f.From)
	}
	if !f.To.IsZero() {
		where = append(where, "ingested_at <= ?")
		args = append(args, f.To)
	}
	return where, args
}

func (r *Repository) QuerySpans(f SpanFilter) ([]Span, error) {
	f, err := r.withCalc(f)
	if err != nil {
		return nil, err
	}
	var where []string
	var args []any

	where, args = f.appendCommonWhere(where, args)
	if f.TraceID != "" {
		where = append(where, "trace_id = ?")
		args = append(args, f.TraceID)
	}
	where, args, err = f.appendExprWhere(where, args)
	if err != nil {
		return nil, err
	}

	q := "SELECT " + spanColumns + " FROM spans"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY ingested_at DESC"

	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	q += fmt.Sprintf(" LIMIT %d", limit)
	if f.Offset > 0 {
		q += fmt.Sprintf(" OFFSET %d", f.Offset)
	}

	return r.scanSpans(q, args...)
}

func (r *Repository) GetTraceByID(traceID string) ([]Span, error) {
	return r.scanSpans(
		"SELECT "+spanColumns+" FROM spans WHERE trace_id = ? ORDER BY start_time_us",
		traceID,
	)
}

func (r *Repository) GetSpansBySpanIDs(spanIDs []string) ([]Span, error) {
	if len(spanIDs) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(spanIDs))
	args := make([]any, len(spanIDs))
	for i, id := range spanIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	return r.scanSpans(
		"SELECT "+spanColumns+" FROM spans WHERE span_id IN ("+strings.Join(placeholders, ",")+")",
		args...,
	)
}

// GetSpansForAggregation returns the oldest spans ingested at or before cutoff,
// with their Durable flag so retention can copy durable spans to error_samples.
func (r *Repository) GetSpansForAggregation(cutoff time.Time, limit int) ([]Span, error) {
	if limit <= 0 {
		limit = 1000
	}
	ctx, cancel := r.queryContext()
	defer cancel()
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+spanColumns+", durable FROM spans WHERE ingested_at <= ? ORDER BY ingested_at LIMIT ?",
		cutoff, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Span
	for rows.Next() {
		var s Span
		if err := scanSpanInto(rows, &s, &s.Durable); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
