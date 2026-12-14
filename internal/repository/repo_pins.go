package repository

// pinnedTraceSQL is an EXISTS test that holds when the row of alias belongs to
// a pinned trace. The web UI pins a trace without naming its project, so the
// pin is stored with project_id 0 and protects the trace wherever it lives. A
// pin made with a project (the API accepts one) protects only that project's
// trace. Both lookups use the UNIQUE (project_id, trace_id) index.
func pinnedTraceSQL(alias string) string {
	return `EXISTS (SELECT 1 FROM pinned_traces p
		               WHERE p.project_id IN (` + alias + `.project_id, 0)
		                 AND p.trace_id = ` + alias + `.trace_id)`
}
