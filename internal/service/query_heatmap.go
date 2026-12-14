package service

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

const (
	defaultHeatmapMaxSpans        = 20000
	hardHeatmapMaxSpans           = 100000
	defaultHeatmapTimeBuckets     = 60
	hardHeatmapTimeBuckets        = 200
	defaultHeatmapDurationBuckets = 30
	hardHeatmapDurationBuckets    = 100
)

func (q HeatmapQuery) validate() error {
	return AttributeQuery{ProjectID: q.ProjectID, From: q.From, To: q.To}.validate()
}

// Heatmap counts the spans of a filtered selection per time bucket and
// log-scale duration bucket. The scan reads at most MaxSpans spans, newest
// first, and the result says when that cap cut it short.
func (s *QueryService) Heatmap(ctx context.Context, q HeatmapQuery) (*HeatmapResult, error) {
	if err := q.validate(); err != nil {
		return nil, err
	}
	if err := q.Filter.Validate(); err != nil {
		return nil, err
	}
	ctx, span := tracer.Start(ctx, "query.heatmap")
	defer span.End()

	w := repository.HeatmapWindow{
		ProjectID:       q.ProjectID,
		From:            q.From.UTC(),
		To:              q.To.UTC(),
		Expr:            q.Filter,
		MaxSpans:        clampDefault(q.MaxSpans, defaultHeatmapMaxSpans, hardHeatmapMaxSpans),
		TimeBuckets:     clampDefault(q.TimeBuckets, defaultHeatmapTimeBuckets, hardHeatmapTimeBuckets),
		DurationBuckets: clampDefault(q.DurationBuckets, defaultHeatmapDurationBuckets, hardHeatmapDurationBuckets),
	}
	span.SetAttributes(attribute.Int64("project_id", q.ProjectID), attribute.Int("max_spans", w.MaxSpans))
	scan, err := s.attrs.ScanHeatmap(ctx, w)
	if err != nil {
		return nil, err
	}
	cells := make([]HeatmapCell, len(scan.Cells))
	for i, c := range scan.Cells {
		cells[i] = HeatmapCell{Time: c.Time, Duration: c.Duration, Count: c.Count}
	}
	edges := scan.DurationEdgesUs
	if edges == nil {
		edges = []int64{}
	}
	return &HeatmapResult{
		From:            w.From,
		To:              w.To,
		TimeBuckets:     w.TimeBuckets,
		DurationBuckets: w.DurationBuckets,
		BucketMicros:    scan.BucketMicros,
		DurationEdgesUs: edges,
		Cells:           cells,
		Scanned:         scan.Scanned,
		Capped:          scan.Scanned >= int64(w.MaxSpans),
		MaxSpans:        w.MaxSpans,
	}, nil
}

// HeatmapQuery scopes a duration heatmap. ProjectID, From and To are required
// and the range is limited like the attribute queries. A nil Filter reads every
// span of the project in the range.
type HeatmapQuery struct {
	ProjectID int64
	From, To  time.Time
	Filter    *filter.Expr
	// TimeBuckets and DurationBuckets size the grid. 0 takes the default.
	TimeBuckets     int
	DurationBuckets int
	// MaxSpans is the row cap on spans read, newest first. 0 takes the default.
	MaxSpans int
}

// HeatmapCell is the span count of one grid cell. Empty cells are left out.
type HeatmapCell struct {
	Time     int   `json:"time"`
	Duration int   `json:"duration"`
	Count    int64 `json:"count"`
}

// HeatmapResult is the duration distribution of a span set over time.
type HeatmapResult struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// TimeBuckets and DurationBuckets are the grid size. Time bucket i starts at
	// From + i*BucketMicros, on the span start time.
	TimeBuckets     int   `json:"timeBuckets"`
	DurationBuckets int   `json:"durationBuckets"`
	BucketMicros    int64 `json:"bucketMicros"`
	// DurationEdgesUs holds DurationBuckets+1 ascending log-scale edges in
	// microseconds. It is empty when no span matched.
	DurationEdgesUs []int64       `json:"durationEdgesUs"`
	Cells           []HeatmapCell `json:"cells"`
	Scanned         int64         `json:"scanned"`
	// Capped is true when the scan stopped at MaxSpans, so older spans of the
	// range are missing from the grid.
	Capped   bool `json:"capped"`
	MaxSpans int  `json:"maxSpans"`
}
