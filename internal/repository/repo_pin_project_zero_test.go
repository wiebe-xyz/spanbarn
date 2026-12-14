package repository

import (
	"context"
	"testing"
	"time"
)

// The web UI pins a trace without a project, so the row is stored with
// project_id 0. Retention then asks for a pin of the trace's own project and
// finds none. Each case pins an old trace the way the UI does and expects
// the project cap to leave it alone.
func TestUIPinOfProjectZeroSurvivesProjectEviction(t *testing.T) {
	repo := setupTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-10 * time.Hour)

	insertTraceAt(t, repo, "uipin", "ok", old)
	insertTraceAt(t, repo, "plain", "ok", old)
	if err := repo.PinTrace(ctx, 0, "uipin", "pinned in the UI"); err != nil {
		t.Fatalf("pin: %v", err)
	}

	if _, err := repo.EvictProjectTracesOlderThan(ctx, 1, now.Add(-5*time.Hour)); err != nil {
		t.Fatalf("evict: %v", err)
	}
	got := summaryTraceIDs(t, repo)
	if !got["uipin"] {
		t.Errorf("a trace pinned in the UI was evicted by the project cap")
	}
	if got["plain"] {
		t.Errorf("an unpinned old trace should have been evicted")
	}
}

// A pin stored for project 0 protects the logs of its trace in every
// project, and a pin of another project protects nothing here.
func TestPinnedTraceSQLMatchesProjectZeroAndOwnProject(t *testing.T) {
	repo := setupTestDB(t)
	ctx := context.Background()
	insertProjectLogs(t, repo, 1, "ui-pin", 1)
	insertProjectLogs(t, repo, 1, "own-pin", 1)
	insertProjectLogs(t, repo, 1, "foreign-pin", 1)
	insertProjectLogs(t, repo, 1, "no-pin", 1)
	for _, p := range []struct {
		project int64
		trace   string
	}{{0, "ui-pin"}, {1, "own-pin"}, {2, "foreign-pin"}} {
		if err := repo.PinTrace(ctx, p.project, p.trace, "keep"); err != nil {
			t.Fatalf("pin %s: %v", p.trace, err)
		}
	}

	protected := func(query string) map[string]bool {
		t.Helper()
		rows, err := repo.db.Query(query)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		defer rows.Close()
		got := map[string]bool{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			got[id] = true
		}
		return got
	}
	want := map[string]bool{"ui-pin": true, "own-pin": true}
	for name, q := range map[string]string{
		"pinnedTraceSQL":   `SELECT trace_id FROM logs WHERE ` + pinnedTraceSQL("logs"),
		"logProtectedSQL":  `SELECT trace_id FROM logs WHERE ` + logProtectedSQL("logs", "'9999-01-01'"),
		"projectLogVictim": `SELECT trace_id FROM logs l WHERE l.project_id = 1 AND NOT ` + pinnedTraceSQL("l"),
	} {
		got := protected(q)
		if name == "projectLogVictim" {
			if len(got) != 2 || !got["foreign-pin"] || !got["no-pin"] {
				t.Errorf("%s = %v, want foreign-pin and no-pin", name, got)
			}
			continue
		}
		if len(got) != len(want) || !got["ui-pin"] || !got["own-pin"] {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
}
