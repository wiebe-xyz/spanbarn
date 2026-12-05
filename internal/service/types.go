package service

import (
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/repository"
)

// ServiceSummary holds aggregated metrics for a single service.
type ServiceSummary struct {
	Service    string  `json:"service"`
	SpanCount  int64   `json:"spanCount"`
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
	P50Us      int64   `json:"p50Us"`
	P95Us      int64   `json:"p95Us"`
	P99Us      int64   `json:"p99Us"`
	// Source is SourceRollups or SourceAggregates.
	Source string `json:"source"`
}

// OperationSummary holds aggregated metrics for a single operation.
type OperationSummary struct {
	Operation  string  `json:"operation"`
	Resource   string  `json:"resource"`
	Kind       string  `json:"kind"`
	SpanCount  int64   `json:"spanCount"`
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
	P50Us      int64   `json:"p50Us"`
	P95Us      int64   `json:"p95Us"`
	P99Us      int64   `json:"p99Us"`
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

// TraceSummary holds a summary of a single trace for listing.
type TraceSummary struct {
	TraceID      string    `json:"traceId"`
	RootSpanName string    `json:"rootSpanName"`
	RootService  string    `json:"rootService"`
	DurationUs   int64     `json:"durationUs"`
	SpanCount    int       `json:"spanCount"`
	Status       string    `json:"status"`
	StartTime    time.Time `json:"startTime"`
	RootModel    string    `json:"rootModel,omitempty"`
	PromptCount  int       `json:"promptCount,omitempty"`
	// HasRoot is null while the summary's structure is not computed yet (rows
	// from before the lazy backfill reached them). RootSpanName is empty when
	// HasRoot is false.
	HasRoot *bool `json:"hasRoot"`
	// OrphanCount is the number of spans whose parent is absent from the trace.
	OrphanCount int `json:"orphanCount"`
	// SpansAvailable is false when retention evicted every span of the trace:
	// the summary still lists, and the trace detail answers 404.
	SpansAvailable bool `json:"spansAvailable"`
}

// TraceDetail holds a full trace with all its spans.
//
// Spans is capped at MaxTraceDetailSpans and at maxTraceDetailBytes of
// attributes and events; when a trace exceeds a cap the response includes the
// first spans that fit (by start_time_us)
// and sets Truncated=true with TotalSpans set to the real count so the UI
// can show "showing N of M spans".
type TraceDetail struct {
	TraceID    string            `json:"traceId"`
	Spans      []repository.Span `json:"spans"`
	DurationUs int64             `json:"durationUs"`
	Service    string            `json:"service"`
	Name       string            `json:"name"`
	TotalSpans int               `json:"totalSpans"`
	Truncated  bool              `json:"truncated,omitempty"`
}

// MaxTraceDetailSpans bounds a single trace-detail response. Picked because
// past this point the UI's flat list becomes the bottleneck, not the API,
// and the JSON payload grows into the multi-MB range.
const MaxTraceDetailSpans = 2000

// maxPromptDetailBytes bounds the prompt and response text of one prompt
// detail response, which lists up to 500 calls (#641).
const maxPromptDetailBytes = 32 << 20

// maxTraceDetailBytes bounds the attributes and events a trace detail loads,
// so spans with large bodies cannot grow one request without limit.
const maxTraceDetailBytes = 32 << 20

// DependencySummary holds metrics for a single dependency target.
type DependencySummary struct {
	Target     string  `json:"target"`
	TargetType string  `json:"targetType"`
	CallCount  int64   `json:"callCount"`
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
	P50Us      int64   `json:"p50Us"`
	P95Us      int64   `json:"p95Us"`
	P99Us      int64   `json:"p99Us"`
	// Source names the store that answered (SourceRollups or SourceSpans).
	Source string `json:"source"`
}

// ServiceMapNode holds a service in the service map.
type ServiceMapNode struct {
	ID         string  `json:"id"`
	SpanCount  int64   `json:"spanCount"`
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
}

// ServiceMapEdge holds a connection between two services.
type ServiceMapEdge struct {
	Source     string  `json:"source"`
	Target     string  `json:"target"`
	TargetType string  `json:"targetType"`
	CallCount  int64   `json:"callCount"`
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
}

// ServiceMap holds the full service topology.
type ServiceMap struct {
	Nodes []ServiceMapNode `json:"nodes"`
	Edges []ServiceMapEdge `json:"edges"`
	// Source names the store that answered (SourceRollups or SourceSpans).
	Source string `json:"source"`
	Coverage
}

// DatabaseQuerySpan is a single span execution of a database query,
// enriched with caller context from the parent span.
type DatabaseQuerySpan struct {
	SpanID        string `json:"spanId"`
	TraceID       string `json:"traceId"`
	ParentSpanID  string `json:"parentSpanId"`
	Service       string `json:"service"`
	CallerName    string `json:"callerName"`    // parent span's operation name
	CallerService string `json:"callerService"` // parent span's service
	DurationUs    int64  `json:"durationUs"`
	Status        string `json:"status"`
	ErrorMessage  string `json:"errorMessage"`
	StartTimeUs   int64  `json:"startTimeUs"`
	IngestedAt    string `json:"ingestedAt"`
}

// DatabaseQuerySummary holds metrics for a single normalized query pattern.
type DatabaseQuerySummary struct {
	Pattern     string  `json:"pattern"`
	Operation   string  `json:"operation"`
	DBSystem    string  `json:"dbSystem"`
	DBName      string  `json:"dbName"`
	CallCount   int64   `json:"callCount"`
	ErrorCount  int64   `json:"errorCount"`
	ErrorRate   float64 `json:"errorRate"`
	P50Us       int64   `json:"p50Us"`
	P95Us       int64   `json:"p95Us"`
	P99Us       int64   `json:"p99Us"`
	TotalTimeUs int64   `json:"totalTimeUs"`
}

// PromptSummary holds aggregated metrics for a single prompt operation.
type PromptSummary struct {
	Name        string `json:"name"`
	GenAISystem string `json:"genAiSystem"`
	Model       string `json:"model"`
	Service     string `json:"service"`
	// CallCount is the calls the stored records stand for and StoredCount the
	// records themselves. They differ when sampling dropped calls in the range,
	// so a CallCount above StoredCount is an estimate.
	CallCount    int64   `json:"callCount"`
	StoredCount  int64   `json:"storedCount"`
	ErrorCount   int64   `json:"errorCount"`
	ErrorRate    float64 `json:"errorRate"`
	P50Us        int64   `json:"p50Us"`
	P95Us        int64   `json:"p95Us"`
	P99Us        int64   `json:"p99Us"`
	TotalTimeUs  int64   `json:"totalTimeUs"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	TotalCostUSD float64 `json:"totalCostUsd"`
	// WindowLostSpans is the spans of this project the span ledger counts as
	// lost before storage in the range, across all its operations. A lost span
	// leaves no stored record, so CallCount and StoredCount cannot show it.
	// Absent for a read over all projects or when the ledger read failed.
	WindowLostSpans *int64 `json:"windowLostSpans,omitempty"`
}

// TraceSearchFilter holds parameters for searching traces.
type TraceSearchFilter struct {
	ProjectID         int64
	Service           string
	Operation         string
	Status            string
	MinDurationUs     int64
	MinSpans          int
	RootOnly          bool
	SortErrorsFirst   bool
	ExcludeOperations []string
	// HasRoot keeps only traces with (true) or without (false) a root span.
	HasRoot *bool
	// HasOrphans keeps only traces with at least one orphan span.
	HasOrphans bool
	// Environment selects one environment's spans; production also selects the
	// spans that name none. "" reads every environment. ListTraceGroups fills it
	// from the context's environment scope.
	Environment string
	// Expr keeps traces holding a span that matches the filter model. Needs From.
	Expr   *filter.Expr
	From   time.Time
	To     time.Time
	Limit  int
	Offset int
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

// TraceGroupSummary holds aggregated metrics for a group of traces sharing the same root operation.
type TraceGroupSummary struct {
	Operation  string  `json:"operation"`
	Service    string  `json:"service"`
	Count      int64   `json:"count"`
	ErrorCount int64   `json:"errorCount"`
	ErrorRate  float64 `json:"errorRate"`
	P50Us      int64   `json:"p50Us"`
	P95Us      int64   `json:"p95Us"`
	P99Us      int64   `json:"p99Us"`
	// Set for status=error only: the newest trace of the group, and the span
	// operations that errored in its traces.
	ExampleTraceID  string           `json:"exampleTraceId,omitempty"`
	ErrorOperations []ErrorOperation `json:"errorOperations,omitempty"`
	// Source is SourceRollups when the counts are the root spans the writer
	// received, SourceSpans when they come from the stored root spans.
	Source string `json:"source"`
}

// ErrorOperation is a span operation that errored inside a trace group.
type ErrorOperation struct {
	Operation      string `json:"operation"`
	Service        string `json:"service"`
	Traces         int64  `json:"traces"`
	ExampleTraceID string `json:"exampleTraceId"`
}
