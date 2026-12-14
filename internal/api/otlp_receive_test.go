package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestOTLPSignalsRefuseTheSameWay pins the receive steps the three OTLP/HTTP
// signals share (method, content encoding, body decoding). They run through one
// helper, so a request every signal must refuse gets the same status on each.
func TestOTLPSignalsRefuseTheSameWay(t *testing.T) {
	signals := []struct {
		path  string
		setup func(t *testing.T) *httptest.Server
	}{
		{"/v1/traces", func(t *testing.T) *httptest.Server { ts, _ := setupOTLPTestServer(t); return ts }},
		{"/v1/metrics", func(t *testing.T) *httptest.Server { ts, _ := setupMetricsTestServer(t); return ts }},
		{"/v1/logs", func(t *testing.T) *httptest.Server { ts, _ := setupLogsTestServer(t); return ts }},
	}
	cases := []struct {
		name        string
		contentType string
		encoding    string
		body        string
		want        int
	}{
		{"unsupported encoding", "application/x-protobuf", "br", "", http.StatusUnsupportedMediaType},
		{"gzip header on a plain body", "application/x-protobuf", "gzip", "plain", http.StatusBadRequest},
		{"body that is not protobuf", "application/x-protobuf", "", "\xff\xff\xff\xff", http.StatusBadRequest},
		{"body that is not JSON", "application/json", "", "{not json", http.StatusBadRequest},
	}
	for _, sig := range signals {
		for _, tc := range cases {
			t.Run(sig.path+" "+tc.name, func(t *testing.T) {
				ts := sig.setup(t)
				requireStatus(t, postOTLP(t, ts, sig.path, tc.contentType, tc.encoding, []byte(tc.body)), tc.want)
			})
		}
	}
}
