package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// PinnedTrace is a user-saved trace reference that exempts its logs from normal deletion.
type PinnedTrace struct {
	ProjectID int64
	TraceID   string
	Label     string
	PinnedAt  time.Time
}

func (r *Repository) PinTrace(ctx context.Context, projectID int64, traceID, label string) error {
	return r.execHigh(engine.FamilyCore, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx,
			`INSERT INTO pinned_traces (project_id, trace_id, label) VALUES (?, ?, ?)
			 ON CONFLICT(project_id, trace_id) DO UPDATE SET label = excluded.label`,
			projectID, traceID, label,
		)
		return err
	})
}

func (r *Repository) UnpinTrace(ctx context.Context, projectID int64, traceID string) error {
	return r.execHigh(engine.FamilyCore, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx,
			`DELETE FROM pinned_traces WHERE project_id = ? AND trace_id = ?`,
			projectID, traceID,
		)
		return err
	})
}

func (r *Repository) ListPinnedTraces(ctx context.Context, projectID int64) ([]PinnedTrace, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT project_id, trace_id, label, pinned_at FROM pinned_traces
		 WHERE project_id = ? ORDER BY pinned_at DESC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []PinnedTrace
	for rows.Next() {
		var p PinnedTrace
		if err := rows.Scan(&p.ProjectID, &p.TraceID, &p.Label, &p.PinnedAt); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// pinnedTraceIDsJSON returns the project's pinned trace ids as a JSON array.
func (r *Repository) pinnedTraceIDsJSON(ctx context.Context, projectID int64) (string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT trace_id FROM pinned_traces WHERE project_id = ?`, projectID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	b, err := json.Marshal(ids)
	return string(b), err
}
