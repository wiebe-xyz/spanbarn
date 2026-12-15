package service

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A dashboard read that runs out of time during a disk stall (SPA-83, #731) is a
// WARN. A read that fails for any other reason stays an ERROR.
func TestDashboardReadFailuresLogAtTheLevelOfTheirCause(t *testing.T) {
	from, to := dashboardRange()
	q := DashboardQuery{ProjectID: 1, From: from, To: to}

	reads := map[string]func(*QueryService, context.Context) error{
		"percentiles": func(s *QueryService, ctx context.Context) error {
			_, err := s.GetDashboardPercentiles(ctx, q, "service")
			return err
		},
		"counts": func(s *QueryService, ctx context.Context) error {
			_, err := s.GetDashboardCounts(ctx, q, "service", false)
			return err
		},
		"heatmap": func(s *QueryService, ctx context.Context) error {
			_, err := s.GetDashboardHeatmap(ctx, q, false)
			return err
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			repo := setupTestRepo(t)
			seedDashboardSpans(t, repo)
			var logs bytes.Buffer
			svc := NewQueryService(repo, slog.New(slog.NewTextHandler(&logs, nil)), nil)

			expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel()
			if err := read(svc, expired); err == nil {
				t.Fatal("a read past its deadline returned no error")
			}
			if strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "level=WARN") {
				t.Errorf("deadline: want one WARN and no ERROR, got:\n%s", logs.String())
			}

			logs.Reset()
			_ = repo.DB().Close()
			if err := read(svc, context.Background()); err == nil {
				t.Fatal("a read on a closed database returned no error")
			}
			if !strings.Contains(logs.String(), "level=ERROR") {
				t.Errorf("closed database: want an ERROR, got:\n%s", logs.String())
			}
		})
	}
}
