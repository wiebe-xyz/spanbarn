package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// MaxAttrIndexKeys is how many attribute keys one project may index. Every
// key adds one random-leaf insert per trace to the flush, which already costs
// 7 to 9 ms a row in production (#775).
const MaxAttrIndexKeys = 3

// ErrAttrNotIndexed answers a search on an attribute key the project does not
// index. The search never falls back to reading spans: that scan is what the
// index exists to avoid.
var ErrAttrNotIndexed = errors.New("attribute key is not indexed for this project")

// attrIndexKeys is the allow-list: project id to the keys indexed for it.
type attrIndexKeys map[int64][]string

// attrKeyStore holds the allow-list. Repository copies (WithReads,
// WithQueryTimeout) share one store, so a list set on the original reaches
// the writer's workers.
type attrKeyStore struct{ keys atomic.Pointer[attrIndexKeys] }

func (r *Repository) loadAttrKeys() attrIndexKeys {
	if r.attrKeys == nil {
		return nil
	}
	if m := r.attrKeys.keys.Load(); m != nil {
		return *m
	}
	return nil
}

// SetSpanAttrIndexKeys sets the allow-list. A project with no entry indexes
// nothing and pays nothing. At most MaxAttrIndexKeys keys per project count.
func (r *Repository) SetSpanAttrIndexKeys(keys map[int64][]string) {
	out := make(attrIndexKeys, len(keys))
	for pid, ks := range keys {
		if len(ks) > MaxAttrIndexKeys {
			ks = ks[:MaxAttrIndexKeys]
		}
		if len(ks) > 0 {
			out[pid] = append([]string(nil), ks...)
		}
	}
	if r.attrKeys == nil {
		r.attrKeys = &attrKeyStore{}
	}
	r.attrKeys.keys.Store(&out)
}

// SpanAttrIndexKeys returns the keys indexed for a project.
func (r *Repository) SpanAttrIndexKeys(projectID int64) []string {
	return r.loadAttrKeys()[projectID]
}

// insertAttrIndexTx writes the index rows of the traces in spans, in the
// transaction that stores them. Spans of projects without keys cost one map
// lookup. One row per (key, value, trace) however many spans carry it.
func (r *Repository) insertAttrIndexTx(ctx context.Context, tx *sql.Tx, spans []Span) error {
	keys := r.loadAttrKeys()
	if len(keys) == 0 {
		return nil
	}
	rows := attrIndexRows(keys, spans)
	if len(rows) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO span_attr_index
		(project_id, attr_key, attr_value, trace_id, start_time_us, environment) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, row := range rows {
		if _, err := stmt.ExecContext(ctx, row.project, row.key, row.value, row.trace, row.startUs, row.env); err != nil {
			return err
		}
	}
	return nil
}

type attrIndexRow struct {
	project    int64
	key, value string
	trace, env string
	startUs    int64
}

// attrIndexRows lists the rows to write for spans: the allow-listed keys of
// each span's project, one row per distinct (project, key, value, trace), the
// earliest start of its spans and the environment of the first span.
func attrIndexRows(keys attrIndexKeys, spans []Span) []attrIndexRow {
	var rows []attrIndexRow
	at := map[[4]string]int{}
	for _, s := range spans {
		ks := keys[s.ProjectID]
		if len(ks) == 0 || s.Attributes == "" {
			continue
		}
		var attrs map[string]any
		if json.Unmarshal([]byte(s.Attributes), &attrs) != nil {
			continue
		}
		env, _ := attrs[filter.EnvironmentKey].(string)
		for _, k := range ks {
			v, ok := attrs[k]
			if !ok || v == nil {
				continue
			}
			val := fmt.Sprint(v)
			id := [4]string{fmt.Sprint(s.ProjectID), k, val, s.TraceID}
			if i, seen := at[id]; seen {
				rows[i].startUs = min(rows[i].startUs, s.StartTimeUs)
				continue
			}
			at[id] = len(rows)
			rows = append(rows, attrIndexRow{s.ProjectID, k, val, s.TraceID, env, s.StartTimeUs})
		}
	}
	return rows
}

// attrIndexBatches caps the rows one trim job deletes.
const attrIndexTrimBatches = 50

// DeleteSpanAttrIndexOlderThan drops index rows of traces that started before
// cutoff, in batches of retentionDeleteBatch by the time index.
func (r *Repository) DeleteSpanAttrIndexOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	var total int64
	for i := 0; i < attrIndexTrimBatches; i++ {
		n, err := r.execLowRows(engine.FamilySpans, func(db *sql.DB) (int64, error) {
			res, err := db.ExecContext(ctx, `DELETE FROM span_attr_index
				WHERE (project_id, attr_key, attr_value, trace_id) IN (
					SELECT project_id, attr_key, attr_value, trace_id
					FROM span_attr_index INDEXED BY idx_span_attr_index_time
					WHERE start_time_us < ? LIMIT ?)`, cutoff.UnixMicro(), retentionDeleteBatch)
			if err != nil {
				return 0, err
			}
			return res.RowsAffected()
		})
		total += n
		if err != nil || n < retentionDeleteBatch {
			return total, err
		}
	}
	return total, nil
}

// attrIndexWhere restricts a trace summary read to the traces the index lists
// for one attribute value. The key must be on the project's allow-list.
func (r *Repository) attrIndexWhere(f SpanFilter, where []string, args []any) ([]string, []any, error) {
	if f.AttrKey == "" {
		return where, args, nil
	}
	if f.ProjectID == 0 {
		return nil, nil, fmt.Errorf("%w: a project is required", filter.ErrInvalid)
	}
	listed := false
	for _, k := range r.SpanAttrIndexKeys(f.ProjectID) {
		listed = listed || k == f.AttrKey
	}
	if !listed {
		return nil, nil, ErrAttrNotIndexed
	}
	sub := []string{"project_id = ?", "attr_key = ?", "attr_value = ?"}
	subArgs := []any{f.ProjectID, f.AttrKey, f.AttrValue}
	if !f.From.IsZero() {
		sub = append(sub, "start_time_us >= ?")
		subArgs = append(subArgs, f.From.UnixMicro())
	}
	if !f.To.IsZero() {
		sub = append(sub, "start_time_us <= ?")
		subArgs = append(subArgs, f.To.UnixMicro())
	}
	switch env := f.AttrEnvironment; env {
	case "", "all":
	case filter.ProductionEnvironment:
		sub = append(sub, "(environment = '' OR environment = ?)")
		subArgs = append(subArgs, env)
	default:
		sub = append(sub, "environment = ?")
		subArgs = append(subArgs, env)
	}
	where = append(where, "trace_id IN (SELECT trace_id FROM span_attr_index WHERE "+strings.Join(sub, " AND ")+")")
	return where, append(args, subArgs...), nil
}
