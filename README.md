# SpanBarn

Self-hosted telemetry aggregator. Lightweight OTLP-compatible tracing with intelligent span retention.

> Part of the Barn family: [BugBarn](https://github.com/wiebe-xyz/bugbarn) (errors), [FunnelBarn](https://github.com/wiebe-xyz/funnelbarn) (analytics), **SpanBarn** (traces).

## What it does

SpanBarn collects distributed traces from your applications and gives you performance visibility without the operational overhead of Jaeger, Tempo, or Datadog.

**Smart retention**: spans are kept for a configurable window (default: 48 hours), which sizes the database. Uneventful spans are dropped much sooner (default: 30 minutes); error and slow spans are kept for the full window. After that, SpanBarn aggregates into per-route/per-operation latency percentiles (p50, p95, p99), throughput, and error rates — kept for 30 days.

This gives you:
- **Recent debugging**: full traces for the last 72 hours to investigate live issues
- **Long-term trends**: aggregated latency/throughput/error-rate timeseries per service, route, operation, and dependency
- **Error forensics**: detailed error spans kept with full context regardless of age
- **Dependency visibility**: S3, database, HTTP, gRPC call performance broken down by target

## Quick start

### Docker Compose

```bash
curl -O https://raw.githubusercontent.com/wiebe-xyz/spanbarn/main/docker-compose.yml
docker compose up
```

Open `http://localhost:3000` and log in with `admin` / `admin`.

### Send your first span

```bash
curl -X POST http://localhost:8080/api/v1/spans \
  -H "Content-Type: application/json" \
  -H "X-SpanBarn-Api-Key: local-dev-key" \
  -d '{
    "spans": [{
      "traceId": "abc123",
      "spanId": "def456",
      "name": "GET /api/users",
      "service": "api",
      "startTime": 1714000000000,
      "duration": 42000,
      "status": "ok",
      "attributes": {
        "http.method": "GET",
        "http.route": "/api/users",
        "http.status_code": 200
      }
    }]
  }'
```

### OTLP-compatible ingest

SpanBarn accepts OTLP/HTTP on `/v1/traces`, so any OpenTelemetry SDK can export directly:

```bash
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:8080
export OTEL_EXPORTER_OTLP_HEADERS="x-spanbarn-api-key=local-dev-key"
```

#### HTTP vs gRPC

The OpenTelemetry spec defines two equivalent transports for OTLP:

| | OTLP/HTTP (port 4318) | OTLP/gRPC (port 4317) |
|---|---|---|
| **Protocol** | HTTP/1.1 | HTTP/2 |
| **Encoding** | Protobuf or JSON | Protobuf only |
| **Proxy support** | Works through any reverse proxy | Requires HTTP/2-aware proxy |
| **SDK support** | All OTel SDKs | All OTel SDKs |

SpanBarn serves both. OTLP/HTTP is on the main listener (`/v1/traces`, `/v1/metrics`, `/v1/logs`) and works behind Caddy, Nginx and standard load balancers without extra configuration. OTLP/gRPC listens on `SPANBARN_GRPC_ADDR` (default `:4317`, empty disables it). The payload is the same protobuf messages on both, and the JSON encoding on HTTP makes debugging easier (pipe requests through `jq`, inspect in browser dev tools).

Both content types are supported:
- `application/x-protobuf` (default) — binary protobuf, used by most SDKs
- `application/json` — JSON encoding via protojson, useful for debugging and `curl`

The response format is content-negotiated via the `Accept` header.

#### Compression and request size

Both transports accept gzip, as the OTLP spec requires. On HTTP, send `Content-Encoding: gzip` (`identity` or no header means uncompressed; any other encoding gets `415`). On gRPC, use the `gzip` compressor.

`SPANBARN_MAX_BODY_BYTES` (default 4 MiB) caps an export on both transports. It applies to the bytes on the wire and again to the decompressed size, so a small compressed body cannot inflate past it. An export over the limit gets `413` on HTTP and `RESOURCE_EXHAUSTED` on gRPC. OTLP exporters treat both as non-retryable and drop the batch, so keep the SDK's `max_export_batch_size` small enough that a batch stays under the limit.

## SDKs

Lightweight SDKs that add zero-to-minimal overhead. Each SDK supports both the native SpanBarn protocol and OTLP export.

| Language | Package | Status |
|----------|---------|--------|
| JavaScript/TypeScript | `@spanbarn/js` | Available |
| Go | `github.com/wiebe-xyz/spanbarn-go` | Available |
| Python | `spanbarn` | Available |

### JavaScript SDK (Node.js + Browser)

```typescript
import { SpanBarn } from '@spanbarn/js';

const sb = SpanBarn.init({
  endpoint: 'https://spanbarn.example.com',
  apiKey: 'your-key',
  service: 'my-api',
});

// Automatic instrumentation (Node.js)
sb.instrument({ http: true, fetch: true, pg: true, redis: true });

// Manual spans
const span = sb.startSpan('process-payment');
try {
  await processPayment();
  span.ok();
} catch (err) {
  span.error(err);
  throw err;
} finally {
  span.end();
}
```

### Go SDK

```go
import sb "github.com/wiebe-xyz/spanbarn-go"

func main() {
    sb.Init(sb.Config{
        Endpoint: "https://spanbarn.example.com",
        APIKey:   "your-key",
        Service:  "my-api",
    })
    defer sb.Shutdown()

    ctx, span := sb.Start(ctx, "handle-request")
    defer span.End()
}
```

### Python SDK

```python
from spanbarn import SpanBarn

sb = SpanBarn(
    endpoint="https://spanbarn.example.com",
    api_key="your-key",
    service="my-api",
)

with sb.span("process-order") as span:
    span.set_attribute("order.id", order_id)
    process_order(order_id)
```

## CLI

```bash
# Start the server
spanbarn

# Manage users
spanbarn user create --username=admin --password=secret

# Manage projects
spanbarn project create --name=my-app

# Keep every trace of a project (1 in N; 0 returns to the defaults).
# Writes the trace buffer ratio and the boring-span ratio together.
spanbarn project set my-app --trace-ratio=1

# Keep every trace whose root operation is NAME, whatever the project's ratio.
# Writes the trace buffer's per-operation key only; 0 removes it.
spanbarn project set my-app --trace-ratio=1 --op=boot.check-in

# Delete a project's logs after H hours, error-trace logs included (0 removes the cap).
spanbarn project set my-app --log-retention-hours=168

# Manage API keys (scope: ingest | read | full)
spanbarn apikey create --project=my-app --scope=ingest
spanbarn apikey create --project=my-app --name=cli --scope=read
```

## sb — query CLI

`sb` is a standalone client for reading telemetry programmatically. Output is
JSON by default (pipe it to `jq`, or to an agent); add `--output table` for a
human view, or run `sb tui` for an interactive trace/error explorer.

### Install

```bash
# Debian/Ubuntu (APT)
apt install spanbarn-cli        # installs /usr/bin/sb

# macOS (Homebrew)
brew install webwiebe/spanbarn/sb

# From source
go install github.com/wiebe-xyz/spanbarn/cmd/sb@latest
```

### Usage

```bash
# Authenticate — pick one:
sb login --url https://spanbarn.example.com --api-key KEY        # read-scoped API key
sb login --url https://spanbarn.example.com --oidc               # IamBarn SSO (approve in browser)
sb login --url https://spanbarn.example.com \
  --client-id IMC_ID --client-secret SECRET                      # IamBarn M2M (agents/CI)
sb login --url https://spanbarn.example.com --username admin     # local password (prompts)

# Pin a project for the current directory (writes .spanbarn.json)
sb init --project my-app

# Find problematic flows and error traces, then drill in
sb flows --errors                       # flows grouped by root op, with error/latency stats
sb traces --errors --service api        # error traces for a service
sb trace <traceId>                      # full span tree
sb logs --trace-id <traceId>            # correlated logs

# Performance and samples
sb services                             # per-service error rate + p50/p95/p99
sb deps                                 # service dependency graph
sb database                             # aggregated DB query patterns
sb prompts                              # LLM/prompt samples (and `sb prompts detail --name N`)
sb metrics names                        # OTLP metric names (and `sb metrics series --name N`)

# Alerts (session login, or an IamBarn M2M client with the owner role in the owner organization)
sb alerts list --project my-app
sb alerts create --project my-app --metric db.sql.connection.wait --agg rate \
  --threshold 0 --for 10 --label db.pool=rw          # fires when the series stay over for 10 minutes
sb alerts delete --project my-app <alert id>        # refuses an id of another project

# Interactive explorer (errors first; press 'a' to toggle all, enter to drill in)
sb tui
```

An M2M token reads every route a read key reads (role owner, organization_admin or operator in the owner organization) and changes alerts only with the `owner` role; each change logs the client id. A metric alert has no name and no group-by, so watch one value of a label per alert (`--label db.pool=rw`).

Config lives at `~/.config/spanbarn/cli.json` (override with `SB_CONFIG`). The
per-directory `.spanbarn.json` (`{"project":"slug"}`) is discovered by walking
up from the current directory, so a checked-in file points the CLI at the right
project automatically.

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `SPANBARN_ADDR` | `:8080` | Listen address |
| `SPANBARN_PUBLIC_URL` | `https://spanbarn.wiebe.xyz` | Canonical dashboard URL for links. The setup guide names the requesting host instead when it is a branded `sb.` alias |
| `SPANBARN_DB_PATH` | `.data/spanbarn.db` | SQLite database path |
| `SPANBARN_SPOOL_DIR` | `.data/spool` | Ingest write-ahead spool |
| `SPANBARN_API_KEY` | | Static ingest API key |
| `SPANBARN_API_KEY_SHA256` | | Pre-hashed API key |
| `SPANBARN_ADMIN_USERNAME` | | Dashboard login username |
| `SPANBARN_ADMIN_PASSWORD` | | Dashboard login password |
| `SPANBARN_SESSION_TTL_SECONDS` | `43200` | Absolute session cap (12h); OIDC sessions additionally track the ~15m access token via refresh |
| `SPANBARN_OIDC_ORGANIZATION_ID` | unset | IamBarn organization id allowed to sign in, or several separated by commas. Needs an owner, organization_admin or operator role in it. Unset refuses every OIDC sign-in |
| `SPANBARN_OIDC_EXTRA_ORGANIZATION_IDS` | unset | More IamBarn organization ids allowed to sign in, comma separated, on top of `SPANBARN_OIDC_ORGANIZATION_ID` (the e2e organization). Plain config, not a secret. Same role requirement |
| `SPANBARN_OIDC_REFRESH_GRACE_SECONDS` | `3600` | Stale-serve ceiling while IamBarn refresh fails transiently |
| `SPANBARN_E2E_ENABLED` | `false` | Open the e2e session endpoint (never in production) |
| `SPANBARN_TRUSTED_PROXIES` | | CIDRs allowed to assert X-Forwarded-Proto; unset outside dev assumes upstream TLS |
| `SPANBARN_MAX_BODY_BYTES` | `4194304` | Max ingest body (4 MiB), on the wire and decompressed; also the gRPC max message size |
| `SPANBARN_MAX_SPOOL_BYTES` | | Spool backpressure limit |
| `SPANBARN_RETENTION_FULL_HOURS` | — | **Obsolete and ignored.** Logs a warning if set. Uninteresting spans now expire via `SPANBARN_BORING_RETENTION_MINUTES`. |
| `SPANBARN_RETENTION_INTERESTING_HOURS` | `48` | Hours to keep spans (2 days). This is the window spans are actually deleted on, so it sizes the database. |
| `SPANBARN_BORING_RETENTION_MINUTES` | `30` | Minutes to keep uninteresting (non-error, non-slow) spans; `0` or less uses the default |
| `SPANBARN_RETENTION_AGGREGATED_DAYS` | `30` | Days to keep aggregates |
| `SPANBARN_RETENTION_ERROR_DAYS` | `90` | Days to keep error samples |
| `SPANBARN_RETENTION_ERROR_EXEMPLAR_DAYS` | `30` | Days to keep one error trace per (service, operation, UTC day) after the error samples around it are deleted |
| `SPANBARN_RETENTION_SLOW_SAMPLE_TRACES` | `10` | Traces per (project, service, operation) and ingest hour whose spans are copied to error samples for being slow alone. Errors and durable spans are always copied |
| `SPANBARN_METRICS_RETENTION_DAYS` | `7` | Days to keep raw metric points. Raw points are only read for ranges ≤ 6h; longer ranges read rollups. |
| `SPANBARN_METRIC_ROLLUP_RETENTION_DAYS` | `2` | Days to keep 5-minute rollups (see [Rollup tiers](#rollup-tiers)) |
| `SPANBARN_METRIC_ROLLUP_HOURLY_DAYS` | `30` | Days to keep hourly rollups |
| `SPANBARN_METRIC_ROLLUP_DAILY_DAYS` | `365` | Days to keep daily rollups |
| `SPANBARN_METRIC_ROLLUP_WEEKLY_DAYS` | `730` | Days to keep weekly rollups |
| `SPANBARN_METRIC_ROLLUP_MONTHLY_DAYS` | `0` | Days to keep monthly rollups; `0` keeps them indefinitely |
| `SPANBARN_SPAN_ROLLUPS` | `true` | Write span rollups (see [Span rollups](#span-rollups)) |
| `SPANBARN_SPAN_ROLLUP_MAX_NAMES` | `300` | Span names kept per service per hour; the rest count as `~other` |
| `SPANBARN_SPAN_ROLLUP_MAX_SERVICES` | `200` | Services kept per project per hour; the rest count as `~other` |
| `SPANBARN_SPAN_ROLLUP_HTTP_STATUS` | `true` | Split root span rows by response code; `false` writes 0 and keeps the key |
| `SPANBARN_SPAN_ROLLUP_READS` | `auto` | `auto` reads dashboard cards, trace groups, services, operation timeseries, the service map and dependencies from span rollups and span edges where they cover the range; `off`, `0`, `false` or `no` reads raw spans and aggregates |
| `SPANBARN_SPAN_EDGE_MAX_TARGETS` | `200` | Call targets kept per service per hour in span edges; the rest count as `~other` |
| `SPANBARN_SPAN_ROLLUP_5M_HOURS` | `72` | Hours to keep 5-minute span rollups |
| `SPANBARN_SPAN_ROLLUP_HOURLY_DAYS` | `30` | Days to keep hourly span rollups |
| `SPANBARN_SPAN_ROLLUP_DAILY_DAYS` | `400` | Days to keep daily span rollups |
| `SPANBARN_ROLLUP_COMPACT_BUCKETS_PER_PASS` | `12` | Target buckets each tier compacts per pass |
| `SPANBARN_ROLLUP_COMPACT_ENABLED` | `1` | Set to `0` to stop compaction without a rollback. The coarse tiers stop growing and retention holds every tier, since nothing advances the watermark. |
| `SPANBARN_SHARDS` | `0` | Writes logs, metrics and prompt records to time-shard files under `$SPANBARN_DB_PATH.d`. Leave off for now: the dashboard does not read shards yet and shard files do not expire yet (see `specs/002-temporal-sharding/design.md`). |
| `SPANBARN_RETENTION_DISK_ELEVATED_PCT` | `75` | Volume-used % at which retention halves its raw-telemetry windows (see [Disk-headroom guard](#disk-headroom-guard)) |
| `SPANBARN_RETENTION_DISK_CRITICAL_PCT` | `90` | Volume-used % at which retention quarters its raw-telemetry windows |
| `SPANBARN_INGEST_REJECT_DISK_PCT` | `95` | Volume-used % at which telemetry ingest returns 503; `0`/`100` disables |
| `SPANBARN_SPAN_LEDGER_RECHECK_MINUTES` | `15` | Minutes the span ledger watch waits after first seeing loss in a bucket before it reads the bucket again; loss still there is logged at error level with both counts, `0` logs at the first read |
| `SPANBARN_RETENTION_DISK_TARGET_PCT` | `70` | Volume-used % the emergency eviction loop reclaims back down to |
| `SPANBARN_DB_BALLAST_MB` | `256` | Reserved disk space released so a full volume can delete its way out; `0` disables |
| `SPANBARN_TRACE_BUFFER_MIN_TRACES_PER_HOUR` | `1` | Traces per project and root operation per hour the trace buffer keeps whatever the sample ratio says, so a daily job is stored. `0` disables. Traces whose root span exceeds `SPANBARN_SLOW_THRESHOLD_MS` are always kept. |
| `SPANBARN_TRACE_BUFFER_MAX_SPANS` | `50000` | Spans the tail-sampling trace buffer holds across all in-flight traces. Above it the buffer sheds traces sampling would discard anyway; if `trace_buffer_spans_lost_total` is climbing, or `spanbarn.trace_buffer.fill` stays near 1 (the buffer then warns after 10 minutes at the cap), this is too small for your span rate. `0` uncaps it (unbounded memory — dev only). |
| `SPANBARN_TRACE_BUFFER_TTL_SECONDS` | `600` | How long a trace whose root span never arrives is buffered before its sampling decision. It is also how long a decision is remembered for spans that arrive after it. |
| `SPANBARN_TRACE_BUFFER_ROOT_GRACE_SECONDS` | `30` | How long after its root span arrives a trace is decided. Spans that arrive later follow the decision. `0` makes every trace wait the TTL. |
| `SPANBARN_SLOW_THRESHOLD_MS` | `500` | Slow span threshold (ms) |
| `SPANBARN_QUERY_TIMEOUT_SECONDS` | `30` | Query timeout for dashboard queries |
| `SPANBARN_AGGREGATION_INTERVAL` | `1m` | Aggregation bucket size |
| `SPANBARN_METRIC_REPEAT_HEARTBEAT_SECONDS` | `300` | A cumulative sum or histogram stream whose point repeats the previous one is written to the raw metrics table once per this many seconds; the last repeat is written just before the stream changes, so rates stay exact. Rollups still see every point. `0` writes every point. |
| `SPANBARN_ALLOWED_ORIGINS` | (empty) | CORS origins (CSV) for the dashboard API and the session-authed `/api/v1/telemetry` and `/api/v1/client-errors`. Empty sends no CORS headers there. `/v1/traces` and `/api/v1/spans` allow any origin regardless |
| `SPANBARN_SELF_ENDPOINT` | | Self-reporting endpoint |
| `SPANBARN_SELF_API_KEY` | | Self-reporting API key |
| `SPANBARN_ENVIRONMENT` | | Deployment environment tag (e.g. `production`) |
| `SPANBARN_MODE` | `standalone` | `standalone`: one process does everything. `writer` and `reader`: the split used in the k8s deploy, joined by a Redis write queue. `ingest`: legacy forwarder to a writer over HTTP. Any other value stops the process at start. See [Architecture](#architecture) |
| `SPANBARN_REDIS_QUEUE_URL` | | Redis used as the write queue (required for `writer` and `reader`; separate from `SPANBARN_REDIS_URL`) |
| `SPANBARN_QUEUE_STALL_MS` | `30000` | A queue Redis round trip (retries included) slower than this within an hour files one ERROR (one per hour per pod); below it the client only counts, so a stall the retries absorb files nothing |
| `SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR` | `10` | More queue timeouts than this within an hour file one ERROR (same cap) |
| `SPANBARN_WRITER_URL` | | Writer pod URL (required when `SPANBARN_MODE=ingest`) |
| `SPANBARN_ADMIN_PASSWORD_BCRYPT` | | Pre-hashed bcrypt password for the admin user |
| `SPANBARN_REDIS_URL` | | Redis URL for distributed rate limiting and caching |
| `SPANBARN_CACHE_TTL_SECONDS` | `60` | Dashboard query cache lifetime |
| `SPANBARN_API_RATE_PER_MINUTE` | | API requests per minute per IP |
| `SPANBARN_INGEST_RATE_PER_MINUTE` | | Ingest requests per minute per client IP (all API keys behind one IP share the budget) |
| `SPANBARN_LOGIN_RATE_PER_MINUTE` | | Login attempts per minute per IP |
| `SPANBARN_METRICS_TOKEN` | | Bearer token to protect the `/metrics` endpoint |
| `SPANBARN_BUGBARN_ENDPOINT` | | BugBarn endpoint for error forwarding |
| `SPANBARN_BUGBARN_API_KEY` | | BugBarn API key |
| `SPANBARN_FUNNELBARN_ENDPOINT` | | FunnelBarn endpoint for analytics forwarding |
| `SPANBARN_FUNNELBARN_API_KEY` | | FunnelBarn API key |
| `SPANBARN_FUNNELBARN_PROJECT` | | FunnelBarn project slug |
| `SPANBARN_BRANDTRACE_SITE_KEY` | | Public BrandTrace site key; empty leaves the page tracker off |
| `SPANBARN_BRANDTRACE_SDK_URL` | `https://brandtrace.net/sdk.js` | Hosted BrandTrace SDK |

### Rollup tiers

Metric rollups are kept at five resolutions. The ingest accumulator writes
5-minute buckets keyed by the full attribute set, and the writer's compactor
merges each tier into the next one, oldest closed bucket first: 5m into 1h, 1h
into 1d, 1d into 1w, 1w into 1mo.

| tier | default window | setting |
|---|---|---|
| 5 minutes | 2 days | `SPANBARN_METRIC_ROLLUP_RETENTION_DAYS` |
| hourly | 30 days | `SPANBARN_METRIC_ROLLUP_HOURLY_DAYS` |
| daily | 365 days | `SPANBARN_METRIC_ROLLUP_DAILY_DAYS` |
| weekly | 730 days | `SPANBARN_METRIC_ROLLUP_WEEKLY_DAYS` |
| monthly | kept | `SPANBARN_METRIC_ROLLUP_MONTHLY_DAYS` (`0` keeps all) |

Two things shrink a tier as it climbs the ladder. Twelve 5-minute buckets become
one hour, and volatile attributes are dropped at each step, so series that
differed only by `service.version`, `service.instance.id` or the host merge into
one. The second effect is the larger one in practice: production carried 10,483
attribute sets for a single metric because every deploy minted new series, which
is how the 5-minute tier reached 3.7 GB, 76% of the database. Raw request paths
are dropped from the daily tier upwards for the same reason. Both lists can be
overridden with the settings `metrics.rollup_drop_attrs.hourly` and
`metrics.rollup_drop_attrs.daily`.

Counters and histograms merge as per-bucket increases. Each source series is
differenced against its own previous bucket before the series are added together,
and the coarse row stores the previous coarse bucket's total plus that increase.
A deploy that replaces one instance series with another therefore reads as
continuous, where adding running totals together would show a drop and be taken
for a counter reset.

**A tier is deleted only as far as it has been compacted into the tier above.**
The compactor records that point per tier, and retention will not cross it at any
pressure level, so a stalled compactor delays cleanup while the data waits.

Queries pick their own resolution: ranges up to 6h read raw data points, then 5m
up to two days, hourly to a month, daily to a year, and weekly or monthly beyond
that, falling back to the next coarser tier when the finer one has already been
compacted away. `GET /api/v1/metrics/series` reports what it used as
`step_seconds`, and the metrics page labels the chart with it.

### Span rollups

`span_rollups` counts every span that reaches the writer, before the boring-span
sampler decides what is stored, keyed by project, service, span name, kind, whether the
span is a root, status (`ok`, `error` or `unset`) and, for root spans only,
the HTTP response code (0 when there is none). Each row holds the count,
the sample-weight sums, the duration sum, min and max, and a quarter-octave
duration histogram that merges exactly, so percentiles can be read for any range
of buckets. Buckets go by arrival time.

The writer folds spans in memory and adds them to the 5-minute rows every 30
seconds. A restart loses at most one flush. A compactor then builds hourly rows
from closed 5-minute buckets and daily rows from closed hours, and retention
deletes a tier only as far as it was compacted, as for metric rollups. An hour
with a 5-minute bucket that holds no rows, or a day with such an hour, is not
compacted, so a gap stays visible in the coarser tier.

| tier | default window | setting |
|---|---|---|
| 5 minutes | 72 hours | `SPANBARN_SPAN_ROLLUP_5M_HOURS` |
| hourly | 30 days | `SPANBARN_SPAN_ROLLUP_HOURLY_DAYS` |
| daily | 400 days | `SPANBARN_SPAN_ROLLUP_DAILY_DAYS` |

Disk pressure shortens the 5-minute tier, down to 6 hours. A service with more
than `SPANBARN_SPAN_ROLLUP_MAX_NAMES` span names in an hour, or a project with
more than `SPANBARN_SPAN_ROLLUP_MAX_SERVICES` services, counts the overflow
under `~other`, which keeps a high-cardinality name such as a raw URL from
growing the table without bound.

Dashboard cards over windows longer than an hour, and trace groups over an hour
or more, read the rollups when the rollups hold the whole range
(`SPANBARN_SPAN_ROLLUP_READS=auto`). Whole days and hours come from the coarse
tiers and the edges from 5-minute rows; a range that starts before the oldest
5-minute row reads raw spans for all of it, so one result never mixes the two.
A duration band reads the rollups only when its bounds sit on heatmap bucket
edges, which is what brushing the heatmap produces, and a status filter only
when it is `ok`, `error` or `unset`. Grouping by HTTP status reads them only for
root spans while `SPANBARN_SPAN_ROLLUP_HTTP_STATUS` is on. Error trace groups
and a minimum duration always read raw spans.

The services list over an hour or more, and an operation's timeseries with
chart buckets of 5 minutes or more, read the rollups too, and otherwise the
per-minute aggregates. A timeseries request without `interval` gets the
dashboard's bucket width for its window, and the operation `*` charts every
operation of the service. The operations list stays on the aggregates: it
splits each operation by resource (route, statement, tool or model), which the
rollups do not keep.

A bucket that holds no rows inside a range is a gap: no writer rolled spans up
then, for example while an older version ran. Every read checks each bucket of
its range across all projects, and a gap sends the whole read to raw spans or
aggregates. Buckets that started less than two minutes ago are not checked yet,
because the writer flushes every 30 seconds. On an install where no project
receives a span for five minutes, that quiet bucket also reads as a gap.

Rollups count every span the writer received, with sample weights applied;
raw spans count only what was stored, and aggregates estimate received spans
from sample rates. Each dashboard, trace group, services and timeseries
response says which in `source` (`rollups`, `spans` or `aggregates`), and the
UI labels the count "received spans", "stored spans" or "estimated spans".

### Span edges

`span_edges` counts calls between a service and what it calls, in the same
5-minute, hourly and daily tiers as `span_rollups`, written in the same flush
and compacted and deleted with them. A row is keyed by project, calling
service, target and target type, and holds the same counts, weight sums and
duration histogram. A client span that names a target in its attributes
(`db.system`, `peer.service`, `rpc.service`, `messaging.system`, an HTTP host
and so on) is a call to that target. A span whose parent in the same batch
belongs to another service is a call from the parent's service, with target
type `service`, timed by the parent span.

Every 5-minute bucket the writer saw spans in gets a marker row with an empty
target, so a bucket without edges reads as quiet and a bucket without a marker
reads as a gap. A service calling more than `SPANBARN_SPAN_EDGE_MAX_TARGETS`
targets in an hour counts the overflow under `~other`.

The service map and the dependencies list over an hour or more read nodes from
`span_rollups` and calls from `span_edges` when both hold the whole range, and
say so in `source`. Shorter ranges, and ranges that start before the oldest
edge, read raw spans. With a service filter, the edges keep the calls from that
service into other services; the raw read loses them, because the filter drops
the other service's spans.

### Disk-headroom guard

Retention windows are a clock, but a disk is a budget. When ingest volume rises,
a fixed window silently stops fitting on the volume — and once SQLite reports
`database or disk is full`, *every* write fails at once, including the
`web_sessions` insert that logging in depends on. Worse, that state cannot
recover in place: freeing rows needs space to commit the delete.

So retention also watches size. Each cycle it samples how full the database's
volume is and, past the watermarks above, shortens its **raw telemetry** windows
(spans, boring spans, metrics, logs and the 5-minute rollup tier) to 1/2
(elevated) or 1/4 (critical) of their configured values, with floors so no window
ever collapses to zero. Aggregates, error samples, error logs and the coarse
rollup tiers are deliberately never shortened: they are what the product is for,
they are small per unit time, and an operator investigating the incident that
caused the pressure must still find the evidence. Shortening the 5-minute tier
gives up resolution while the hourly tier and above keep the history, and the
compaction watermark still bounds what may go.

If the volume climbs past `SPANBARN_INGEST_REJECT_DISK_PCT` anyway, telemetry
ingest starts answering `503` with `Retry-After` (and `Unavailable` on the OTLP
gRPC surface). This is deliberately asymmetric: **telemetry is refused, the
control plane is not.** Dropping spans is cheap and recoverable; losing the
dashboard and login — which is what `SQLITE_FULL` does, since it fails the
`web_sessions` insert too — is neither. The gate sits behind auth so it never
leaks capacity state to anonymous callers, and it fails open when the volume
cannot be measured.

Shortened windows are still only a multiplier on a *duration*, though, and the
thing that has to be bounded is a *size*. If ingest volume rises enough, even a
quartered window does not fit. So past the critical watermark retention stops
guessing and closes the loop: it evicts the oldest raw telemetry, re-measures,
halves the window again, and repeats until the volume is back under
`SPANBARN_RETENTION_DISK_TARGET_PCT` or it hits a 15-minute floor. Reaching the
floor without fitting is logged as an error — at that point ingest is outrunning
eviction, which is a capacity problem, not a retention one.

The full ladder, then:

| volume used | behaviour |
|---|---|
| < 75% | configured retention windows; ballast held |
| ≥ 75% | raw-telemetry windows halved |
| ≥ 90% | windows quartered **and** evict oldest until back under 70% |
| ≥ 95% | telemetry ingest refused (`503`); dashboard and login unaffected |
| 100% | ballast released, emergency eviction, writes requeued not dropped |

Retention also re-checks every 30s instead of every 5 minutes while the volume
is critical: five minutes is fine when there is room, and most of the remaining
margin when there is not.

### Surviving a volume that does fill

A disk that reaches 100% cannot delete its way out. Committing a `DELETE` is
itself a write, so retention deadlocks exactly when it is needed, and the
database stays wedged until someone rebuilds it by hand. That is not a
hypothetical: it is what kept production down, unnoticed, for 26 days.

So SpanBarn buys a way out in advance. `SPANBARN_DB_BALLAST_MB` reserves a file
next to the database that exists only to be surrendered — deleting it is a
metadata operation that succeeds even at 100% full, and it hands retention
exactly the room it needs to commit the deletes that reclaim real space. The
reserve is re-taken once usage is back under target, so the next emergency has
a way out too. It is written with real bytes, not `ftruncate`: a sparse file
reserves nothing and would free nothing.

The write path cooperates. A `SQLITE_FULL` error is no longer retried five times
and then dead-lettered — that spends seconds failing and then discards the very
batch that would have been written a moment later. It is detected on the first
attempt, the batch goes back on the Redis queue, and the worker backs off while
retention digs out.

Two properties worth knowing:

- **Freelist pages count as free.** Pages on SQLite's freelist are used bytes on
  the filesystem but writable space to the database. A 5 GB file that is 4 GB
  freelist has plenty of room; counting it as full would pin the guard on
  permanently.
- **`auto_vacuum` must be `INCREMENTAL`.** With `auto_vacuum=NONE`, deleted
  pages are never returned to the filesystem, so retention frees rows but never
  frees disk — the failure mode this guard exists to prevent. The worker logs a
  warning once per process if it finds `NONE`; fix it with
  `PRAGMA auto_vacuum=INCREMENTAL; VACUUM;`.

## Architecture

`SPANBARN_MODE` selects what a process does. The default, `standalone`, runs
everything below in one process and needs no Redis; Docker Compose and small
installs use it. The k8s deploy splits it in two:

- `reader` accepts OTLP, serves the read-only dashboard API and publishes
  batches to the Redis write queue. It opens SQLite read-only.
- `writer` drains the queue, is the only process that writes SQLite, runs
  retention and aggregation, and serves the full API.

Both mount the same data volume. The diagram shows the `standalone` flow.

```
SDK/OTLP → POST /v1/traces or /api/v1/spans
                    │
                    ▼
            ┌──────────────┐
            │  Ingest HTTP  │  ← non-blocking, in-memory queue
            └──────┬───────┘
                   │ async batch write
                   ▼
            ┌──────────────┐
            │  NDJSON Spool │  ← durable append-only WAL
            └──────┬───────┘
                   │ 1-second tick
                   ▼
            ┌──────────────┐
            │   Worker      │  ← decode, normalize, enrich
            └──────┬───────┘
                   │
                   ▼
            ┌──────────────┐
            │   SQLite DB   │  ← full spans + aggregated metrics
            └──────────────┘
                   │
                   │ retention worker (periodic)
                   ▼
            ┌──────────────────────────────────────┐
            │  Aggregate old spans → timeseries     │
            │  Keep error/slow samples              │
            │  Drop uneventful spans                │
            └──────────────────────────────────────┘
```

## Data model

### Spans table (recent, full fidelity)
- `trace_id`, `span_id`, `parent_span_id`
- `service`, `operation`, `resource` (e.g. route, query)
- `start_time`, `duration_us`
- `status` (ok, error, unset)
- `kind` (server, client, internal, producer, consumer)
- `attributes` (JSONB)
- `events` (JSONB — logs, exceptions attached to span)
- `project_id`, `ingested_at`

### Aggregates table (long-term)
- `service`, `operation`, `resource`
- `bucket` (timestamp truncated to interval)
- `count`, `error_count`
- `p50_us`, `p95_us`, `p99_us`, `max_us`
- `sum_duration_us` (for mean calculation)

### Error samples table (medium-term)
- Same as spans but only error, slow and durable spans
- Kept for `SPANBARN_RETENTION_ERROR_DAYS`
- A span that is only slow is copied for at most 10 traces per (project, service, operation) per ingest hour (`SPANBARN_RETENTION_SLOW_SAMPLE_TRACES`, setting `retention_slow_sample_traces`). Operations that are slow by nature, such as a blocking queue receive or an LLM request, otherwise fill the table, and the logs of every sampled trace are kept for `error_log_retention_days`
- The first error trace of each (project, service, operation, UTC day) is listed in `error_exemplars` and kept for `SPANBARN_RETENTION_ERROR_EXEMPLAR_DAYS` (setting `retention_error_exemplar_days`), so a rare error keeps a readable trace after the rest of its samples are gone

## Development

```bash
make setup    # install dependencies
make test     # run all tests
make lint     # run linters
make build    # compile everything
make dev      # docker compose up --build
```

## License

MIT
