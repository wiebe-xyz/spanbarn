package service

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

var tracer = otel.Tracer("spanbarn/query")

// QueryRepository defines the data access methods needed by QueryService.
type QueryRepository interface {
	QueryAggregates(filter repository.AggregateFilter) ([]repository.Aggregate, error)
	QuerySpans(filter repository.SpanFilter) ([]repository.Span, error)
	SearchTraceSummaries(filter repository.SpanFilter, minSpans int) ([]repository.TraceSummaryRow, error)
	QueryRootSpanGroups(ctx context.Context, f repository.SpanFilter) ([]repository.RootSpanGroup, error)
	QueryErrorTraceGroups(ctx context.Context, f repository.SpanFilter) ([]repository.ErrorTraceGroup, error)
	GetTraceByID(traceID string) ([]repository.Span, error)
	ReadTrace(ctx context.Context, traceID string, projectID int64, maxSpans, maxBytes int) (repository.TraceRead, error)
	QueryErrorSamples(filter repository.SpanFilter) ([]repository.Span, error)
	ExcludedOperations(projectID int64) ([]string, error)
	QueryServiceStatsFromSpans(projectID int64, from, to time.Time, kind string) ([]repository.ServiceStats, error)
	QueryOperationStatsFromSpans(projectID int64, service string, from, to time.Time, kind string) ([]repository.OperationStats, error)
	QueryVersionStatsFromSpans(projectID int64, service string, from, to time.Time) ([]repository.VersionStats, error)
	QuerySpanTimeseries(projectID int64, service, operation string, from, to time.Time, intervalSec int64) ([]repository.SpanBucket, error)
	QueryPromptRecords(filter repository.PromptFilter) ([]repository.PromptRecord, error)
	QueryPromptGroups(ctx context.Context, filter repository.PromptFilter) ([]repository.PromptGroup, error)
	ListSpanLedger(ctx context.Context, projectID int64, from, to time.Time) ([]model.SpanLedgerRow, error)
	GetSpansBySpanIDs(spanIDs []string) ([]repository.Span, error)
	StreamSpans(filter repository.SpanFilter, fn func(repository.Span) error) error
	QueryWebVitals(service string, from, to time.Time) ([]repository.WebVitalRow, error)
	QueryWebVitalsTimeseries(service, page, metric string, from, to time.Time, intervalSec int64) ([]repository.WebVitalBucket, error)
	QueryDashboardCounts(ctx context.Context, f repository.SpanFilter, intervalSec int64, group repository.DashboardGroup, topN int) ([]repository.DashboardCountPoint, error)
	QueryDashboardPercentiles(ctx context.Context, f repository.SpanFilter, intervalSec int64, group repository.DashboardGroup, topN int) ([]repository.DashboardPercentilePoint, error)
	QueryDashboardHeatmap(ctx context.Context, f repository.SpanFilter, intervalSec int64) ([]repository.DashboardHeatmapCell, error)
	SpanRollupCoverage(ctx context.Context) (repository.SpanRollupCoverage, error)
	QueryDashboardCountsFromRollups(ctx context.Context, q repository.DashboardRollupQuery, group repository.DashboardGroup, topN int) ([]repository.DashboardCountPoint, error)
	QueryDashboardPercentilesFromRollups(ctx context.Context, q repository.DashboardRollupQuery, group repository.DashboardGroup, topN int) ([]repository.DashboardPercentilePoint, error)
	QueryDashboardHeatmapFromRollups(ctx context.Context, q repository.DashboardRollupQuery) ([]repository.DashboardHeatmapCell, error)
	QueryRootSpanGroupsFromRollups(ctx context.Context, q repository.SpanRollupScan) ([]repository.RootSpanGroup, error)
	ScanSpanRollups(ctx context.Context, q repository.SpanRollupScan, fn func(repository.SpanRollup) error) error
	CountSpanRollupBuckets(ctx context.Context, step int64, from, to time.Time) (int, error)
	SpansIngestedBetween(ctx context.Context, from, to time.Time) (bool, error)
	SpanEdgeCoverage(ctx context.Context) (repository.SpanRollupCoverage, error)
	ScanSpanEdges(ctx context.Context, q repository.SpanEdgeScan, fn func(repository.SpanEdge) error) error
	CountSpanEdgeBuckets(ctx context.Context, step int64, from, to time.Time) (int, error)
	QueryOrphanSpanGroups(ctx context.Context, w repository.HealthWindow) ([]repository.OrphanSpanGroup, error)
	QuerySingleSpanTraceGroups(ctx context.Context, w repository.HealthWindow) ([]repository.SingleSpanTraceGroup, error)
	QuerySpanNameSummary(ctx context.Context, w repository.HealthWindow) ([]repository.SpanNameSummary, error)
	RootlessTraceCount(ctx context.Context, w repository.HealthWindow) (int64, error)
	ScanAttributes(ctx context.Context, w repository.AttributeWindow) (*repository.AttributeScan, error)
	ScanAttributeSet(ctx context.Context, w repository.AttributeSetWindow) (*repository.AttributeSetScan, error)
	ScanHeatmap(ctx context.Context, w repository.HeatmapWindow) (*repository.HeatmapScan, error)
	Analyze(ctx context.Context, q repository.AnalyzeQuery) (*repository.AnalyzeResult, error)
}

// SampleRatioLookup returns the configured 1-in-N sampling ratio for a project.
// A ratio of 1 means keep every span; 1000 means keep 1 in 1000.
// Satisfied by *tracebuffer.CachedRatioLookup and *tracebuffer.StaticRatioLookup.
type SampleRatioLookup interface {
	Ratio(ctx context.Context, projectID int64, operation string) int
}

// RecentAggregateQuerier returns synthetic aggregate rows from an in-memory
// accumulator for the recent tail window. Satisfied by *aggregation.Accumulator.
type RecentAggregateQuerier interface {
	QueryRecent(f repository.AggregateFilter) []repository.Aggregate
}

// QueryService implements query logic for the dashboard API.
// Methods are organized into focused files:
//   - query_services.go      — ListServices, ListOperations, GetTimeseries
//   - query_traces.go        — SearchTraces, GetTrace
//   - query_dependencies.go  — ListDependencies
type QueryService struct {
	repo        QueryRepository
	cache       *cache.Cache
	logger      *slog.Logger
	ratioLookup SampleRatioLookup
	accumulator RecentAggregateQuerier // may be nil on reader/standalone pods

	rollupReads    SpanRollupReads
	rollupCoverage spanRollupCoverage
	edgeCoverage   spanRollupCoverage
}

// NewQueryService creates a new QueryService. ratioLookup is used to read the
// per-project 1-in-N sampling ratio so that error rates and counts are
// corrected for projects using error-biased sampling. Pass nil for no correction.
func NewQueryService(repo QueryRepository, logger *slog.Logger, ratioLookup SampleRatioLookup) *QueryService {
	if logger == nil {
		logger = slog.Default()
	}
	return &QueryService{repo: repo, logger: logger, ratioLookup: ratioLookup}
}

// projectSampleRate returns the effective sample rate (0–1] for a project.
func (s *QueryService) projectSampleRate(ctx context.Context, projectID int64) float64 {
	if s.ratioLookup == nil {
		return 1.0
	}
	ratio := s.ratioLookup.Ratio(ctx, projectID, "")
	if ratio <= 1 {
		return 1.0
	}
	return 1.0 / float64(ratio)
}

// opRates resolves the sample rate per operation for one project and request,
// with the most specific key winning as it does at ingest. Lookups are memoised
// because a result set repeats the same few operations many times.
type opRates struct {
	ctx       context.Context
	lookup    SampleRatioLookup
	projectID int64
	memo      map[string]float64
}

func (s *QueryService) newOpRates(ctx context.Context, projectID int64) *opRates {
	return &opRates{ctx: ctx, lookup: s.ratioLookup, projectID: projectID, memo: map[string]float64{}}
}

// rate returns the (0-1] sample rate for an operation. An empty operation
// resolves to the project level ratio.
func (r *opRates) rate(operation string) float64 {
	if r.lookup == nil {
		return 1.0
	}
	if v, ok := r.memo[operation]; ok {
		return v
	}
	v := 1.0
	if ratio := r.lookup.Ratio(r.ctx, r.projectID, operation); ratio > 1 {
		v = 1.0 / float64(ratio)
	}
	r.memo[operation] = v
	return v
}

// inflateCount returns the estimated true span population given sampled counts.
// errorCount is assumed to be always-sampled; only ok spans are scaled.
func inflateCount(count, errorCount int64, sampleRate float64) int64 {
	if sampleRate >= 1.0 {
		return count
	}
	okCount := count - errorCount
	if okCount < 0 {
		okCount = 0
	}
	return errorCount + int64(float64(okCount)/sampleRate)
}

// estimateCount returns the span population an aggregate row stands for. A row
// whose every span carried a sample weight sums those weights, so a trace kept
// for an error or by the hourly floor counts once and a ratio-sampled trace
// counts for its ratio. Any other row (written before weights existed, or by an
// older binary during a rollback) scales its ok spans by the current rate.
func estimateCount(a repository.Aggregate, sampleRate float64) int64 {
	if n, ok := a.WeightedEstimate(); ok {
		return n
	}
	return inflateCount(a.Count, a.ErrorCount, sampleRate)
}

// estimateSpans is estimateCount for count spans read straight from the spans
// table: their summed sample weights when every one carried a weight,
// otherwise the ok spans scaled by the current rate.
func estimateSpans(count, errorCount int64, w repository.SpanWeights, sampleRate float64) int64 {
	if n, ok := w.Estimate(count); ok {
		return n
	}
	return inflateCount(count, errorCount, sampleRate)
}

func (s *QueryService) SetCache(c *cache.Cache) {
	s.cache = c
}

// SetAccumulator wires in the in-memory accumulator for recent tail queries.
func (s *QueryService) SetAccumulator(a RecentAggregateQuerier) {
	s.accumulator = a
}

// Cache exposes the underlying cache instance for handlers outside the service.
func (s *QueryService) Cache() *cache.Cache {
	return s.cache
}

// --- Shared helpers ---

func computePercentiles(durations []int64) (p50, p95, p99 int64) {
	if len(durations) == 0 {
		return 0, 0, 0
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50 = durations[percentileIndex(len(durations), 50)]
	p95 = durations[percentileIndex(len(durations), 95)]
	p99 = durations[percentileIndex(len(durations), 99)]
	return
}

func percentileIndex(n, pct int) int {
	idx := (n * pct) / 100
	if idx >= n {
		idx = n - 1
	}
	return idx
}
