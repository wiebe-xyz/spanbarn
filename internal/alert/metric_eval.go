package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/metrics"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// metricFlushSlack covers the time between a rollup bucket closing and its row
// being readable: the 30s flush tick and the queue in front of the writer.
const metricFlushSlack = 5 * time.Minute

// metricRowCap bounds one rollup read. Rows come newest first under it, so a
// metric with very many series loses its oldest buckets.
const metricRowCap = 50000

// evaluateMetricAlert checks a metric_threshold alert against the rollup table.
// The matching series become one value per bucket. The alert fires when the
// newest bucket is over the threshold, or with ForMinutes when every bucket of
// that stretch is, and again after each cooldown for as long as that holds.
func (e *Evaluator) evaluateMetricAlert(ctx context.Context, a repository.Alert, now time.Time) error {
	ctx, span := alertTracer.Start(ctx, "alert.evaluate_metric")
	defer span.End()

	if a.MetricName == "" {
		return fmt.Errorf("metric_threshold alert %d has no metric name", a.ID)
	}

	width := e.aggInterval
	need := bucketsFor(a.ForMinutes, width)
	// A bucket is written after it closes, so the newest readable one started up
	// to two widths plus the slack ago. Older data says nothing about now.
	freshFrom := now.Add(-(2*width + metricFlushSlack))
	// Read the needed buckets and the one before them, which rates difference
	// against, and at least an hour for series that report less often.
	from := freshFrom.Add(-time.Duration(need) * width)
	if hour := now.Add(-minLookback); hour.Before(from) {
		from = hour
	}

	rows, err := e.repo.QueryMetricRollups(ctx, repository.MetricRollupFilter{
		ProjectID:  a.ProjectID,
		Name:       a.MetricName,
		From:       from,
		To:         now,
		Attributes: parseLabelFilters(a.LabelFilters),
		// An alert with an environment reads that environment only. Without
		// it a staging alert fired on production series (2026-12-22, #773).
		Environment: a.Environment,
		Limit:       metricRowCap,
	})
	if err != nil {
		return fmt.Errorf("query metric rollups: %w", err)
	}
	if len(rows) == 0 {
		return nil // no data yet
	}

	metricType := rows[0].Type
	derived := metrics.Derive(metricType, mergeRollupsByBucket(rows))
	render := metrics.RenderFor(metricType)
	values := make([]float64, len(derived))
	for i, d := range derived {
		values[i] = metricScalar(a.MetricAgg, render, d)
	}

	if !overFor(derived, values, need, width, a.Threshold, freshFrom) {
		return nil
	}
	return e.fire(ctx, span, a, values[len(values)-1], meanOf(values[:len(values)-1]), now)
}

// bucketsFor returns how many buckets of the given width cover forMinutes. 0
// minutes still needs the newest bucket.
func bucketsFor(forMinutes int, width time.Duration) int {
	n := int((time.Duration(forMinutes)*time.Minute + width - 1) / width)
	return max(n, 1)
}

// overFor reports whether the newest need points are all over the threshold,
// with no missing bucket between them, and end at or after freshFrom.
func overFor(points []metrics.DerivedPoint, values []float64, need int, width time.Duration, threshold float64, freshFrom time.Time) bool {
	n := len(points)
	if n < need || points[n-1].T < freshFrom.UnixNano() {
		return false
	}
	newest := points[n-1].T
	for i := range need {
		if points[n-1-i].T != newest-int64(i)*int64(width) || values[n-1-i] <= threshold {
			return false
		}
	}
	return true
}

// meanOf averages the earlier values, which the notification reports. 0 when
// there are none.
func meanOf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// metricScalar reduces a derived point to the value the alert compares against.
// "p95" reads the reconstructed 95th percentile; everything else (rate/avg/last)
// reads the derived value, which Derive already computed per the metric type.
func metricScalar(agg string, render metrics.RenderKind, d metrics.DerivedPoint) float64 {
	if agg == "p95" || render == metrics.RenderPercentile {
		if d.P95 != nil {
			return *d.P95
		}
		return 0
	}
	return d.Value
}

// bucketAgg accumulates all series for one bucket while merging.
type bucketAgg struct {
	count, obs int64
	sum, last  float64
	typ        string
	delta      bool
	histBounds []float64
	histCounts []float64
	lastExtra  string
	haveHist   bool
}

// mergeRollupsByBucket collapses all matching series into one logical series:
// one InputPoint per bucket, summing counts/sums/last/obs and merging histogram
// bucket counts. For a single-series alert this is a pass-through.
func mergeRollupsByBucket(rows []repository.MetricRollup) []metrics.InputPoint {
	byBucket := map[int64]*bucketAgg{}
	var order []int64
	for _, r := range rows {
		t := r.Bucket.UnixNano()
		g := byBucket[t]
		if g == nil {
			g = &bucketAgg{typ: r.Type, delta: r.Type == "sum" && r.Temporality == repository.DeltaTemporality}
			byBucket[t] = g
			order = append(order, t)
		}
		g.count += r.Count
		g.obs += r.ObsCount
		g.sum += r.Sum
		g.last += r.Last
		g.mergeExtra(r)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })

	out := make([]metrics.InputPoint, 0, len(order))
	for _, t := range order {
		g := byBucket[t]
		value := g.last
		if g.delta {
			value = g.sum
		}
		if g.typ == "gauge" && g.count > 0 {
			value = g.sum / float64(g.count)
		}
		var extra json.RawMessage
		if g.haveHist {
			if b, err := json.Marshal(map[string]any{"bounds": g.histBounds, "counts": g.histCounts}); err == nil {
				extra = b
			}
		} else if g.lastExtra != "" {
			extra = json.RawMessage(g.lastExtra)
		}
		out = append(out, metrics.InputPoint{T: t, Value: value, Count: g.obs, Extra: extra,
			Delta: g.delta, IntervalNano: int64(repository.Rollup5mStep) * int64(time.Second)})
	}
	return out
}

func (g *bucketAgg) mergeExtra(r repository.MetricRollup) {
	if r.Extra == "" {
		return
	}
	if r.Type != "histogram" {
		g.lastExtra = r.Extra
		return
	}
	var h struct {
		Bounds []float64 `json:"bounds"`
		Counts []float64 `json:"counts"`
	}
	if json.Unmarshal([]byte(r.Extra), &h) != nil {
		return
	}
	if !g.haveHist || len(g.histCounts) != len(h.Counts) {
		g.histBounds = append([]float64(nil), h.Bounds...)
		g.histCounts = append([]float64(nil), h.Counts...)
		g.haveHist = true
		return
	}
	for i := range h.Counts {
		g.histCounts[i] += h.Counts[i]
	}
}

// parseLabelFilters decodes the alert's stored label-filter JSON into a map.
func parseLabelFilters(raw string) map[string]string {
	if raw == "" {
		return nil
	}
	return metrics.ParseAttributes([]byte(raw))
}
