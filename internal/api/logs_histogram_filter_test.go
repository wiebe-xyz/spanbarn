package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

// The log list and the volume histogram read one filter, so the same query
// string gives the same count from both.
func TestLogsHistogramCountsWhatTheListShows(t *testing.T) {
	srv, sm, repo := setupLogsQueryServer(t)
	now := time.Now().UTC()
	mk := func(trace, span, pod string) model.LogRecord {
		return model.LogRecord{
			ProjectID: 1, TraceID: trace, SpanID: span, Body: "line", SeverityNumber: 9,
			TimeUnixNano: uint64(now.UnixNano()), Attributes: []byte(`{"pod":"` + pod + `"}`),
		}
	}
	insertTestLogs(t, repo, []model.LogRecord{
		mk("t1", "s1", "a"), mk("t1", "s1", "b"), mk("t1", "s2", "a"), mk("t2", "s3", "a"),
	})

	get := func(path string, q url.Values) (int, []byte) {
		req := httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), nil)
		req.AddCookie(sessionCookie(t, sm))
		rr := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rr, req)
		return rr.Code, rr.Body.Bytes()
	}
	base := func() url.Values {
		return url.Values{
			"project_id": {"1"},
			"from":       {now.Add(-time.Hour).Format(time.RFC3339)},
			"to":         {now.Add(time.Hour).Format(time.RFC3339)},
		}
	}
	with := func(kv ...string) url.Values {
		q := base()
		for i := 0; i < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		return q
	}

	for _, tc := range []struct {
		name string
		q    url.Values
		want int
	}{
		{"none", base(), 4},
		{"trace", with("trace_id", "t1"), 3},
		{"span", with("span_id", "s1"), 2},
		{"label", with("label[pod]", "a"), 3},
		{"span and label", with("span_id", "s1", "label[pod]", "b"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, body := get("/api/v1/logs", tc.q)
			var list struct {
				Total int `json:"total"`
			}
			if code != http.StatusOK || json.Unmarshal(body, &list) != nil {
				t.Fatalf("list: %d %s", code, body)
			}
			code, body = get("/api/v1/logs/histogram", tc.q)
			var hist struct {
				Buckets []struct {
					Count int `json:"count"`
				} `json:"buckets"`
			}
			if code != http.StatusOK || json.Unmarshal(body, &hist) != nil {
				t.Fatalf("histogram: %d %s", code, body)
			}
			var sum int
			for _, b := range hist.Buckets {
				sum += b.Count
			}
			if list.Total != tc.want || sum != list.Total {
				t.Errorf("list total %d, histogram %d, want both %d", list.Total, sum, tc.want)
			}
		})
	}

	if code, _ := get("/api/v1/logs/histogram", with("label[bad key]", "x")); code != http.StatusBadRequest {
		t.Errorf("histogram with an invalid label key: status %d, want 400", code)
	}
}
