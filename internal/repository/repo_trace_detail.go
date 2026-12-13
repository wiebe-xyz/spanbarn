package repository

import (
	"context"
	"database/sql"
	"fmt"
)

// TraceRead is the part of one trace a detail view loads.
type TraceRead struct {
	Spans []Span
	// Cut reports that the trace holds more spans than Spans.
	Cut bool
	// Total counts the trace's distinct spans. It is set only when Cut.
	Total int
}

// spanColumns lists the columns of one span row in the order scanSpanInto reads
// them. Every spans read selects these, and a read that wants more appends its
// columns after them.
const spanColumns = `id, project_id, trace_id, span_id, COALESCE(parent_span_id,''), name, service, resource, kind, status, start_time_us, duration_us, attributes, events, ingested_at, COALESCE(sample_weight, 0)`

const traceSpanColumns = "SELECT " + spanColumns + " FROM spans WHERE trace_id = ?"

// ReadTrace loads a trace's spans in start order, up to maxSpans rows and until
// their attributes and events pass maxBytes; the span that passes it is the
// last. A cut read still holds the trace's root. A non-zero projectID keeps one
// project's spans. Without these bounds one large trace is loaded whole before
// the response is cut to size (#641).
func (r *Repository) ReadTrace(ctx context.Context, traceID string, projectID int64, maxSpans, maxBytes int) (TraceRead, error) {
	where, args := "", []any{traceID}
	if projectID != 0 {
		where, args = " AND project_id = ?", append(args, projectID)
	}
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	// One row past maxSpans tells a full trace from a cut one.
	spans, over, err := r.scanSpansWithin(ctx, maxBytes,
		fmt.Sprintf("%s%s ORDER BY start_time_us LIMIT %d", traceSpanColumns, where, maxSpans+1), args...)
	if err != nil {
		return TraceRead{}, err
	}
	read := TraceRead{Spans: spans, Cut: over}
	if len(spans) > maxSpans {
		read.Spans, read.Cut = spans[:maxSpans], true
	}
	if !read.Cut {
		return read, nil
	}
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(DISTINCT span_id) FROM spans WHERE trace_id = ?"+where, args...).Scan(&read.Total); err != nil {
		return TraceRead{}, fmt.Errorf("count trace spans: %w", err)
	}
	return read, r.keepRoot(ctx, &read, where, args)
}

// keepRoot puts the trace's root in place of the first loaded span when the
// cut left it out.
func (r *Repository) keepRoot(ctx context.Context, read *TraceRead, where string, args []any) error {
	for _, sp := range read.Spans {
		if sp.ParentSpanID == "" {
			return nil
		}
	}
	root, _, err := r.scanSpansWithin(ctx, 0,
		traceSpanColumns+where+" AND COALESCE(parent_span_id,'') = '' ORDER BY start_time_us LIMIT 1", args...)
	if err != nil {
		return fmt.Errorf("read trace root: %w", err)
	}
	if len(root) == 1 && len(read.Spans) > 0 {
		read.Spans[0] = root[0]
	}
	return nil
}

// scanSpansWithin scans spans until their attributes and events pass maxBytes,
// and reports whether rows were left behind. The first span is always read.
func (r *Repository) scanSpansWithin(ctx context.Context, maxBytes int, query string, args ...any) ([]Span, bool, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []Span
	size := 0
	for rows.Next() {
		if len(out) > 0 && size > maxBytes {
			return out, true, nil
		}
		s, err := scanSpan(rows)
		if err != nil {
			return nil, false, err
		}
		size += len(s.Attributes) + len(s.Events)
		out = append(out, s)
	}
	return out, false, rows.Err()
}

func scanSpan(rows *sql.Rows) (Span, error) {
	var s Span
	err := scanSpanInto(rows, &s)
	return s, err
}

// scanSpanInto reads the spanColumns of the current row into s, then any extra
// destinations for columns appended after them.
func scanSpanInto(rows *sql.Rows, s *Span, extra ...any) error {
	dest := append([]any{
		&s.ID, &s.ProjectID, &s.TraceID, &s.SpanID, &s.ParentSpanID,
		&s.Name, &s.Service, &s.Resource, &s.Kind, &s.Status,
		&s.StartTimeUs, &s.DurationUs, &s.Attributes, &s.Events, &s.IngestedAt, &s.SampleWeight,
	}, extra...)
	return rows.Scan(dest...)
}
