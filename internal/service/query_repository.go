package service

import (
	"context"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// TraceQueryRepo reads spans and traces: search, trace detail, root groups, error traces and samples, exclusions, streaming export.
type TraceQueryRepo interface {
	QuerySpans(filter repository.SpanFilter) ([]repository.Span, error)
	SearchTraceSummaries(ctx context.Context, filter repository.SpanFilter, minSpans int) ([]repository.TraceSummaryRow, error)
	QueryRootSpanGroups(ctx context.Context, f repository.SpanFilter) ([]repository.RootSpanGroup, error)
	QueryErrorTraceGroups(ctx context.Context, f repository.SpanFilter) ([]repository.ErrorTraceGroup, error)
	GetTraceByID(traceID string) ([]repository.Span, error)
	ReadTrace(ctx context.Context, traceID string, projectID int64, maxSpans, maxBytes int) (repository.TraceRead, error)
	QueryErrorSamples(filter repository.SpanFilter) ([]repository.Span, error)
	ExcludedOperations(projectID int64) ([]string, error)
	GetSpansBySpanIDs(spanIDs []string) ([]repository.Span, error)
	StreamSpans(filter repository.SpanFilter, fn func(repository.Span) error) error
}

// ServiceStatsRepo reads the per-service, per-operation and per-version figures: aggregates, span stats, timeseries, web vitals and the span ledger.
type ServiceStatsRepo interface {
	QueryAggregates(filter repository.AggregateFilter) ([]repository.Aggregate, error)
	QueryServiceStatsFromSpans(projectID int64, from, to time.Time, kind string) ([]repository.ServiceStats, error)
	QueryOperationStatsFromSpans(projectID int64, service string, from, to time.Time, kind string) ([]repository.OperationStats, error)
	QueryVersionStatsFromSpans(projectID int64, service string, from, to time.Time) ([]repository.VersionStats, error)
	QuerySpanTimeseries(projectID int64, service, operation string, from, to time.Time, intervalSec int64) ([]repository.SpanBucket, error)
	QueryWebVitals(service string, from, to time.Time) ([]repository.WebVitalRow, error)
	QueryWebVitalsTimeseries(service, page, metric string, from, to time.Time, intervalSec int64) ([]repository.WebVitalBucket, error)
	ListSpanLedger(ctx context.Context, projectID int64, from, to time.Time) ([]model.SpanLedgerRow, error)
}

// DashboardQueryRepo reads the dashboard counts, percentiles and heatmap, from raw spans or from rollups.
type DashboardQueryRepo interface {
	QueryDashboardCounts(ctx context.Context, f repository.SpanFilter, intervalSec int64, group repository.DashboardGroup, topN int) ([]repository.DashboardCountPoint, error)
	QueryDashboardPercentiles(ctx context.Context, f repository.SpanFilter, intervalSec int64, group repository.DashboardGroup, topN int) ([]repository.DashboardPercentilePoint, error)
	QueryDashboardHeatmap(ctx context.Context, f repository.SpanFilter, intervalSec int64) ([]repository.DashboardHeatmapCell, error)
	QueryDashboardCountsFromRollups(ctx context.Context, q repository.DashboardRollupQuery, group repository.DashboardGroup, topN int) ([]repository.DashboardCountPoint, error)
	QueryDashboardPercentilesFromRollups(ctx context.Context, q repository.DashboardRollupQuery, group repository.DashboardGroup, topN int) ([]repository.DashboardPercentilePoint, error)
	QueryDashboardHeatmapFromRollups(ctx context.Context, q repository.DashboardRollupQuery) ([]repository.DashboardHeatmapCell, error)
}

// RollupQueryRepo reads span_rollups and span_edges: coverage, bucket counts and scans.
type RollupQueryRepo interface {
	SpanRollupCoverage(ctx context.Context) (repository.SpanRollupCoverage, error)
	QueryRootSpanGroupsFromRollups(ctx context.Context, q repository.SpanRollupScan) ([]repository.RootSpanGroup, error)
	ScanSpanRollups(ctx context.Context, q repository.SpanRollupScan, fn func(repository.SpanRollup) error) error
	CountSpanRollupBuckets(ctx context.Context, step int64, from, to time.Time) (int, error)
	SpansIngestedBetween(ctx context.Context, from, to time.Time) (bool, error)
	SpanEdgeCoverage(ctx context.Context) (repository.SpanRollupCoverage, error)
	ScanSpanEdges(ctx context.Context, q repository.SpanEdgeScan, fn func(repository.SpanEdge) error) error
	CountSpanEdgeBuckets(ctx context.Context, step int64, from, to time.Time) (int, error)
}

// HealthQueryRepo reads the trace health reports: orphan spans, single span traces, span names and rootless traces.
type HealthQueryRepo interface {
	QueryOrphanSpanGroups(ctx context.Context, w repository.HealthWindow) ([]repository.OrphanSpanGroup, error)
	QuerySingleSpanTraceGroups(ctx context.Context, w repository.HealthWindow) ([]repository.SingleSpanTraceGroup, error)
	QuerySpanNameSummary(ctx context.Context, w repository.HealthWindow) ([]repository.SpanNameSummary, error)
	RootlessTraceCount(ctx context.Context, w repository.HealthWindow) (int64, error)
}

// AttributeQueryRepo reads span attributes for discovery, comparison, the heatmap and analyze.
type AttributeQueryRepo interface {
	ScanAttributes(ctx context.Context, w repository.AttributeWindow) (*repository.AttributeScan, error)
	ScanAttributeSet(ctx context.Context, w repository.AttributeSetWindow) (*repository.AttributeSetScan, error)
	ScanHeatmap(ctx context.Context, w repository.HeatmapWindow) (*repository.HeatmapScan, error)
	Analyze(ctx context.Context, q repository.AnalyzeQuery) (*repository.AnalyzeResult, error)
}

// PromptQueryRepo reads LLM prompt records and groups.
type PromptQueryRepo interface {
	QueryPromptRecords(filter repository.PromptFilter) ([]repository.PromptRecord, error)
	QueryPromptGroups(ctx context.Context, filter repository.PromptFilter) ([]repository.PromptGroup, error)
}

// QueryRepository is everything QueryService reads. It is the union of the seven
// interfaces above; each query_*.go file calls through the field of the one it
// needs, so a file shows what it touches in its own receiver. The repository
// satisfies the union, and a test double embeds it and overrides what it needs.
type QueryRepository interface {
	TraceQueryRepo
	ServiceStatsRepo
	DashboardQueryRepo
	RollupQueryRepo
	HealthQueryRepo
	AttributeQueryRepo
	PromptQueryRepo
}
