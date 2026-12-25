package repository

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/filter"
	"github.com/wiebe-xyz/spanbarn/internal/spanhist"
)

type Project struct {
	ID         int64     `json:"id"`
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	E2EEnabled bool      `json:"e2eEnabled"`
	CreatedAt  time.Time `json:"createdAt"`
	// OrganizationIDs lists, comma separated, the IamBarn organizations besides
	// the owner's that may read the project. Empty keeps it owner-only.
	OrganizationIDs string `json:"organizationIds"`
}

type User struct {
	ID           int64        `json:"id"`
	Username     string       `json:"username"`
	PasswordHash string       `json:"-"`
	E2EExpiresAt sql.NullTime `json:"e2eExpiresAt,omitempty"`
	CreatedAt    time.Time    `json:"createdAt"`
}

type APIKey struct {
	ID          int64        `json:"id"`
	ProjectID   int64        `json:"projectId"`
	Name        string       `json:"name"`
	KeyHash     string       `json:"-"`
	Scope       string       `json:"scope"`
	Environment string       `json:"environment"`
	LastUsedAt  sql.NullTime `json:"lastUsedAt"`
	CreatedAt   time.Time    `json:"createdAt"`
}

type Span struct {
	ID           int64     `json:"id"`
	ProjectID    int64     `json:"projectId"`
	TraceID      string    `json:"traceId"`
	SpanID       string    `json:"spanId"`
	ParentSpanID string    `json:"parentSpanId"`
	Name         string    `json:"name"`
	Service      string    `json:"service"`
	Resource     string    `json:"resource"`
	Kind         string    `json:"kind"`
	Status       string    `json:"status"`
	StartTimeUs  int64     `json:"startTimeUs"`
	DurationUs   int64     `json:"durationUs"`
	Attributes   string    `json:"attributes"`
	Events       string    `json:"events"`
	IngestedAt   time.Time `json:"ingestedAt"`
	// ExpiresAt, when non-nil, is the time after which the boring-span cleanup may
	// delete this span (set by classification for sampled-boring spans). Interesting
	// spans leave it nil and are removed by the aggregate-then-delete pass instead.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Durable marks a span of the first clean trace of its (project, operation)
	// hour. It carries no ExpiresAt, and retention copies it to error_samples at
	// the interesting cutoff so the trace outlives the raw span window.
	Durable bool `json:"durable,omitempty"`
	// SampleWeight is how many traces this span's trace stands for, as the
	// ingest trace buffer decided when it kept the trace. 0 means unknown: the
	// span was stored without a weight (before weights existed, or by an older
	// binary).
	SampleWeight int `json:"sampleWeight,omitempty"`
}

type Aggregate struct {
	ID        int64 `json:"id"`
	ProjectID int64 `json:"projectId"`
	// Environment is the deployment.environment of the spans the row sums, or
	// "" for spans that carry none, which read as production (#558).
	Environment   string    `json:"environment,omitempty"`
	Service       string    `json:"service"`
	Operation     string    `json:"operation"`
	Resource      string    `json:"resource"`
	Kind          string    `json:"kind"`
	Bucket        time.Time `json:"bucket"`
	Count         int64     `json:"count"`
	ErrorCount    int64     `json:"errorCount"`
	P50Us         int64     `json:"p50Us"`
	P95Us         int64     `json:"p95Us"`
	P99Us         int64     `json:"p99Us"`
	MaxUs         int64     `json:"maxUs"`
	SumDurationUs int64     `json:"sumDurationUs"`
	// WeightedCount is the sum of the sample weights of the spans with a known
	// weight, and WeightedSpans the number of those spans. Both read 0 for a
	// row written before the columns existed (NULL). WeightedCount is the
	// population estimate only when WeightedSpans equals Count; see
	// WeightedEstimate.
	WeightedCount int64 `json:"weightedCount,omitempty"`
	WeightedSpans int64 `json:"weightedSpans,omitempty"`
}

// WeightedEstimate returns the span population the row stands for, summed from
// the sample weights the trace buffer stamped. ok is false when any span of the
// row has no known weight: rows written before weights existed, spans from an
// older binary during a rollback, or a bucket that mixes both. The caller then
// falls back to scaling Count by the current sample ratio.
func (a Aggregate) WeightedEstimate() (n int64, ok bool) {
	return SpanWeights{Count: a.WeightedCount, Spans: a.WeightedSpans}.Estimate(a.Count)
}

// SpanWeights sums the sample weights of spans read straight from the spans
// table, the raw-span counterpart of an aggregate's weighted_count and
// weighted_spans. Count is the sum of the known weights and Spans the number
// of spans that carried one.
type SpanWeights struct {
	Count int64
	Spans int64
}

// Add folds in one span's sample weight. 0 means unknown and is not counted,
// so a set that mixes weighted and unweighted spans reports no estimate.
func (w *SpanWeights) Add(sampleWeight int) {
	if sampleWeight > 0 {
		w.Count += int64(sampleWeight)
		w.Spans++
	}
}

// Estimate returns the span population that total spans stand for. ok is
// false when any of them has no known weight; the caller then scales total by
// the current sample ratio.
func (w SpanWeights) Estimate(total int64) (n int64, ok bool) {
	if total == 0 || w.Spans != total {
		return 0, false
	}
	return w.Count, true
}

type SpanFilter struct {
	ProjectID   int64
	TraceID     string
	Service     string
	Operation   string
	Status      string
	MinDuration int64
	// MaxDuration bounds duration_us from above. Only the dashboard queries
	// apply it; 0 means no bound.
	MaxDuration       int64
	RootOnly          bool
	SortErrorsFirst   bool
	ExcludeOperations []string
	// HasRoot filters trace summaries on whether the trace holds a root span.
	// nil applies no filter. Summaries whose structure is not computed yet match
	// neither value.
	HasRoot *bool
	// HasOrphans keeps only traces with at least one orphan span.
	HasOrphans bool
	// Environment selects one environment's spans. production also selects the
	// spans that name none; "" and "all" select every span. Callers that build
	// the condition into Expr themselves leave it empty.
	Environment string
	// Expr is the attribute and column filter model (internal/filter). On a span
	// query it ANDs with the fields above. On a trace query a trace matches when
	// one of its spans satisfies the whole expression. A From bound is required
	// with it, so the scan stays inside a time window.
	Expr *filter.Expr
	// AttrKey and AttrValue restrict a trace summary read to the traces the
	// span attribute index lists for that value, in start order. The key must
	// be on the project's allow-list (ErrAttrNotIndexed otherwise).
	AttrKey   string
	AttrValue string
	// AttrEnvironment scopes the index lookup; production also takes rows
	// that name none. "" and "all" select every row.
	AttrEnvironment string
	From            time.Time
	To              time.Time
	// calc resolves the project's calculated fields in Expr. The query methods
	// of Repository set it; callers leave it alone.
	calc   filter.Resolver
	Limit  int
	Offset int
}

// RootSpanGroup holds per-operation aggregate stats computed from root spans.
type RootSpanGroup struct {
	Operation  string
	Service    string
	Count      int64
	ErrorCount int64
	Weights    SpanWeights
	Hist       spanhist.Hist // root durations, for percentiles in the service layer
}

type AggregateFilter struct {
	ProjectID int64
	// Environment selects one environment's rows. production also selects the
	// rows without one; "" and "all" select every row.
	Environment string
	Service     string
	Operation   string
	Kind        string
	From        time.Time
	To          time.Time
	Limit       int
	Offset      int
}

type PromptRecord struct {
	ID int64 `json:"id"`
	// SampleWeight is written with the record and summed by QueryPromptGroups.
	// Record reads leave it zero.
	SampleWeight          int       `json:"-"`
	ProjectID             int64     `json:"projectId"`
	TraceID               string    `json:"traceId"`
	SpanID                string    `json:"spanId"`
	ParentSpanID          string    `json:"parentSpanId"`
	Service               string    `json:"service"`
	Name                  string    `json:"name"`
	GenAISystem           string    `json:"genAiSystem"`
	Model                 string    `json:"model"`
	Temperature           *float64  `json:"temperature"`
	MaxTokens             *int64    `json:"maxTokens"`
	PromptBody            string    `json:"promptBody"`
	ResponseBody          string    `json:"responseBody"`
	InputTokens           int64     `json:"inputTokens"`
	OutputTokens          int64     `json:"outputTokens"`
	TotalTokens           int64     `json:"totalTokens"`
	CachedInputTokens     int64     `json:"cachedInputTokens"`
	ReasoningOutputTokens int64     `json:"reasoningOutputTokens"`
	CostUSD               float64   `json:"costUsd"`
	InputCostUSD          float64   `json:"inputCostUsd"`
	OutputCostUSD         float64   `json:"outputCostUsd"`
	DurationUs            int64     `json:"durationUs"`
	Status                string    `json:"status"`
	FinishReason          string    `json:"finishReason"`
	PromptTemplate        string    `json:"promptTemplate"`
	PromptHash            string    `json:"promptHash"`
	Outcome               string    `json:"outcome"`
	QualityScore          *float64  `json:"qualityScore"`
	FeatureFlagKey        string    `json:"featureFlagKey"`
	FeatureFlagVariant    string    `json:"featureFlagVariant"`
	StartTimeUs           int64     `json:"startTimeUs"`
	IngestedAt            time.Time `json:"ingestedAt"`
}

type PromptFilter struct {
	ProjectID    int64
	Service      string
	Name         string
	Model        string
	GenAISystem  string
	Status       string
	FinishReason string
	PromptHash   string
	MinDuration  int64
	From         time.Time
	To           time.Time
	Limit        int
	Offset       int
	// MaxBodyBytes bounds the prompt, response and template text a record read
	// holds; records past it keep everything but that text. 0 means no bound.
	MaxBodyBytes int
}

type TraceExclusion struct {
	ID        int64     `json:"id"`
	ProjectID int64     `json:"projectId"`
	Operation string    `json:"operation"`
	CreatedAt time.Time `json:"createdAt"`
}

// SLO is a service level objective: the share of total events that must be
// good over a rolling window. GoodFilter and TotalFilter are filter-model JSON
// (internal/filter) selecting the good events and all eligible events.
type SLO struct {
	ID          int64           `json:"id"`
	ProjectID   int64           `json:"projectId"`
	Name        string          `json:"name"`
	GoodFilter  json.RawMessage `json:"goodFilter"`
	TotalFilter json.RawMessage `json:"totalFilter"`
	Target      float64         `json:"target"`
	WindowDays  int             `json:"windowDays"`
	CreatedAt   time.Time       `json:"createdAt"`
}

// SLOBurnAlert fires when the burn rate over WindowMinutes reaches BurnRate.
// Webhook, email and cooldown mirror Alert. Firing is true between the
// crossing and the recovery.
type SLOBurnAlert struct {
	ID              int64        `json:"id"`
	SLOID           int64        `json:"sloId"`
	WindowMinutes   int          `json:"windowMinutes"`
	BurnRate        float64      `json:"burnRate"`
	WebhookURL      string       `json:"webhookUrl"`
	Email           string       `json:"email"`
	CooldownMinutes int          `json:"cooldownMinutes"`
	Enabled         bool         `json:"enabled"`
	Firing          bool         `json:"firing"`
	LastTriggeredAt sql.NullTime `json:"lastTriggeredAt"`
}

// SLOCount is the sample-ratio corrected good and total count of one bucket.
type SLOCount struct {
	SLOID       int64     `json:"sloId"`
	BucketStart time.Time `json:"bucketStart"`
	Good        int64     `json:"good"`
	Total       int64     `json:"total"`
}

type Alert struct {
	ID        int64 `json:"id"`
	ProjectID int64 `json:"projectId"`
	// Environment limits a span alert to one deployment environment. Empty
	// evaluates every environment of the service; production also counts the
	// rows that name none.
	Environment      string  `json:"environment"`
	Service          string  `json:"service"`
	Operation        string  `json:"operation"`
	Type             string  `json:"type"`
	Threshold        float64 `json:"threshold"`
	ComparisonWindow int     `json:"comparisonWindow"`
	ForMinutes       int     `json:"forMinutes"` // metric_threshold: how long the value has to stay over
	CooldownMinutes  int     `json:"cooldownMinutes"`
	WebhookURL       string  `json:"webhookUrl"`
	Email            string  `json:"email"`
	Enabled          bool    `json:"enabled"`
	// Metric-threshold fields (type == "metric_threshold"). MetricName is the
	// OTLP metric, MetricAgg one of rate/avg/p95/last, LabelFilters a JSON object
	// of attribute equality filters scoping which series the alert watches.
	MetricName      string       `json:"metricName"`
	MetricAgg       string       `json:"metricAgg"`
	LabelFilters    string       `json:"labelFilters"`
	LastTriggeredAt sql.NullTime `json:"lastTriggeredAt"`
	CreatedAt       time.Time    `json:"createdAt"`
}
