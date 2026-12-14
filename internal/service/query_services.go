package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// spanFallbackWindow caps how far back we ever scan the raw `spans` table when
// merging unaggregated tail data into a query result. Since inline aggregation
// upserts on every ingest batch (commit 5a2e173), anything older than this
// window is already in the `aggregates` table — scanning further is pure cost
// and was the cause of the "context deadline exceeded" issues (SPA-13/14/17).
const spanFallbackWindow = 90 * time.Second

// aggStats accumulates count, error count and count-weighted percentile sums so
// a weighted p50/p95/p99 can be derived. ListServices, ListOperations and
// GetTimeseries build the same rollup, keyed by service / operation / bucket.
type aggStats struct {
	count, errorCount               int64
	aggP50Sum, aggP95Sum, aggP99Sum int64
	aggCount                        int64
	// effective is the estimated true span population: each folded row scaled
	// by the sample rate of its own operation.
	effective int64
}

// mixWeight is how much a row's percentiles count when rows are combined: the
// population the row stands for, not the spans it kept. The trace buffer keeps
// every slow and error trace, so a bucket of a few kept slow traces would
// otherwise outweigh the sampled traffic of its neighbours.
func mixWeight(estimate, kept int64) int64 {
	if estimate > 0 {
		return estimate
	}
	return kept
}

// foldAggregate folds a pre-aggregated row in, estimated by estimateCount; its
// percentiles are always meaningful, so they are always weighted into the sums
// by that estimate.
func (a *aggStats) foldAggregate(rate float64, row repository.Aggregate) {
	est := estimateCount(row, rate)
	a.effective += est
	a.count += row.Count
	a.errorCount += row.ErrorCount
	w := mixWeight(est, row.Count)
	a.aggP50Sum += row.P50Us * w
	a.aggP95Sum += row.P95Us * w
	a.aggP99Sum += row.P99Us * w
	a.aggCount += w
}

// foldSpanFallback folds a raw-span-derived row in, estimated by
// estimateSpans. Such rows may carry no percentile data, so the percentile sums
// are only weighted in when present.
func (a *aggStats) foldSpanFallback(rate float64, count, errorCount int64, w repository.SpanWeights, p50, p95, p99 int64) {
	est := estimateSpans(count, errorCount, w, rate)
	a.effective += est
	a.count += count
	a.errorCount += errorCount
	if p50 > 0 || p95 > 0 || p99 > 0 {
		mw := mixWeight(est, count)
		a.aggP50Sum += p50 * mw
		a.aggP95Sum += p95 * mw
		a.aggP99Sum += p99 * mw
		a.aggCount += mw
	}
}

// percentiles averages the folded percentile sums, each row weighted by
// mixWeight. They are zero while no row carried percentile data.
func (a *aggStats) percentiles() (p50, p95, p99 int64) {
	if a.aggCount > 0 {
		p50 = a.aggP50Sum / a.aggCount
		p95 = a.aggP95Sum / a.aggCount
		p99 = a.aggP99Sum / a.aggCount
	}
	return p50, p95, p99
}

// errorRate is the share of errors in the estimated span population.
func (a *aggStats) errorRate() float64 {
	if a.effective > 0 {
		return float64(a.errorCount) / float64(a.effective)
	}
	return 0
}

// statsFor returns the stats entry for key, creating it when missing.
func statsFor[K comparable](m map[K]*aggStats, key K) *aggStats {
	st := m[key]
	if st == nil {
		st = &aggStats{}
		m[key] = st
	}
	return st
}

// narrowFallback clamps `from` to be no earlier than now-spanFallbackWindow.
// If `to` is older than that window, returns ok=false so the caller can skip
// the raw-span query entirely.
func narrowFallback(from, to time.Time) (time.Time, bool) {
	cutoff := time.Now().UTC().Add(-spanFallbackWindow)
	if !to.IsZero() && to.Before(cutoff) {
		return time.Time{}, false
	}
	if from.IsZero() || from.Before(cutoff) {
		return cutoff, true
	}
	return from, true
}

// ListServices returns aggregated metrics per service for the given time range.
// When serverOnly is true, only server-kind spans are considered, which gives a
// view of each service from the perspective of how it serves requests (entry
// points) rather than its internal or outbound client calls.
func (s *QueryService) ListServices(ctx context.Context, projectID int64, from, to time.Time, serverOnly bool) ([]ServiceSummary, error) {
	_, span := tracer.Start(ctx, "query.list_services")
	defer span.End()

	from, to, grain := snapRange(from, to)
	cacheKey := fmt.Sprintf("services:%d:%d:%d:%v:%s", projectID, from.Unix(), to.Unix(), serverOnly, filter.EnvironmentScope(ctx))
	return readCached(ctx, s.cache, cacheKey, grain, func(ctx context.Context) ([]ServiceSummary, error) {
		return s.listServicesUncached(ctx, projectID, from, to, serverOnly)
	})
}

func (s *QueryService) listServicesUncached(ctx context.Context, projectID int64, from, to time.Time, serverOnly bool) ([]ServiceSummary, error) {
	kind := ""
	if serverOnly {
		kind = "server"
	}
	env := filter.EnvironmentScope(ctx)
	if out, ok, err := s.servicesFromRollups(ctx, projectID, from, to, kind); ok {
		return out, err
	}
	aggs, err := s.stats.QueryAggregates(repository.AggregateFilter{
		ProjectID:   projectID,
		Environment: env,
		Kind:        kind,
		From:        from,
		To:          to,
		Limit:       10000,
	})
	if err != nil {
		return nil, err
	}

	rates := s.estimator.opRates(ctx, projectID)
	merged := make(map[string]*aggStats)
	for _, a := range aggs {
		statsFor(merged, a.Service).foldAggregate(rates.rate(a.Operation), a)
	}

	// Merge recent in-memory aggregates (or fall back to raw spans when no
	// accumulator is wired — reader pods and standalone mode).
	if fbFrom, ok := narrowFallback(from, to); ok {
		s.foldRecentServiceStats(merged, rates, projectID, env, kind, fbFrom, to)
	}

	return serviceSummaries(merged), nil
}

// foldRecentWindow adds the not yet persisted window into stats from the
// in-memory accumulator or, without one, from the raw spans. The raw-span tail
// does not split by environment, so a scoped read leaves it out. aggKey names the
// stats entry an accumulator row folds into; fromSpans folds the raw-span rows
// and logs its own failure.
func foldRecentWindow[K comparable](s *QueryService, stats map[K]*aggStats, rates *opRates, f repository.AggregateFilter, aggKey func(repository.Aggregate) K, fromSpans func()) {
	if s.accumulator != nil {
		for _, a := range s.accumulator.QueryRecent(f) {
			statsFor(stats, aggKey(a)).foldAggregate(rates.rate(a.Operation), a)
		}
		return
	}
	if f.Environment != "" {
		return
	}
	fromSpans()
}

// foldRecentServiceStats adds the not yet persisted window into merged.
func (s *QueryService) foldRecentServiceStats(merged map[string]*aggStats, rates *opRates, projectID int64, env, kind string, from, to time.Time) {
	f := repository.AggregateFilter{ProjectID: projectID, Environment: env, Kind: kind, From: from, To: to}
	foldRecentWindow(s, merged, rates, f, func(a repository.Aggregate) string { return a.Service }, func() {
		spanStats, err := s.stats.QueryServiceStatsFromSpans(projectID, from, to, kind)
		if err != nil {
			s.logger.Warn("failed to query service stats from spans", "error", err)
		}
		for _, ss := range spanStats {
			statsFor(merged, ss.Service).foldSpanFallback(rates.rate(""), ss.Count, ss.ErrorCount, ss.Weights, ss.P50Us, ss.P95Us, ss.P99Us)
		}
	})
}

// serviceSummaries turns the per-service stats into summaries, using the
// per-operation weighted span population and ordering by span count.
func serviceSummaries(merged map[string]*aggStats) []ServiceSummary {
	result := make([]ServiceSummary, 0, len(merged))
	for svc, ms := range merged {
		p50, p95, p99 := ms.percentiles()
		result = append(result, ServiceSummary{
			Service:   svc,
			SpanCount: ms.effective,
			LatencyStats: LatencyStats{
				ErrorCount: ms.errorCount,
				ErrorRate:  ms.errorRate(),
				P50Us:      p50,
				P95Us:      p95,
				P99Us:      p99,
			},
			Source: SourceAggregates,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].SpanCount > result[j].SpanCount
	})
	return result
}

// ListOperations returns aggregated metrics per operation for a service.
// kind filters by span kind (e.g. "server" for entry points only); empty means all.
func (s *QueryService) ListOperations(ctx context.Context, projectID int64, service string, from, to time.Time, kind string) ([]OperationSummary, error) {
	_, span := tracer.Start(ctx, "query.list_operations")
	span.SetAttributes(attribute.String("service", service))
	defer span.End()

	from, to, grain := snapRange(from, to)
	cacheKey := fmt.Sprintf("ops:%d:%s:%s:%d:%d:%s", projectID, service, kind, from.Unix(), to.Unix(), filter.EnvironmentScope(ctx))
	return readCached(ctx, s.cache, cacheKey, grain, func(ctx context.Context) ([]OperationSummary, error) {
		return s.listOperationsUncached(ctx, projectID, service, from, to, kind)
	})
}

func (s *QueryService) listOperationsUncached(ctx context.Context, projectID int64, service string, from, to time.Time, kind string) ([]OperationSummary, error) {
	env := filter.EnvironmentScope(ctx)
	aggs, err := s.stats.QueryAggregates(repository.AggregateFilter{
		ProjectID:   projectID,
		Environment: env,
		Service:     service,
		Kind:        kind,
		From:        from,
		To:          to,
		Limit:       10000,
	})
	if err != nil {
		return nil, err
	}

	rates := s.estimator.opRates(ctx, projectID)
	byOp := make(map[opKey]*aggStats)
	for _, a := range aggs {
		statsFor(byOp, opKey{a.Operation, a.Resource, a.Kind}).foldAggregate(rates.rate(a.Operation), a)
	}

	if fbFrom, ok := narrowFallback(from, to); ok {
		s.foldRecentOperationStats(byOp, rates, projectID, env, service, kind, fbFrom, to)
	}

	return operationSummaries(byOp), nil
}

// operationSummaries turns the per-operation stats into summaries, ordered by
// span count.
func operationSummaries(byOp map[opKey]*aggStats) []OperationSummary {
	result := make([]OperationSummary, 0, len(byOp))
	for k, st := range byOp {
		p50, p95, p99 := st.percentiles()
		result = append(result, OperationSummary{
			Operation: k.operation,
			Resource:  k.resource,
			Kind:      k.kind,
			SpanCount: st.effective,
			LatencyStats: LatencyStats{
				ErrorCount: st.errorCount,
				ErrorRate:  st.errorRate(),
				P50Us:      p50,
				P95Us:      p95,
				P99Us:      p99,
			},
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].SpanCount > result[j].SpanCount
	})
	return result
}

// opKey identifies one operation in a service's operation list.
type opKey struct {
	operation, resource, kind string
}

// foldRecentOperationStats adds the not yet persisted window into byOp.
func (s *QueryService) foldRecentOperationStats(byOp map[opKey]*aggStats, rates *opRates, projectID int64, env, service, kind string, from, to time.Time) {
	f := repository.AggregateFilter{ProjectID: projectID, Environment: env, Service: service, Kind: kind, From: from, To: to}
	aggKey := func(a repository.Aggregate) opKey {
		return opKey{CollapseParamLists(a.Operation), CollapseParamLists(a.Resource), a.Kind}
	}
	foldRecentWindow(s, byOp, rates, f, aggKey, func() {
		spanStats, err := s.stats.QueryOperationStatsFromSpans(projectID, service, from, to, kind)
		if err != nil {
			s.logger.Warn("failed to query operation stats from spans", "error", err)
		}
		for _, ss := range spanStats {
			statsFor(byOp, opKey{CollapseParamLists(ss.Operation), CollapseParamLists(ss.Resource), ss.Kind}).
				foldSpanFallback(rates.rate(ss.Operation), ss.Count, ss.ErrorCount, ss.Weights, ss.P50Us, ss.P95Us, ss.P99Us)
		}
	})
}

// foldTimeseriesTail adds the window's newest minutes, which the stored
// aggregates do not hold yet, to byBucket.
func (s *QueryService) foldTimeseriesTail(byBucket map[time.Time]*aggStats, rates *opRates, env string, projectID int64, svcName, operation string, from, to time.Time, interval time.Duration) {
	fbFrom, ok := narrowFallback(from, to)
	if !ok {
		return
	}
	f := repository.AggregateFilter{ProjectID: projectID, Environment: env, Service: svcName, Operation: operation, From: fbFrom, To: to}
	aggKey := func(a repository.Aggregate) time.Time { return a.Bucket.Truncate(interval) }
	foldRecentWindow(s, byBucket, rates, f, aggKey, func() {
		spanBuckets, err := s.stats.QuerySpanTimeseries(projectID, svcName, operation, fbFrom, to, int64(interval.Seconds()))
		if err != nil {
			s.logger.Warn("failed to query span timeseries", "error", err)
		}
		for _, sb := range spanBuckets {
			statsFor(byBucket, sb.Bucket.Truncate(interval)).
				foldSpanFallback(rates.rate(operation), sb.Count, sb.ErrorCount, sb.Weights, sb.P50Us, sb.P95Us, sb.P99Us)
		}
	})
}

// GetTimeseries returns bucketed timeseries data for a specific operation, or
// for every operation of the service when operation is "*". A zero interval
// picks the dashboard's chart bucket width for the window.
func (s *QueryService) GetTimeseries(ctx context.Context, projectID int64, svcName, operation string, from, to time.Time, interval time.Duration) ([]TimeseriesBucket, error) {
	_, span := tracer.Start(ctx, "query.get_timeseries")
	span.SetAttributes(
		attribute.String("service", svcName),
		attribute.String("operation", operation),
	)
	defer span.End()

	from, to, grain := snapRange(from, to)
	interval = timeseriesInterval(from, to, interval)
	env := filter.EnvironmentScope(ctx)
	cacheKey := fmt.Sprintf("ts:%d:%s:%s:%d:%d:%d:%s", projectID, svcName, operation, from.Unix(), to.Unix(), int64(interval.Seconds()), env)
	return readCached(ctx, s.cache, cacheKey, grain, func(ctx context.Context) ([]TimeseriesBucket, error) {
		return s.timeseriesUncached(ctx, projectID, svcName, operation, from, to, interval)
	})
}

// timeseriesUncached reads the buckets from the rollups when they cover the
// window, otherwise from the stored aggregates plus the not yet persisted tail.
func (s *QueryService) timeseriesUncached(ctx context.Context, projectID int64, svcName, operation string, from, to time.Time, interval time.Duration) ([]TimeseriesBucket, error) {
	if out, ok, err := s.timeseriesFromRollups(ctx, projectID, svcName, operation, from, to, interval); ok {
		return out, err
	}
	if operation == allOperations {
		operation = ""
	}
	env := filter.EnvironmentScope(ctx)

	aggs, err := s.stats.QueryAggregates(repository.AggregateFilter{
		ProjectID:   projectID,
		Environment: env,
		Service:     svcName,
		Operation:   operation,
		From:        from,
		To:          to,
		Limit:       100000,
	})
	if err != nil {
		return nil, err
	}

	rates := s.estimator.opRates(ctx, projectID)
	byBucket := make(map[time.Time]*aggStats)
	for _, a := range aggs {
		statsFor(byBucket, a.Bucket.Truncate(interval)).foldAggregate(rates.rate(a.Operation), a)
	}

	s.foldTimeseriesTail(byBucket, rates, env, projectID, svcName, operation, from, to, interval)
	return timeseriesBuckets(byBucket), nil
}

// timeseriesBuckets turns the per-bucket stats into buckets, oldest first.
func timeseriesBuckets(byBucket map[time.Time]*aggStats) []TimeseriesBucket {
	result := make([]TimeseriesBucket, 0, len(byBucket))
	for b, st := range byBucket {
		p50, p95, p99 := st.percentiles()
		result = append(result, TimeseriesBucket{
			Bucket:     b,
			Count:      st.effective,
			ErrorCount: st.errorCount,
			P50Us:      p50,
			P95Us:      p95,
			P99Us:      p99,
			Source:     SourceAggregates,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Bucket.Before(result[j].Bucket)
	})
	return result
}

// ServiceSummary holds aggregated metrics for a single service.
type ServiceSummary struct {
	Service   string `json:"service"`
	SpanCount int64  `json:"spanCount"`
	LatencyStats
	// Source is SourceRollups or SourceAggregates.
	Source string `json:"source"`
}

// OperationSummary holds aggregated metrics for a single operation.
type OperationSummary struct {
	Operation string `json:"operation"`
	Resource  string `json:"resource"`
	Kind      string `json:"kind"`
	SpanCount int64  `json:"spanCount"`
	LatencyStats
}

// TimeseriesBucket holds metrics for one time bucket.
type TimeseriesBucket struct {
	Bucket     time.Time `json:"bucket"`
	Count      int64     `json:"count"`
	ErrorCount int64     `json:"errorCount"`
	P50Us      int64     `json:"p50Us"`
	P95Us      int64     `json:"p95Us"`
	P99Us      int64     `json:"p99Us"`
	// Source is SourceRollups or SourceAggregates.
	Source string `json:"source"`
}
