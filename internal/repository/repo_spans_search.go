package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// TraceSummaryRow is the per-trace summary produced by SearchTraceSummaries.
// Keeping this in the repo layer lets the SQL aggregate everything instead of
// shipping raw spans to Go for a group-by.
type TraceSummaryRow struct {
	TraceID      string
	StartTimeUs  int64
	SpanCount    int
	HasError     bool
	RootName     string
	RootService  string
	RootDuration int64
	RootModel    string
	PromptCount  int
	// HasRoot is nil while the summary's structure is not computed yet.
	HasRoot *bool
	// OrphanCount is the number of spans whose parent is absent from the trace.
	OrphanCount int
	// SpansAvailable is false when none of the trace's spans remain in spans or
	// error_samples, so its detail would answer 404 (issue #169).
	SpansAvailable bool
}

// SearchTraceSummaries returns at most filter.Limit trace summaries matching the
// filter, ordered by ingested_at descending (or errors-first). It reads the
// pre-rolled trace_summaries table — one indexed row per trace — instead of
// grouping every span in the window, which timed out on busy projects.
//
// Filters map onto the summary's root/rollup columns: Service→root_service,
// Operation/ExcludeOperations→root_name, Status(error/ok)→has_error,
// MinDuration→root_duration_us (whole-trace duration), From/To→ingested_at,
// minSpans→span_count. Error traces stay listed until the error cutoff because
// their summaries are retained that long (see repo_trace_summaries.go), so
// dropping the old spans∪error_samples UNION does not lose them.
//
// The search stops when ctx ends or after the query timeout, whichever comes
// first: an open read keeps the write-ahead log from being truncated.
func (r *Repository) SearchTraceSummaries(ctx context.Context, f SpanFilter, minSpans int) ([]TraceSummaryRow, error) {
	f, err := r.withCalc(f)
	if err != nil {
		return nil, err
	}
	where, args, err := f.traceSummaryWhere(minSpans)
	if err != nil {
		return nil, err
	}
	where, args, err = r.attrIndexWhere(f, where, args)
	if err != nil {
		return nil, err
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	q := fmt.Sprintf(`SELECT %s
		FROM trace_summaries%s
		ORDER BY %s
		LIMIT %d OFFSET %d`, traceSummaryColumns, whereSQL, summaryOrder(f), limit, f.Offset)
	switch {
	case f.SortErrorsFirst:
		q = errorsFirstSummaryQuery(whereSQL, limit, f.Offset)
		args = append(args, args...)
	case f.newestByErrorHalves():
		q = newestSummaryQuery(whereSQL, limit, f.Offset)
		args = append(args, args...)
	}
	// The driver interrupts a statement only up to its first row. MATERIALIZED
	// makes SQLite read the whole page before it returns that row.
	q = "WITH page AS MATERIALIZED (" + q + ") SELECT * FROM page"

	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	order, byTrace, err := scanTraceSummaryRows(rows, limit)
	if err != nil {
		return nil, err
	}
	if len(order) == 0 {
		return nil, nil
	}

	r.attachPromptStats(ctx, order, byTrace)
	r.attachSpanAvailability(ctx, order, byTrace)

	out := make([]TraceSummaryRow, 0, len(order))
	for _, t := range order {
		out = append(out, *byTrace[t])
	}
	return out, nil
}

// traceSummaryWhere builds the trace_summaries WHERE conditions for a filter.
func (f SpanFilter) traceSummaryWhere(minSpans int) ([]string, []any, error) {
	b := &whereBuilder{}
	if f.ProjectID != 0 {
		b.add("project_id = ?", f.ProjectID)
	}
	if f.Service != "" {
		b.add("root_service = ?", f.Service)
	}
	if f.Operation != "" {
		b.add("root_name = ?", f.Operation)
	}
	if f.Status != "" {
		if strings.EqualFold(f.Status, "error") {
			b.add("has_error = 1")
		} else {
			b.add("has_error = 0")
		}
	}
	if f.MinDuration > 0 {
		b.add("root_duration_us >= ?", f.MinDuration)
	}
	b.addTimeRange("ingested_at", f.From, f.To)
	b.addNotIn("root_name", f.ExcludeOperations)
	if minSpans > 0 {
		b.add("span_count >= ?", minSpans)
	}
	where := f.appendStructureWhere(b.where)
	return f.appendTraceExprWhere(where, b.args)
}

// scanTraceSummaryRows reads the summary page and closes rows. It returns the
// trace ids in result order and the rows keyed by trace id.
func scanTraceSummaryRows(rows *sql.Rows, limit int) ([]string, map[string]*TraceSummaryRow, error) {
	order := make([]string, 0, limit)
	byTrace := make(map[string]*TraceSummaryRow, limit)
	for rows.Next() {
		var tr TraceSummaryRow
		var hasErrorInt int
		var hasRoot, orphans sql.NullInt64
		if err := rows.Scan(&tr.TraceID, &tr.StartTimeUs, &tr.SpanCount, &hasErrorInt,
			&tr.RootName, &tr.RootService, &tr.RootDuration, &hasRoot, &orphans); err != nil {
			rows.Close()
			return nil, nil, err
		}
		tr.HasError = hasErrorInt == 1
		tr.HasRoot, tr.OrphanCount = structureFromColumns(hasRoot, orphans)
		row := tr
		order = append(order, tr.TraceID)
		byTrace[tr.TraceID] = &row
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return order, byTrace, nil
}

// attachPromptStats enriches the page with model and prompt count from
// prompt_records. A failing enrichment query leaves the rows without them.
func (r *Repository) attachPromptStats(ctx context.Context, order []string, byTrace map[string]*TraceSummaryRow) {
	placeholders, args := traceIDArgs(order)
	q := fmt.Sprintf(`SELECT trace_id, MIN(model), COUNT(*) FROM prompt_records WHERE trace_id IN (%s) GROUP BY trace_id`, placeholders)
	rows, err := r.reader(engine.FamilyPrompts).QueryContext(ctx, q, args...)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var tid, model string
		var cnt int
		if err := rows.Scan(&tid, &model, &cnt); err != nil {
			continue
		}
		if row := byTrace[tid]; row != nil {
			row.RootModel = model
			row.PromptCount = cnt
		}
	}
}

// attachSpanAvailability marks which rows of the page still have spans to show,
// in spans or in error_samples (the two tables the trace detail reads). A
// summary can outlive its spans, and its detail then answers 404; the flag lets
// clients say so instead of linking to it. A failing lookup marks every row
// available, so the list never hides a trace it could not check.
func (r *Repository) attachSpanAvailability(ctx context.Context, order []string, byTrace map[string]*TraceSummaryRow) {
	for _, row := range byTrace {
		row.SpansAvailable = true
	}
	placeholders, ids := traceIDArgs(order)
	q := fmt.Sprintf(`SELECT trace_id FROM spans WHERE trace_id IN (%[1]s)
		UNION SELECT trace_id FROM error_samples WHERE trace_id IN (%[1]s)`, placeholders)
	rows, err := r.db.QueryContext(ctx, q, append(ids, ids...)...)
	if err != nil {
		return
	}
	defer rows.Close()
	present := make(map[string]bool, len(order))
	for rows.Next() {
		var tid string
		if err := rows.Scan(&tid); err != nil {
			return
		}
		present[tid] = true
	}
	if rows.Err() != nil {
		return
	}
	for _, row := range byTrace {
		row.SpansAvailable = present[row.TraceID]
	}
}

// traceIDArgs returns an IN-list of placeholders and the matching arguments for
// trace ids. ids must not be empty.
func traceIDArgs(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, t := range ids {
		args[i] = t
	}
	return placeholderList(len(ids)), args
}

func (r *Repository) StreamSpans(f SpanFilter, fn func(Span) error) error {
	var where []string
	var args []any

	where, args = f.appendCommonWhere(where, args)

	q := "SELECT id, project_id, trace_id, span_id, COALESCE(parent_span_id,''), name, service, resource, kind, status, start_time_us, duration_us, attributes, events, ingested_at FROM spans"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY ingested_at DESC"

	limit := f.Limit
	if limit <= 0 {
		limit = 100000
	}
	q += fmt.Sprintf(" LIMIT %d", limit)

	ctx, cancel := r.queryContext()
	defer cancel()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var s Span
		if err := rows.Scan(
			&s.ID, &s.ProjectID, &s.TraceID, &s.SpanID, &s.ParentSpanID,
			&s.Name, &s.Service, &s.Resource, &s.Kind, &s.Status,
			&s.StartTimeUs, &s.DurationUs, &s.Attributes, &s.Events, &s.IngestedAt,
		); err != nil {
			return err
		}
		if err := fn(s); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *Repository) scanSpans(query string, args ...any) ([]Span, error) {
	ctx, cancel := r.queryContext()
	defer cancel()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Span
	for rows.Next() {
		s, err := scanSpan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// newestByErrorHalves says whether a newest-first page is read as two has_error
// halves (newestSummaryQuery). A filter that lists the window's trace ids first
// must run once, so it stays on the single query, and so does an attribute
// search, which runs oldest first.
func (f SpanFilter) newestByErrorHalves() bool {
	return f.ProjectID == 0 && f.Status == "" && f.AttrKey == "" &&
		(f.Expr == nil && f.Environment == "" || f.onlyProductionEnvironment())
}

// summaryOrder is newest first, or oldest first for an attribute search: the
// traces of one visit read in the order they happened.
func summaryOrder(f SpanFilter) string {
	if f.AttrKey != "" {
		return "start_time_us, trace_id"
	}
	return "ingested_at DESC"
}
