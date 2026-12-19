package api_test

import (
	"net/http"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/wiebe-xyz/spanbarn/internal/model"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// An export that meets a nearly full ingest queue gets 503 with Retry-After, so
// the exporter keeps the batch. It used to get 200 and lose the spans (#769).
func TestOTLPRefusesWithRetryAfterWhenTheQueueIsNearlyFull(t *testing.T) {
	ts, q := setupOTLPTestServer(t)
	body, err := proto.Marshal(buildOTLPRequest("svc", "GET /a", tracepb.Span_SPAN_KIND_SERVER, nil, 1700000000000000, 1700000005000000))
	if err != nil {
		t.Fatal(err)
	}

	resp := postOTLP(t, ts, "/v1/traces", "application/x-protobuf", "", body)
	requireStatus(t, resp, http.StatusOK)

	for q.Len()*100 < q.Capacity()*80 {
		q.Enqueue(model.SpanRecord{TraceID: "fill"})
	}
	before := q.Len()
	resp = postOTLP(t, ts, "/v1/traces", "application/x-protobuf", "", body)
	requireStatus(t, resp, http.StatusServiceUnavailable)
	if got := resp.Header.Get("Retry-After"); got == "" {
		t.Error("503 carries no Retry-After, so the exporter has no wait to honour")
	}
	if q.Len() != before {
		t.Errorf("a refused export queued %d spans, want 0", q.Len()-before)
	}

	q.Drain()
	resp = postOTLP(t, ts, "/v1/traces", "application/x-protobuf", "", body)
	requireStatus(t, resp, http.StatusOK)
}
