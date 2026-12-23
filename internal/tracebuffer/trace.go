package tracebuffer

import "github.com/wiebe-xyz/spanbarn/internal/model"

// relabel recomputes a trace's eviction hint now that its root operation is
// known. A trace can only gain protection here or lose it; nextVictim re-checks
// the flag, so a stale sacrificeQ entry is harmless. Caller holds the lock.
func (tb *TraceBuffer) relabel(tr *bufferedTrace) {
	was := tr.sacrificial
	tr.sacrificial = !tb.sampledIn(tr.projectID, tr.rootOp, tr.id)
	if tr.sacrificial && !was {
		tb.sacrificeQ = append(tb.sacrificeQ, tr.id)
	}
}

// newTrace registers a new buffered trace and queues it for eviction. Caller
// holds the lock.
func (tb *TraceBuffer) newTrace(rec model.SpanRecord) *bufferedTrace {
	// The root operation is only known if this first span happens to be the
	// root; otherwise the lookup falls back to the project/global ratio. That
	// is fine — this decision only orders eviction, it never decides whether a
	// trace is stored. keep() re-decides authoritatively at flush time.
	op := ""
	if rec.ParentSpanID == "" {
		op = rec.Name
	}
	tb.seq++
	tr := &bufferedTrace{
		id:          rec.TraceID,
		seq:         tb.seq,
		rootOp:      op,
		projectID:   rec.ProjectID,
		firstSeen:   tb.now(),
		sacrificial: !tb.sampledIn(rec.ProjectID, op, rec.TraceID),
	}
	tb.traces[rec.TraceID] = tr
	tb.anyQ = append(tb.anyQ, rec.TraceID)
	if tr.sacrificial {
		tb.sacrificeQ = append(tb.sacrificeQ, rec.TraceID)
	}
	return tr
}
