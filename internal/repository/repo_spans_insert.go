package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

func (r *Repository) InsertSpans(spans []Span) error {
	return r.InsertSpansContext(context.Background(), spans)
}

func (r *Repository) InsertSpansContext(ctx context.Context, spans []Span) error {
	if len(spans) == 0 {
		return nil
	}
	// Writing spans must not emit spans. See WithoutSpanTracing.
	ctx = engine.WithoutSpanTracing(ctx)
	return r.execLow(engine.FamilySpans, func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		stmt, err := tx.PrepareContext(ctx, `INSERT INTO spans
			(project_id, trace_id, span_id, parent_span_id, name, service, resource, kind, status, start_time_us, duration_us, attributes, events, expires_at, durable, sample_weight)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, s := range spans {
			var parentID *string
			if s.ParentSpanID != "" {
				parentID = &s.ParentSpanID
			}
			if _, err := stmt.ExecContext(ctx,
				s.ProjectID, s.TraceID, s.SpanID, parentID,
				s.Name, s.Service, s.Resource, s.Kind, s.Status,
				s.StartTimeUs, s.DurationUs, s.Attributes, s.Events, s.ExpiresAt, s.Durable, sampleWeightArg(s.SampleWeight),
			); err != nil {
				return err
			}
		}

		// Maintain trace_summaries in the same tx (staging-disabled path; the
		// staging flush does the same for the normal path).
		if sums := buildTraceSummaries(spans, time.Now().UTC()); len(sums) > 0 {
			if err := upsertTraceSummariesTx(ctx, tx, sums); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}
