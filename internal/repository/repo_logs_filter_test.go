package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

// TestLogHistogramCountsWhatTheListShows runs one set of filters through the
// list and the histogram and expects the histogram buckets to add up to the
// list's total. The span id and label filters used to be read by the list only.
func TestLogHistogramCountsWhatTheListShows(t *testing.T) {
	repo := setupTestDB(t)
	ctx := context.Background()

	rec := func(trace, span, body string, sev int32, attrs map[string]string) model.LogRecord {
		raw, _ := json.Marshal(attrs)
		return model.LogRecord{
			ProjectID: 1, TraceID: trace, SpanID: span, SeverityNumber: sev, SeverityText: "X",
			TimeUnixNano: uint64(time.Now().UnixNano()), ObservedTimeUnixNano: uint64(time.Now().UnixNano()),
			Body: body, Attributes: raw,
		}
	}
	if err := repo.InsertLogs(ctx, []model.LogRecord{
		rec("t1", "s1", "alpha", 9, map[string]string{"service.name": "web", "pod": "a"}),
		rec("t1", "s1", "alpha again", 17, map[string]string{"service.name": "web", "pod": "b"}),
		rec("t1", "s2", "beta", 9, map[string]string{"service.name": "web", "pod": "a"}),
		rec("t2", "s3", "alpha", 13, map[string]string{"service.name": "api", "pod": "a"}),
		rec("", "", "orphan", 9, map[string]string{"service.name": "api"}),
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	base := LogFilter{ProjectID: 1, From: now.Add(-time.Hour), To: now.Add(time.Hour)}
	with := func(edit func(*LogFilter)) LogFilter {
		f := base
		edit(&f)
		return f
	}
	cases := []struct {
		name string
		f    LogFilter
		want int
	}{
		{"none", base, 5},
		{"trace", with(func(f *LogFilter) { f.TraceID = "t1" }), 3},
		{"span", with(func(f *LogFilter) { f.SpanID = "s1" }), 2},
		{"label", with(func(f *LogFilter) { f.Attributes = map[string]string{"pod": "a"} }), 3},
		{"span and label", with(func(f *LogFilter) { f.SpanID = "s1"; f.Attributes = map[string]string{"pod": "b"} }), 1},
		{"severity", with(func(f *LogFilter) { f.MinSeverity = 13 }), 2},
		{"service", with(func(f *LogFilter) { f.Service = "api" }), 2},
		{"search", with(func(f *LogFilter) { f.Search = "alpha" }), 3},
		{"all", with(func(f *LogFilter) {
			f.TraceID, f.SpanID, f.MinSeverity, f.Service, f.Search = "t1", "s1", 9, "web", "alpha"
			f.Attributes = map[string]string{"pod": "a"}
		}), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, total, err := repo.QueryLogs(ctx, tc.f)
			if err != nil {
				t.Fatalf("QueryLogs: %v", err)
			}
			buckets, err := repo.LogHistogram(ctx, tc.f, 60)
			if err != nil {
				t.Fatalf("LogHistogram: %v", err)
			}
			var sum int
			for _, b := range buckets {
				sum += b.Count
			}
			if total != tc.want {
				t.Errorf("list total = %d, want %d", total, tc.want)
			}
			if sum != total {
				t.Errorf("histogram counts %d rows, the list shows %d", sum, total)
			}
		})
	}

	bad := base
	bad.Attributes = map[string]string{"a'b": "1"}
	if _, err := repo.LogHistogram(ctx, bad, 60); err == nil {
		t.Error("histogram accepted an invalid label key")
	}
}
