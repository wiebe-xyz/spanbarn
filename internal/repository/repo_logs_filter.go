package repository

import "strings"

// logWhere builds the WHERE condition and its arguments for a LogFilter. The
// log list, its total and the volume histogram all call it, so the histogram
// counts the rows the list shows for the same filter.
func logWhere(f LogFilter) (string, []any, error) {
	where := []string{"project_id = ?", "ingested_at >= ?", "ingested_at <= ?"}
	args := []any{f.ProjectID, f.From, f.To}

	if f.TraceID != "" {
		where = append(where, "trace_id = ?")
		args = append(args, f.TraceID)
	}
	if f.SpanID != "" {
		where = append(where, "span_id = ?")
		args = append(args, f.SpanID)
	}
	if f.MinSeverity > 0 {
		where = append(where, "severity_number >= ?")
		args = append(args, f.MinSeverity)
	}
	if f.Service != "" {
		where = append(where, `JSON_EXTRACT(attributes, '$."service.name"') = ?`)
		args = append(args, f.Service)
	}
	if f.Search != "" {
		where = append(where, "body LIKE ?")
		args = append(args, "%"+f.Search+"%")
	}

	where, args, err := appendAttrFilters(where, args, f.Attributes)
	if err != nil {
		return "", nil, err
	}
	return strings.Join(where, " AND "), args, nil
}
