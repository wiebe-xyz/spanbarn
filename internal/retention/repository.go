package retention

import (
	"context"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/repository"
	"github.com/wiebe-xyz/spanbarn/internal/repository/engine"
)

// Repository defines the data-access methods the retention worker needs. It is
// the union of the phase interfaces below; the worker reaches each phase only
// through its own interface (see bind).
type Repository interface {
	SpanLifecycleRepo
	ExpiredRowsRepo
	SignalRetentionRepo
	RollupTierRepo
	ProjectCapRepo
	ShardRepo
	SpaceRepo
}

// SpanLifecycleRepo holds the span, trace summary, error sample and aggregate deletes of one cycle, the structure backfill and the aggregation read.
type SpanLifecycleRepo interface {
	CountSpansOlderThan(ctx context.Context, cutoff time.Time, limit int64) (int64, error)
	GetSpansForAggregation(cutoff time.Time, limit int) ([]repository.Span, error)
	DeleteSpansByMaxIDRefreshing(ctx context.Context, maxID int64) (int64, error)
	BackfillTraceStructure(ctx context.Context, max int64) (int64, bool, error)
	DeleteSpansOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredBoringSpans(ctx context.Context, now time.Time) (int64, error)
	DeleteExpiredTraceSummaries(ctx context.Context, now time.Time) (int64, error)
	DeleteTraceSummariesOlderThan(ctx context.Context, interestingCutoff, errorCutoff time.Time) (int64, error)
	InsertErrorSamples(spans []repository.Span) error
	DeleteErrorSamplesOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	PruneErrorExemplars(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteAggregatesOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// ExpiredRowsRepo holds the deletes of rows that carry their own expiry.
type ExpiredRowsRepo interface {
	DeleteExpiredE2EUsers(now time.Time) (int64, error)
	DeleteExpiredWebSessions(now time.Time) (int64, error)
	DeleteExpiredSpanLedger(now time.Time) (int64, error)
}

// SignalRetentionRepo holds the deletes for metrics, logs and prompt records.
type SignalRetentionRepo interface {
	DeleteMetricsOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteLogsOlderThan(ctx context.Context, cutoff, errorLogCutoff time.Time) (int64, error)
	DeletePromptRecordsOlderThanLimited(ctx context.Context, cutoff time.Time, max int64) (int64, bool, error)
}

// RollupTierRepo holds the compaction tier deletes and the watermarks that gate them.
type RollupTierRepo interface {
	DeleteMetricRollupsOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteMetricRollupsOlderThanLimited(ctx context.Context, cutoff time.Time, max int64) (int64, bool, error)
	DeleteCoarseRollupsOlderThanLimited(ctx context.Context, step int64, cutoff time.Time, max int64) (int64, bool, error)
	DeleteSpanRollupsOlderThanLimited(ctx context.Context, step int64, cutoff time.Time, max int64) (int64, bool, error)
	DeleteSpanEdgesOlderThanLimited(ctx context.Context, step int64, cutoff time.Time, max int64) (int64, bool, error)
	SpanRollupWatermark(ctx context.Context, step int64) (time.Time, bool, error)
	MetricRollupWatermark(ctx context.Context, step int64) (time.Time, bool, error)
}

// ProjectCapRepo holds the per-project trace caps and the setting that names them.
type ProjectCapRepo interface {
	GetSetting(key string) (string, error)
	ListProjectIDs() ([]int64, error)
	EvictProjectTracesOlderThan(ctx context.Context, projectID int64, cutoff time.Time) (int64, error)
	ProjectNonErrorTraceCountCutoff(ctx context.Context, projectID int64, keepN int) (time.Time, bool, error)
	DeleteProjectLogsOlderThan(ctx context.Context, projectID int64, cutoff time.Time) (int64, error)
}

// ShardRepo holds the time-shard file expiry and the retirement of whole shard
// files under disk pressure. A repository without shards answers with nothing
// to do.
type ShardRepo interface {
	ExpireShards(ctx context.Context, now time.Time, c repository.ShardCutoffs) (repository.ShardExpiry, error)
	RetireOldestShard(ctx context.Context, now, errorLogCutoff time.Time) (int64, bool, error)
	RetiringShardBytes(ctx context.Context) (int64, error)
}

// SpaceRepo measures the volume the database lives on.
type SpaceRepo interface {
	DBSpace(ctx context.Context, dbPath string) (engine.Space, error)
}

// repoPhases is the worker's view of one repository, one interface per phase.
type repoPhases struct {
	spans   SpanLifecycleRepo
	expired ExpiredRowsRepo
	signals SignalRetentionRepo
	rollups RollupTierRepo
	caps    ProjectCapRepo
	shards  ShardRepo
	space   SpaceRepo
}

// bind points the worker at repo and gives each phase its own narrow view of it.
func (w *RetentionWorker) bind(repo Repository) {
	w.repo = repo
	w.phases = repoPhases{spans: repo, expired: repo, signals: repo, rollups: repo, caps: repo, shards: repo, space: repo}
}
