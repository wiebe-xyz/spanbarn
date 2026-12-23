package tracebuffer

import (
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

// DefaultMaxTraceSpans bounds how many spans one trace may hold in the buffer.
// The buffer cap (DefaultMaxBufferedSpans) is shared by every trace, so one
// trace of tens of thousands of spans filled it, evicted the other traces and
// refused new ones for as long as it kept sending. Capping the trace costs that
// one trace its excess spans and leaves the rest of the buffer to everyone
// else. Tune with SPANBARN_TRACE_BUFFER_MAX_TRACE_SPANS; 0 disables the cap.
const DefaultMaxTraceSpans = 5_000

// SetMaxTraceSpans sets the per-trace span cap. 0 or less disables it. Call it
// before traffic arrives.
func (tb *TraceBuffer) SetMaxTraceSpans(n int) {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if n < 0 {
		n = 0
	}
	tb.maxTraceSpans = n
}

// overTraceCap reports whether rec must be dropped because its trace already
// holds the per-trace cap, and accounts for the drop. A root span and an error
// span still get in up to twice the cap, so a flooded trace keeps its root
// operation and the status that makes it an error trace. tr is nil for a trace
// the buffer has not seen. Caller holds the lock.
func (tb *TraceBuffer) overTraceCap(tr *bufferedTrace, rec model.SpanRecord) bool {
	if tb.maxTraceSpans <= 0 || tr == nil || len(tr.spans) < tb.maxTraceSpans {
		return false
	}
	if (rec.ParentSpanID == "" || isErrorStatus(rec.Status)) && len(tr.spans) < 2*tb.maxTraceSpans {
		return false
	}
	tb.traceCapped++
	tb.ledger.Add(spanledger.LostInBuffer, rec.ProjectID, rec.StartTimeUs, rec.Attributes, 1)
	if !tr.capLogged {
		tr.capLogged = true
		tb.logger.Warn("trace over its span cap, extra spans dropped",
			"project_id", rec.ProjectID,
			"trace_id", rec.TraceID,
			"max_trace_spans", tb.maxTraceSpans,
			"setting", "SPANBARN_TRACE_BUFFER_MAX_TRACE_SPANS")
	}
	return true
}
