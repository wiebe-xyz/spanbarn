package tracebuffer

import (
	"fmt"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/spanledger"
)

func floodSpan(trace string, i int) model.SpanRecord {
	return model.SpanRecord{ProjectID: 7, TraceID: trace, SpanID: fmt.Sprintf("s%d", i), ParentSpanID: "r", Name: "db.query", Status: "OK"}
}

// One trace that sends far more spans than the cap must not fill the buffer:
// its excess is dropped and counted, and other traces still get in.
func TestOneHugeTraceCannotFillTheBuffer(t *testing.T) {
	tb := NewTraceBufferWithRules(time.Hour, 1000, RescueRules{}, NewStaticRatioLookup(1), testLogger())
	defer tb.Close(time.Now())
	tb.SetMaxTraceSpans(100)
	tally := spanledger.New()
	tb.SetLedger(tally)

	for i := 0; i < 5000; i++ {
		tb.Add(floodSpan("huge", i))
	}
	for i := 0; i < 50; i++ {
		tb.Add(floodSpan(fmt.Sprintf("small-%d", i), 0))
	}

	st := tb.Stats()
	if st.BufferedSpans != 150 {
		t.Errorf("buffered %d spans, want 150 (100 of the huge trace + 50 others)", st.BufferedSpans)
	}
	if st.TraceCappedSpans != 4900 {
		t.Errorf("capped %d spans, want 4900", st.TraceCappedSpans)
	}
	if st.RefusedSpans != 0 || st.EvictedKeptSpans != 0 {
		t.Errorf("other traces lost spans: refused %d, evicted kept %d", st.RefusedSpans, st.EvictedKeptSpans)
	}
	var sum ledgerSum
	sum.take(tally)
	if sum.Accepted != 5050 || sum.LostInBuffer != 4900 {
		t.Errorf("ledger accepted %d lost %d, want 5050 and 4900", sum.Accepted, sum.LostInBuffer)
	}
}

// The root and an error span of a capped trace still get in, so the trace keeps
// its operation and its error status; the allowance stops at twice the cap.
func TestCappedTraceKeepsItsRootAndErrors(t *testing.T) {
	tb := NewTraceBufferWithRules(time.Hour, 0, RescueRules{}, NewStaticRatioLookup(1), testLogger())
	defer tb.Close(time.Now())
	tb.SetMaxTraceSpans(10)

	for i := 0; i < 10; i++ {
		tb.Add(floodSpan("t", i))
	}
	tb.Add(floodSpan("t", 10)) // dropped
	root := floodSpan("t", 11)
	root.ParentSpanID = ""
	tb.Add(root)
	bad := floodSpan("t", 12)
	bad.Status = "error"
	tb.Add(bad)
	if got := tb.Stats().BufferedSpans; got != 12 {
		t.Errorf("buffered %d, want 12 (10 + root + error)", got)
	}
	for i := 0; i < 50; i++ {
		e := floodSpan("t", 100+i)
		e.Status = "error"
		tb.Add(e)
	}
	if got := tb.Stats().BufferedSpans; got != 20 {
		t.Errorf("buffered %d, want 20 (twice the cap is the ceiling)", got)
	}
}

func TestZeroTraceCapDisablesIt(t *testing.T) {
	tb := NewTraceBufferWithRules(time.Hour, 0, RescueRules{}, NewStaticRatioLookup(1), testLogger())
	defer tb.Close(time.Now())
	tb.SetMaxTraceSpans(0)
	for i := 0; i < 300; i++ {
		tb.Add(floodSpan("t", i))
	}
	if got := tb.Stats().BufferedSpans; got != 300 {
		t.Errorf("buffered %d, want 300", got)
	}
}
