package service

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/wiebe-xyz/spanbarn/internal/cache"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/spanhist"
)

var tracer = otel.Tracer("spanbarn/query")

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
	// One field per read area, all set from the same repository, so each
	// query_*.go file reaches only the interface it uses (query_repository.go).
	traces    TraceQueryRepo
	stats     ServiceStatsRepo
	dashboard DashboardQueryRepo
	rollups   RollupQueryRepo
	health    HealthQueryRepo
	attrs     AttributeQueryRepo
	prompts   PromptQueryRepo

	cache       *cache.Cache
	logger      *slog.Logger
	estimator   sampleEstimator
	accumulator RecentAggregateQuerier // may be nil on reader/standalone pods

	rollupReads    SpanRollupReads
	rollupCoverage spanRollupCoverage
	edgeCoverage   spanRollupCoverage

	warmHold func(context.Context) bool // see warm_standdown.go
	warmPoll time.Duration              // 0 means warmHoldPoll
}

// NewQueryService creates a new QueryService. ratioLookup is used to read the
// per-project 1-in-N sampling ratio so that error rates and counts are
// corrected for projects using error-biased sampling. Pass nil for no correction.
func NewQueryService(repo QueryRepository, logger *slog.Logger, ratioLookup SampleRatioLookup) *QueryService {
	if logger == nil {
		logger = slog.Default()
	}
	return &QueryService{
		traces: repo, stats: repo, dashboard: repo, rollups: repo, health: repo, attrs: repo, prompts: repo,
		logger: logger, estimator: sampleEstimator{lookup: ratioLookup},
	}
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

// histPercentiles is the one place that turns a duration histogram into the
// p50/p95/p99 every list shows: nearest rank, interpolated inside the bin that
// holds the rank (spanhist.Hist.Percentile).
func histPercentiles(h spanhist.Hist) (p50, p95, p99 int64) {
	return h.Percentile(50), h.Percentile(95), h.Percentile(99)
}

// computePercentiles is histPercentiles for durations read one by one rather
// than as a stored histogram, so a list built from raw spans and a list built
// from rollups rank the same way. It leaves durations unsorted.
func computePercentiles(durations []int64) (p50, p95, p99 int64) {
	var h spanhist.Hist
	for _, d := range durations {
		h.Observe(d)
	}
	return histPercentiles(h)
}
