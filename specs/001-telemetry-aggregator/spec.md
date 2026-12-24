# Feature Specification: Telemetry aggregator

**Spec**: `specs/001-telemetry-aggregator/`
**Status**: Partial
**Last verified against the tree**: 2026-10-17 at `41a73f7`
**Issues**: [#1](https://github.com/wiebe-xyz/spanbarn/issues/1) to [#25](https://github.com/wiebe-xyz/spanbarn/issues/25) (the T01 to T25 scaffold), [#194](https://github.com/wiebe-xyz/spanbarn/issues/194)
**Principles touched**: I, III, IV, V, VI

## Purpose

SpanBarn is a self-hosted telemetry aggregator. It accepts distributed traces (OTLP and a native JSON endpoint), keeps full spans for a short window, and aggregates them into long-term performance metrics. Error and slow spans are kept in detail. The instrumented application is never blocked, and setup is one binary with an embedded SQLite database. The plan is in [plan.md](./plan.md), the schema in [data-model.md](./data-model.md), the API contract in [contracts/](./contracts/), and the original task list in [tasks.md](./tasks.md). Sharding and the split into several database files live in [002 Temporal sharding](../002-temporal-sharding/spec.md).

## Users

- **Developer**: instruments an application and reads traces, dependencies, database queries, prompts and web vitals.
- **Operator**: deploys SpanBarn, sets retention and alerts, and watches the service map and SLOs.

## User Stories

### US1 - Ingest spans without blocking (Priority: P1)

Spans go to an in-memory queue, then an NDJSON spool, then a background worker.

**Acceptance Scenarios**:

1. **Given** a running server, **When** an SDK posts a batch, **Then** the request is answered once the batch is in the queue and spool, without waiting for the database.
2. **Given** a stopped worker, **When** spans arrive, **Then** they stay in the spool and are processed after restart.

### US2 - OTLP-compatible ingest (Priority: P1)

**Acceptance Scenarios**:

1. **Given** an OpenTelemetry exporter pointed at `POST /v1/traces`, **When** it sends protobuf or JSON with the API key header or a bearer token, **Then** the spans are stored with resource, scope and span attributes mapped.

### US3 - Native lightweight ingest (Priority: P1)

**Acceptance Scenarios**:

1. **Given** a JSON array with `traceId`, `spanId`, `name`, `service`, `startTime` and `duration`, **When** it is posted to `POST /api/v1/spans`, **Then** the spans are accepted.

### US4 - Smart span retention (Priority: P1)

**Acceptance Scenarios**:

1. **Given** spans older than the retention window, **When** the retention worker runs, **Then** they are aggregated into per-minute buckets and the uneventful ones are deleted.
2. **Given** an error span or a slow span, **When** retention runs, **Then** a sample is kept for the error window.

### US5 - Performance dashboard (Priority: P1)

**Acceptance Scenarios**:

1. **Given** ingested traces, **When** the operator opens the dashboard, **Then** services show latency percentiles, throughput and error rate for the chosen time range, with a recent-traces table and a trace waterfall.
2. **Given** a window with many spans, **When** the dashboard or the trace groups show percentiles, **Then** each one comes from a quarter-octave duration histogram and lies inside the observed range of its bin (2^(1/4), about 19%, wide).

### US6 - Dependency tracking (Priority: P2)

**Acceptance Scenarios**:

1. **Given** client spans with `db.system`, `http.url`, `rpc.service` or `aws.service`, **When** the operator opens dependencies, **Then** calls are grouped per target with call count, percentiles and error rate.

### US7 - Alerting on performance regression (Priority: P2)

**Acceptance Scenarios**:

1. **Given** a latency or error rate alert on a service and operation, **When** the current bucket reaches the threshold and is more than 20% above the rolling average, **Then** a webhook or email is sent once per cooldown.
2. **Given** a metric threshold alert, **When** the metric is over the threshold, for the whole of its "for N minutes" when one is set, **Then** a webhook or email is sent, and again after each cooldown while it stays over.

### US8 - Multi-language SDKs (Priority: P2)

**Acceptance Scenarios**:

1. **Given** the Go, JavaScript or Python SDK, **When** an application creates spans, **Then** they are flushed in batches and carry W3C `traceparent` context.

### US9 - Trivial setup (Priority: P1)

**Acceptance Scenarios**:

1. **Given** an empty data directory, **When** the binary starts, **Then** the setup flow creates the admin user, the first project and the first API key, and the CLI offers `spanbarn user|project|apikey create`.

### US10 - Secure by default (Priority: P1)

**Acceptance Scenarios**:

1. **Given** no session, **When** a dashboard API is called, **Then** it answers unauthorized. **Given** an ingest-only key, **When** a read API is called, **Then** it is refused.

### US11 - Ingest-only mode (Priority: P3)

**Acceptance Scenarios**:

1. **Given** `SPANBARN_MODE=ingest`, **When** spans arrive, **Then** they are spooled and forwarded to the writer through `/internal/v1/ingest`.

### US12 - Live tail (Priority: P3)

**Acceptance Scenarios**:

1. **Given** a session, **When** the client opens `GET /api/v1/spans/live`, **Then** it receives an SSE stream of span records for its project.

### US13 - Client error tracking (Priority: P3)

**Acceptance Scenarios**:

1. **Given** the browser SDK, **When** a JS error occurs, **Then** the payload is accepted by `POST /api/v1/client-errors`.

### US14 - Saved queries (Priority: P3)

**Acceptance Scenarios**:

1. **Given** a filter, **When** the user saves it, **Then** every user of the project can list and delete it.

### US15 - Web vitals (Priority: P3)

**Acceptance Scenarios**:

1. **Given** browser spans with vitals attributes, **When** the user opens web vitals, **Then** aggregated and time-bucketed values per page appear.

### US16 - Database query analysis (Priority: P3)

**Acceptance Scenarios**:

1. **Given** spans with `db.statement`, **When** the user opens database queries, **Then** statements are grouped by fingerprint with percentiles and error rate, and example spans are available.

### US17 - LLM prompt tracking (Priority: P3)

**Acceptance Scenarios**:

1. **Given** spans with `gen_ai.*` attributes, **When** the user opens prompts, **Then** prompts are grouped with latency, token counts and error rate.

### US18 - FunnelBarn analytics integration (Priority: P3)

Shipped as SpanBarn's own web UI reporting to FunnelBarn. See Drift.

### US19 - BugBarn error tracking integration (Priority: P3)

**Acceptance Scenarios**:

1. **Given** `SPANBARN_BUGBARN_ENDPOINT`, **When** SpanBarn logs at error level, **Then** the record is captured in BugBarn.

### US20 - Redis-backed caching and rate limiting (Priority: P3)

**Acceptance Scenarios**:

1. **Given** `SPANBARN_REDIS_URL`, **When** several pods run, **Then** limits and caches are shared. **Given** no Redis URL, **Then** the process falls back to in-process state.

### US21 - Service map (Priority: P3)

**Acceptance Scenarios**:

1. **Given** traces across services, **When** the user opens the service map, **Then** nodes and weighted edges with error rates are returned.

## Functional Requirements

Each requirement names the issue that asked for it and the test that proves it. A requirement with neither is marked `[inferred]`.

- **FR-001**: The system MUST accept spans into an in-memory queue of 32,768 spans and an NDJSON spool, and answer the SDK without waiting for the database. Issues: [#3](https://github.com/wiebe-xyz/spanbarn/issues/3). Tests: `internal/ingest/handler_test.go::TestHandlerFlushesToSpool`, `internal/spool/spool_test.go::TestSpoolWriteAndRead`.
- **FR-002**: The system MUST move buffered traces to the spool when the process stops. Issues: [#331](https://github.com/wiebe-xyz/spanbarn/issues/331). Tests: `cmd/spanbarn/shutdown_test.go::TestShutdownMovesBufferedTracesToTheSpool`.
- **FR-003**: The system MUST accept OTLP/HTTP traces as protobuf and JSON at `POST /v1/traces`. Issues: [#5](https://github.com/wiebe-xyz/spanbarn/issues/5). OTLP/JSON trace and span ids are hex strings (32 and 16 characters), as the OTLP/JSON encoding specifies; base64 ids still decode. Tests: `internal/api/otlp_test.go::TestOTLPIngestProtobuf`, `::TestOTLPIngestJSON`, `internal/api/otlp_json_ids_test.go::TestOTLPJSONHexIDs`, `::TestOTLPJSONBase64IDsStillWork`.
- **FR-004**: The system MUST accept the API key in `x-spanbarn-api-key` or as an `Authorization: Bearer` token on OTLP ingest. HTTP ingest and gRPC ask one key check (`keyCheck.identify`, `internal/api/key_check.go`): the stored and static keys when an authorizer is wired, otherwise the one static key compared in constant time, and an empty key never matches. A key gets the same verdict on both transports (accepted, 401 or `Unauthenticated`, 503 or `Unavailable` while the key store cannot answer) and the same project, scope and environment on the request context. Issues: [#5](https://github.com/wiebe-xyz/spanbarn/issues/5). Tests: `internal/api/otlp_test.go::TestOTLPBearerAuth`, `internal/api/key_check_test.go::TestHTTPAndGRPCAgreeOnEveryKey`, `TestKeyCheckStaticKey`, `TestKeyCheckEmptyKeyNeverMatchesAnEmptyStaticKey`.
- **FR-005**: The system MUST accept a JSON batch of spans at `POST /api/v1/spans`. Issues: [#4](https://github.com/wiebe-xyz/spanbarn/issues/4). Tests: `internal/api/ingest_test.go::TestIngestValidBatch`.
- **FR-006**: The system MUST aggregate expired spans into per-minute buckets with count, error count, p50, p95, p99, max and sum. Issues: [#7](https://github.com/wiebe-xyz/spanbarn/issues/7), [#8](https://github.com/wiebe-xyz/spanbarn/issues/8). Tests: `internal/aggregation/aggregator_test.go::TestAggregateSpansPercentiles`, `::TestAggregateSpansErrorCount`.
- **FR-007**: The retention worker MUST delete uneventful spans and keep a sample of slow spans and an error exemplar per error operation per day. Issues: [#8](https://github.com/wiebe-xyz/spanbarn/issues/8), [#171](https://github.com/wiebe-xyz/spanbarn/issues/171), [#320](https://github.com/wiebe-xyz/spanbarn/issues/320). Tests: `internal/retention/retention_test.go::TestRunOnceDeletesBoringSpans`, `::TestRunOnceSamplesSlowSpans`, `internal/repository/repo_error_exemplars_test.go::TestInsertErrorSamplesRecordsOneExemplarPerOperationPerDay`.
- **FR-008**: Retention MUST run every 5 minutes, and every 30 seconds while the volume is under disk pressure. Issues: [#8](https://github.com/wiebe-xyz/spanbarn/issues/8). Tests: `internal/retention/reclaim_test.go::TestPressuredTickIsShorter`.
- **FR-009**: Retention MUST run apart from span aggregation, so a slow cleanup does not delay aggregates. Issues: [#50](https://github.com/wiebe-xyz/spanbarn/issues/50). [inferred]
- **FR-010**: The query API MUST return services, operations, traces and metrics, and a trace detail by id. A trace detail loads at most 2000 spans and stops once their attributes and events pass 32 MiB; a cut trace keeps its root and says so (`truncated`, `totalSpans`). Issues: [#9](https://github.com/wiebe-xyz/spanbarn/issues/9), [#169](https://github.com/wiebe-xyz/spanbarn/issues/169), [#641](https://github.com/wiebe-xyz/spanbarn/issues/641). Tests: `internal/api/query_test.go::TestTraceDetailEndpoint`, `::TestTraceDetailEndpointNotFound`, `internal/repository/repo_trace_detail_test.go`, `internal/service/query_trace_budget_test.go`.
- **FR-011**: The web dashboard MUST show services, operations, recent traces and a trace waterfall. Issues: [#10](https://github.com/wiebe-xyz/spanbarn/issues/10), [#11](https://github.com/wiebe-xyz/spanbarn/issues/11). [inferred]
- **FR-012**: The system MUST group client spans by dependency target from `db.system`, `http.url`, `rpc.service` and `aws.service`. When the range holds more spans than the list reads, the response MUST carry `X-Spanbarn-Covered-From` with the ingest time from which the list is built, and the page MUST state the window it covers. Issues: [#18](https://github.com/wiebe-xyz/spanbarn/issues/18). Tests: `internal/service/query_dependencies_test.go::TestExtractDependencyTargetRules`, `::TestDependencyAggregator`, `internal/service/span_coverage_test.go::TestDependenciesAndDatabaseReportTruncatedCoverage`, `internal/api/coverage_test.go`, `internal/api/dependency_traces_route_test.go::TestDependencyTracesRouteAnswers` (the dependency detail page's trace list at `/api/v1/dependencies/traces`).
- **FR-013**: The alert evaluator MUST respect a cooldown between notifications and MUST send webhooks. Issues: [#17](https://github.com/wiebe-xyz/spanbarn/issues/17). Tests: `internal/alert/evaluator_test.go::TestEvaluateCooldown`, `internal/alert/notifier_test.go::TestSendWebhook`.
- **FR-014**: The system MUST evaluate SLO burn-rate alerts. Issues: [#222](https://github.com/wiebe-xyz/spanbarn/issues/222), [#225](https://github.com/wiebe-xyz/spanbarn/issues/225). Tests: `internal/alert/slo_eval_test.go::TestSLOBurnAlertFiresOnceThenResets`, `internal/slo/slo_test.go::TestBurnRate`.
- **FR-015**: The Go SDK MUST propagate W3C `traceparent` context and offer an HTTP middleware. Issues: [#15](https://github.com/wiebe-xyz/spanbarn/issues/15). Tests: `sdks/go/context_test.go::TestInjectExtractTraceparent`, `sdks/go/middleware_test.go::TestHTTPMiddlewareTraceparent`.
- **FR-016**: The JavaScript and Python SDKs MUST batch spans and propagate `traceparent`. Issues: [#14](https://github.com/wiebe-xyz/spanbarn/issues/14), [#16](https://github.com/wiebe-xyz/spanbarn/issues/16). [inferred]
- **FR-017**: The CLI MUST create users, projects and API keys. Issues: [#12](https://github.com/wiebe-xyz/spanbarn/issues/12). Tests: `cmd/spanbarn/main_test.go::TestAPIKeyCreateAndRevoke`.
- **FR-018**: The setup endpoint MUST guide a first-run operator and keep a branded host. Issues: [#176](https://github.com/wiebe-xyz/spanbarn/issues/176). Tests: `internal/api/brandedhost_test.go::TestHandleSetupKeepsBrandedHost`.
- **FR-019**: The dashboard MUST be protected by username and password login, with passwords hashed. Issues: [#6](https://github.com/wiebe-xyz/spanbarn/issues/6). Tests: `internal/api/login_test.go::TestLoginSuccess`.
- **FR-020**: Web sessions MUST be server-side rows behind an opaque cookie. Issues: [#6](https://github.com/wiebe-xyz/spanbarn/issues/6). Tests: `internal/repository/repo_sessions_test.go::TestWebSessionCreateGetRoundtrip`.
- **FR-021**: API keys MUST be stored hashed, scoped per project, and revocable. Issues: [#6](https://github.com/wiebe-xyz/spanbarn/issues/6). Tests: `internal/repository/repository_test.go::TestCreateAndGetAPIKey`, `::TestRevokeAPIKey`.
- **FR-022**: Login, ingest and API routes MUST be rate limited per client. Issues: [#13](https://github.com/wiebe-xyz/spanbarn/issues/13). Tests: `internal/api/ratelimit_test.go::TestRateLimiterExhausted`, `::TestRateLimiterPerIP`.
- **FR-023**: Responses MUST carry security headers, and the ingest and OTLP endpoints MUST allow cross-origin calls while the live tail MUST NOT use a wildcard origin. Issues: [#13](https://github.com/wiebe-xyz/spanbarn/issues/13). Tests: `internal/api/security_test.go::TestSecurityHeaders`, `internal/api/middleware_test.go::TestCORSIngestEndpoint`, `::TestCORSLiveTailNotWildcard`.
- **FR-024**: The server MUST support a split role: ingest pods spool and forward to a writer through `/internal/v1/ingest`. Issues: none found. [inferred]
- **FR-025**: The system MUST stream live spans over SSE at `GET /api/v1/spans/live` for an authenticated session. Issues: none found. [inferred]
- **FR-026**: The system MUST accept browser error payloads at `POST /api/v1/client-errors`, truncating oversized fields and recording up to 16 attributes with capped keys and values and sensitive values replaced. Issues: none found. Tests: `internal/api/client_errors_test.go::TestHandleClientErrorTruncatesAndAccepts`, `::TestClientErrorAttributesAreRecordedScrubbedAndCapped`.
- **FR-027**: The system MUST store, list and delete saved queries per project, including their filters. Issues: [#193](https://github.com/wiebe-xyz/spanbarn/issues/193). Tests: `internal/repository/repo_saved_queries_test.go::TestSavedQueriesCRUD`, `internal/api/query_filter_test.go::TestSavedQueriesCarryFilters`.
- **FR-028**: The system MUST return aggregated web vitals per page and as a time series. Issues: none found. Tests: `internal/service/query_test.go::TestGetWebVitals`, `::TestGetWebVitalsTimeseries`.
- **FR-029**: The system MUST group database queries by fingerprint and return example spans. When the range holds more spans than the list reads, the response MUST carry `X-Spanbarn-Covered-From` with the ingest time from which the list is built, and the page MUST state the window it covers. The list and the example-span read MUST use one matcher (`databaseQueryPattern`: a client span with `db.system` and a non-empty pattern), so every pattern in the list finds its spans in the detail. Issues: none found. Tests: `internal/service/query_database_test.go::TestListDatabaseQueries`, `internal/service/query_database_match_test.go::TestDatabaseListAndDetailMatchTheSameSpans`, `internal/service/span_coverage_test.go::TestDependenciesAndDatabaseReportTruncatedCoverage`, `internal/api/coverage_test.go`.
- **FR-030**: The system MUST group LLM prompts with latency and token counts over every prompt in the selected range, with latency percentiles read from quarter-octave histograms. Ok calls MUST be scaled by the sample ratio of the project that stored them, also in the all-projects view. The prompt detail MUST filter by name before it limits the rows. It returns up to 500 calls and at most 32 MiB of prompt, response and template text, newest first; calls past that keep their other fields and show a note in place of the text (#641, `internal/repository/repo_prompt_budget_test.go`). Issues: #402. Tests: `internal/service/query_prompts_test.go::TestListPrompts`, `internal/service/query_prompts_test.go::TestListPromptsScalesEachProjectByItsOwnRatio`, `internal/repository/repo_prompt_groups_test.go`, `internal/repository/shard_read_test.go::TestShardReadsPromptsNewestFirst`.
- **FR-031**: The system MUST return a service map of nodes and weighted edges. When the range holds more spans than the map reads, the response MUST say so (`truncated`) and give the ingest time from which the map is built (`coveredFrom`), and the page MUST state the window the map covers. Issues: none found. Tests: `internal/service/query_service_map_test.go::TestGetServiceMap`, `::TestGetServiceMapReportsTruncatedCoverage`, `web/src/pages/ServiceMapPage.test.tsx`.
- **FR-032**: The server MUST report its own error-level logs to BugBarn when `SPANBARN_BUGBARN_ENDPOINT` is set. Issues: [#25](https://github.com/wiebe-xyz/spanbarn/issues/25), [#170](https://github.com/wiebe-xyz/spanbarn/issues/170). Tests: `internal/observability/handler_test.go::TestBugBarnHandler_ForwardsErrorOnly`.
- **FR-033**: Dashboard query results MUST be cached for `SPANBARN_CACHE_TTL_SECONDS`, and rate limits MUST use Redis when `SPANBARN_REDIS_URL` is set. Issues: none found. Tests: `internal/service/query_dashboard_test.go::TestDashboardResultsAreCachedPerFilter`.
- **FR-034**: The server MUST expose `GET /api/v1/version` with version, commit and build time. Issues: [#348](https://github.com/wiebe-xyz/spanbarn/issues/348). Tests: `scripts/test_version_smoke.py`.
- **FR-035** `[gap]`: Span counts MUST NOT be inflated by the sample ratio for traces that sampling did not choose. Issues: [#333](https://github.com/wiebe-xyz/spanbarn/issues/333).
- **FR-036**: The web UI MUST reload once when a lazy chunk from a replaced build fails to load (`vite:preloadError`), guarded so a chunk that stays missing cannot loop, and MUST report a failure that survives the reload under one fixed type and message with the chunk URL as an attribute. Issues: [#383](https://github.com/wiebe-xyz/spanbarn/issues/383). Tests: `web/src/staleChunk.test.ts`.
- **FR-037**: Dashboard and trace group percentiles MUST be read from quarter-octave duration histograms that SQLite folds per group (`internal/spanhist`), so a query returns a few rows per operation and never every span in the window. Lists built from raw durations (error trace groups, dependencies, database queries) rank through the same definition, `histPercentiles` in `internal/service/query.go`, so every list reads one percentile for the same data. Issues: none found. Tests: `internal/service/query_percentiles_test.go::TestComputePercentilesMatchesTheHistogramPath`, `internal/spanhist/spanhist_test.go::TestPercentileWithinOneBin`, `internal/repository/repo_root_groups_test.go::TestSpanhistIndexMatchesSQLite`, `::TestQueryRootSpanGroupsFoldsInSQL`, `::TestQueryRootSpanGroupsPinsItsIndex`.
- **FR-038**: Every select and suggestion list in the web UI that lists data (services, projects, environments, boards, span names, finish reasons, attribute keys and values, and nominal choices such as kinds, statuses and group-by keys) MUST order its options alphabetically, ignoring case, with the "All ..." option first. Lists with a natural order (time ranges, limits, sampling levels, refresh intervals, filter operators) keep it, and each carries a one-line comment naming that order. Source: owner request 2026-11-21. Tests: `web/src/utils/sortAlpha.test.ts`.
- **FR-039**: The project picker on every page that scopes to a project is one shared switcher. It sorts alphabetically, ignoring case, filters on name and slug as you type with focus in the search field on open, Enter picks the first match and Esc closes it. Starred projects show first in their own alphabetical group. The list scrolls inside the menu (60vh) and the page behind it does not scroll, the current project is marked, and no match shows "No projects match". Favourites are stored in the browser (localStorage), because SpanBarn has no per-user settings store. Source: owner request 2026-11-21. Tests: `web/src/utils/projectMenu.test.ts`, `web/src/components/ProjectSwitcher.test.tsx`.
- **FR-040**: The project settings key form shows the server's reason when a key request is refused (the `details` of the error body), refuses the reserved name "setup" inline before sending, and gives the name field an example placeholder. Source: owner report 2026-11-22. Tests: `web/src/components/ProjectAPIKeys.test.tsx`.
- **FR-041**: A log flush that fails keeps its records for the next flush, up to 10000 records; only records beyond that bound are dropped, and the drop is the error line. A retried flush can store a record twice when the failed push had landed. Issue #594.
- **FR-042**: A session lookup that fails for any reason other than an unknown handle (a busy or timed-out database) answers 503 and keeps the session; only an unknown, expired or revoked session answers 401, because the web app signs the user out on every 401.
- **FR-043**: A metric read window is closed at both ends: `from` and `to` each include a bucket that starts exactly there. Two adjacent windows share the bucket on their common edge, so a client that adds per-window totals of a delta series counts that bucket twice. A client that tiles a range uses `to` one bucket step before the next `from`. Issue #591.
- **FR-044**: A totals read answered from a tier coarser than an hour counts only the buckets that lie inside the window, with a bucket ending up to one second after `to` counting as inside. A window narrower than the coarse bucket that holds its data reads nothing from that tier, so 24 hourly windows of a day never add up to more than the day window. Issue #591.
- **FR-045**: A batched retention delete pauses between batches for the longer of `SPANBARN_RETENTION_DELETE_BATCH_YIELD_MS` (200) and the time the batch itself took, so deletes hold the volume at most half the time whatever its speed and dashboard reads keep their share. A backlog drains at up to half the batch rate (250 rows per batch since FR-046), not at full speed. Issue #611. Tests: `internal/repository/retention_yield_test.go`.
- **FR-046**: Span deletes run in chunks of 250 rows (`spanDeleteChunk`, `boringExpiryChunk`), and the proportional pause of FR-045 sits between chunks on the `DeleteSpansByMaxID` and boring-expiry paths, which had none. A cancelled context ends the delete after the current chunk. Issue #611. Tests: `internal/repository/repo_spans_delete_test.go`. The boring-expiry jobs aim at 1 s of writer time: a slower job shrinks the next one in proportion, down to 10 spans and 5 trace summaries, a job under 0.5 s doubles it back up to 250 and 100, and one cycle's span expiry stops after 5 minutes and continues next cycle. The jobs of `DeleteSpansByMaxID` follow the same rule, down to 10 spans. Tests: `internal/repository/job_size_test.go`.
- **FR-047**: Retention exports the writer volume as `spanbarn.disk.volume_bytes`, `spanbarn.disk.free_bytes` and `spanbarn.disk.used_bytes` (absent until the first cycle sizes the volume) and shows them on the SpanBarn volume and memory board, with the container's memory use and limit, file cache, `spanbarn.mem.file_refaults`, `spanbarn.mem.major_faults` and `spanbarn.io.pressure_some_pct` (each absent where the cgroup or PSI file is missing). File refaults are how a squeezed page cache shows before reads time out (2026-11-26). When free space drops under 5 GiB retention logs one ERROR, which reaches BugBarn, and logs again only after free space has been above 6 GiB. Tests: `internal/retention/low_free_test.go`, `cmd/spanbarn/storage_metrics_test.go`, `cmd/spanbarn/memory_metrics_test.go`.
- **FR-048**: `WarmDashboard` fills the dashboard landing view (24 h, all projects, every card the page requests) for each scope of `dashboardWarmEnvironments`: `production`, which the web app sends until the viewer picks another environment (#558), and the unscoped view over every environment. The environment is part of the cache key, so a warm of the unscoped view alone left the first viewer of each quarter hour on the cold scan: the 24 h counts by status read took seconds cold against milliseconds cached, close to the 10 s read budget, and the misses reached BugBarn as SPA-75. Tests: `TestWarmDashboardFillsTheLandingViewCache`, `TestWarmDashboardFillsTheProductionScopedView`. [#615]
- **FR-049**: A browser report of type `http_error` (message `HTTP <status> <method> <url>`, from `instrumentFetch`) is logged with the attributes `http.method`, `http.route` (the URL path without its query string) and `http.status_code`, which BugBarn includes in the fingerprint. Every browser report logs under the message `client Error`, so a 503 on dashboard counts, a 503 on the heatmap and a 500 elsewhere shared issue SPA-75 . A report of another type, or a message that does not parse, keeps its former grouping. Tests: `TestClientErrorGroupingNamesMethodRouteAndStatus`. [#615]
- **FR-050**: A project can set a slow threshold for one root operation with the setting `ingest.slow_threshold_us.project.{id}.op.{operation}` (microseconds, writable through the settings API). A trace whose root span of that operation lasts longer is kept whole by the trace buffer and classified interesting by the worker, whatever the sample ratio, and replaces the global `SPANBARN_SLOW_THRESHOLD_MS` for that operation only. Other operations and projects keep the global rule; 0 or an absent setting means no override. Source: #619.
- **FR-051**: The read-only database handle of a `reader` or `ingest` process connects on use. While the database cannot be opened, a stored API key answers 503 with `Retry-After` (the static key still works), and the same process serves it once the file can be opened, without a restart. Test: `TestReadHandleRecoversOnceTheDatabaseCanBeOpened`. [#637, #639]
- **FR-052**: A failed session check (`AuthGate`, `GET /api/v1/me`) other than a 401 lets the page render, and an unhandled rejection carrying the error that check caught is not sent as a client error. The browser raises one when a script outside the app holds the same request without handling it. Other unhandled rejections are reported as before. Test: `web/src/sessionCheckError.test.tsx`. [#648]
- **FR-053**: A 503 `query_timeout` that the UI is about to retry is not sent as a client error. The answer that makes the client give up, a `query_timeout` on a request nothing retries, and any other 5xx are sent. Test: `web/src/retriedReads.test.ts`. [#653]
- **FR-054**: A `metric_threshold` alert MUST fire whenever the value is over its threshold, whatever the earlier values were, and MUST repeat once per cooldown while it stays over. With `forMinutes` set, every rollup bucket covering that stretch MUST be over the threshold with none missing. A newest bucket older than two bucket widths plus 5 minutes MUST NOT fire the alert. Latency and error rate alerts keep the comparison with the rolling average. Issues: [#655](https://github.com/wiebe-xyz/spanbarn/issues/655). Tests: `internal/alert/metric_threshold_test.go::TestMetricThresholdFiresWheneverTheValueIsOver`, `internal/alert/metric_threshold_test.go::TestMetricThresholdRepeatsAfterTheCooldown`, `internal/repository/alert_test.go::TestAlertForMinutesRoundTrip`.
- **FR-055**: `/api/v1/alerts` MUST accept an IamBarn access-token JWT besides a session. A token reads when it passes the read-route check (audience, an allowed role, an allowed organization) and belongs to the owner organization. It writes (POST, PUT, DELETE) only with the `owner` role in the owner organization; other roles and other organizations get 403 and a bad token 401. Every write MUST log one line with the token's `client_id`, `client_name`, method, path, project and result. Every other route keeps its auth, and the read-only token gate stays. `sb alerts list|create|delete` manages alerts through the same API, and `delete` refuses an id that is not an alert of the named project. A metric alert has no name and no group-by: it watches the series that match its label filters, merged per bucket. Issues: [#676](https://github.com/wiebe-xyz/spanbarn/issues/676). Tests: `internal/api/alert_auth_test.go::TestSessionOrOwnerToken`, `cmd/sb/commands_alerts_test.go::TestAlertsCreateSendsTheFormFieldsWithTheToken`, `cmd/sb/commands_alerts_test.go::TestAlertsDeleteRefusesAnAlertOfAnotherProject`.
- **FR-056**: `sb operations` MUST accept `--environment NAME` (or `all`) and send it as the `environment` parameter the operations endpoint already takes; without the flag it sends none and reads every environment of the project, as before. A merged project holds all environments of a product, so a ratio such as `--per "page /app"` mixes them without it. Issues: [#678](https://github.com/wiebe-xyz/spanbarn/issues/678). Tests: `cmd/sb/commands_operations_test.go::TestOperationsSendsTheEnvironmentOnlyWhenAsked`.
- **FR-057**: The grouped trace list (`ListTraceGroups`) MUST cache per filter and per environment, and the cache key MUST include the merged exclusion list (the request's plus the project's saved trace exclusions). A project that saves an exclusion MUST see the next grouped read without that operation, not the cached list that still holds it. The trace search and the grouped read build their repository filter from one method, `TraceSearchFilter.toSpanFilter`, and the key from `TraceSearchFilter.cacheKey`, so a filter field is listed in one place. Tests: `internal/service/trace_filter_test.go::TestTraceGroupsCacheKeyFollowsSavedExclusions`, `internal/service/trace_filter_test.go::TestTraceGroupsCacheKeyCoversEveryField`, `internal/service/trace_filter_test.go::TestToSpanFilterCarriesTheSharedFields`.
- **FR-058**: `/api/v1/logs` and `/api/v1/logs/histogram` MUST read one filter (project, time range, `trace_id`, `span_id`, `severity`, `service`, `search` and `label[key]`), so the histogram buckets add up to the list's `total` for the same query string. An invalid label key MUST answer 400 on both. Issues: none found. Tests: `internal/repository/repo_logs_filter_test.go::TestLogHistogramCountsWhatTheListShows`, `internal/api/logs_histogram_filter_test.go::TestLogsHistogramCountsWhatTheListShows`.
- **FR-059**: OTLP ingest that authenticates as project 0 (the global key, or a key with no project) MUST be counted on `orphaned_ingest_total{signal}` on both transports: HTTP and gRPC add one per span, metric data point and log record for `traces`, `metrics` and `logs`. The trace path also logs one warning per minute per process. gRPC did not count before this requirement. Tests: `internal/api/grpc_orphan_test.go::TestGRPCOrphanedIngestIsCountedPerSignal`, `::TestGRPCProjectIngestIsNotCountedAsOrphaned`, `::TestGRPCOrphanedTracesWarnOncePerMinute`, `internal/api/otlp_guard_test.go::TestCountOrphanedIngest`.
- **FR-060**: gRPC MUST keep accepting the API key as a bare `authorization` value (no `Bearer ` prefix), which HTTP refuses, and MUST make that use visible: each accepted call adds to `grpc_bare_authorization_total`, and one INFO line per minute per process names the key's row id, project, user agent, caller address and method (never the key). A call that sends `x-spanbarn-api-key` or `Bearer <key>`, and a bare value that does not authenticate, leave the counter alone. Rejecting the bare form comes later, in its own change, once the counter has stayed at zero. Tests: `internal/api/grpc_bare_auth_test.go::TestExtractGRPCKeyReportsBareAuthorization`, `::TestGRPCBareAuthorizationIsAcceptedAndCounted`, `::TestGRPCBareAuthorizationCounterIgnoresOtherForms`, `::TestBareGRPCAuthLogNamesKeyIDAndNeverTheKey`.
- **FR-061**: A browser (`Accept` contains `text/html`) that meets a failure on the sign-in callback or at the start of sign-in MUST end on the dashboard sign-in page (`/login?error=<code>`), never on JSON. The code is one of `expired`, `failed`, `unavailable` or `access_denied`; the page maps each to a fixed message with a "Sign in again" button, and any other code gets the general message. Text from the URL or the provider is never shown, and the page does not restart sign-in on its own while a code is present. A stale or mismatched state restarts sign-in once and keeps the wanted page (the `spanbarn_oidc_retry` cookie, 2 minutes, stops a second restart); with a live session the browser goes to the wanted page without an error. Requests that do not accept `text/html` keep their JSON answers, state, nonce and PKCE checks stay as strict, the return path stays a same-site path, and the reason of each failure is logged. Tests: `internal/api/oidc_signin_page_test.go`, `web/src/pages/LoginPage.test.tsx`.
- **FR-063**: Emergency eviction MUST read the volume again before every destructive step (ballast release, each shard retirement, each table delete) and stop when the reading is at or under target. It MUST delete spans in chunks, one write job each, and end a pass after one minute; the next cycle carries on. Before it deletes spans younger than the configured retention it MUST log at error level. Issues: [#780](https://github.com/wiebe-xyz/spanbarn/issues/780). Tests: `internal/retention/shards_test.go::TestReclaimReadsTheVolumeAgainBeforeDeleting`, `internal/retention/shards_test.go::TestReclaimPassEndsAtItsBudget`, `internal/repository/repo_spans_evict_test.go::TestDeleteSpansOlderThanDeletesEveryChunk`.
- **FR-064**: The settings row counts MUST end at the query timeout: an open read keeps the spans write-ahead log from being truncated, and the staging flush pauses while that log is large. Issues: [#780](https://github.com/wiebe-xyz/spanbarn/issues/780). Tests: `internal/repository/repo_counts_timeout_test.go::TestGetDBCountsEndsAtTheQueryTimeout`.

## Non-Functional Requirements

- **NFR-001**: Ingest answers in under 5 ms at p99 and sustains 10,000 spans per second on one core. Source: this spec's original acceptance criteria. [inferred] No gate measures it.
- **NFR-002**: Dashboard aggregate queries answer in under 100 ms and recent span search in under 500 ms. Source: original acceptance criteria. [inferred] The production target for every UI read is p95 under 2 s and no read over 10 s, for 1h, 24h and 48h windows, one project and all projects; API reads past `SPANBARN_READ_BUDGET_SECONDS` (10 s) answer 503 `query_timeout` and the UI retries.
- **NFR-003**: Memory stays under 100 MB at baseline and 500 MB under sustained load. Source: `internal/config/config.go` sizes the ingest buffers against a 448 MiB `GOMEMLIMIT` and `BenchmarkOTLPIngestMemory`.
- **NFR-004**: A malformed span is logged and skipped and never blocks the pipeline; the spool dead-letters after 3 failed attempts. Source: CLAUDE.md, "Key Patterns". [inferred]
- **NFR-005**: Spool-based ingest survives restarts. Source: `internal/spool/spool_test.go::TestSpoolCursor`.
- **NFR-006**: The writer, reader and standalone pods report where their memory sits as self-metrics: the Go runtime classes (`spanbarn.mem.go_total_bytes`, `go_heap_objects_bytes`, `go_heap_free_bytes`, `go_heap_released_bytes`) and the cgroup split (`spanbarn.mem.cgroup_anon_bytes`, `cgroup_file_bytes`, `cgroup_file_mapped_bytes`, `cgroup_current_bytes`, absent outside a cgroup v2 container), and the parts that cannot simply be dropped at the limit (`cgroup_shmem_bytes`, `cgroup_file_dirty_bytes`, `cgroup_file_writeback_bytes`, `cgroup_unevictable_bytes`, `cgroup_kernel_bytes`, `cgroup_slab_unreclaimable_bytes`). Anon minus the Go total is the memory held outside the Go runtime, such as SQLite page caches. Source: `cmd/spanbarn/memory_metrics_test.go`.
- **NFR-007**: The writer reports the queue Redis memory as self-metrics: `spanbarn.queue.memory_used_bytes`, `spanbarn.queue.memory_max_bytes` and `spanbarn.queue.memory_used_pct`. A queue Redis at its `maxmemory` under `noeviction` refuses every claim, so the backlog stops draining; the percentage shows it before that. The queue Redis runs with `maxmemory` 1200mb inside a 1536Mi pod limit. Source: `internal/queue/redis_queue_test.go`.
- **NFR-008**: A trace is readable shortly after it ends: 30 s after its root span arrived, or `SPANBARN_TRACE_BUFFER_TTL_SECONDS` after its first span when no root arrives (production: 90 s). Spans arriving after the decision follow it. The reader pod builds the buffer, so it reads the key by name from `spanbarn-config` (`deploy/k8s/base/deployment-ingest.yaml`), and the writer reads it through its envFrom; `TestBothPodsReadTheTraceBufferTTLFromTheConfigMap` holds both. Source: `deploy/k8s/base/configmap.yaml`.
- **NFR-009**: `SPANBARN_SQLITE_MMAP_MB` and `SPANBARN_SQLITE_RO_MMAP_MB` size the SQLite mmap windows of the writer handles and of the read-only and attached files. 0 turns mmap off, and the production and staging writers run with 0: mapped file memory reached 2.37 GB when the production writer was OOM killed on 2026-12-04 (#641). Source: `internal/config/config_test.go`, `internal/repository/engine/attach_test.go`, `deploy/k8s/writer_mmap_env_test.go`.
- **NFR-010**: The span ledger stays exact when the writer is killed. The writer sends a batch's `processed` and `failed` counts to the ledger queue in the same Redis transaction that acks the batch, so a kill leaves either both done or neither, and a replayed batch has counted nothing before. When Redis refuses the push, the batch is acked alone and its counts go out with the 30 s report. A writer killed between the ledger store and the ledger queue ack replays those rows, which reads high and is named by the reclaim warning. Issues: [#646](https://github.com/wiebe-xyz/spanbarn/issues/646). Tests: `cmd/spanbarn/spanledger_kill_test.go`, `internal/worker/redis_worker_ledger_ack_test.go`.
- **NFR-011**: While a quarter of the volume or more is free, a checkpoint leaves freed pages in the file, where new rows reuse them; returning them costs random I/O on the single writer (162 s for one vacuum with 2.9M free pages, [#780](https://github.com/wiebe-xyz/spanbarn/issues/780)). Below that, or when the volume cannot be measured, a checkpoint reclaims up to 5000 freed pages per file in statements of 500, so a write waiting for the single writer connection runs between two of them. As one statement the vacuum took 12.6 s on production while a one-row update waited. Issues: [#422](https://github.com/wiebe-xyz/spanbarn/issues/422). Test: `internal/repository/engine/db_checkpoint_times_test.go`.
- **NFR-012**: A metrics flush the queue refuses keeps its records for the next flush, up to 10000, through one helper shared with the logs handler, so a queue Redis restart loses none. Beyond the bound the oldest are dropped and counted in the ERROR line. A timed-out push may have landed, so a retry can store a raw point twice. The queue Redis restart of 2026-12-06 03:08Z lost 90 records before this. Source: BugBarn SPA-82. Test: `internal/ingest/retained_batch_test.go`.
- **NFR-013**: A gap in the span ledger names its cause. The writer counts each path of its queue consumer that used to leave only a warning line (`consume_failed`, `ack_failed`, `ledger_refused`, `reclaim_failed`, and the batches and spans a reclaim moved back) as `writer_queue_events_total{event}` on `/metrics`. Its queue client records, per five-minute window, the commands sent, the errors, the network timeouts and the slowest non-blocking command, and the span ledger loss alert carries that window of the lost bucket as `writer_queue_commands`, `writer_queue_errors`, `writer_queue_timeouts` and `writer_queue_max_ms`. The counts are the writer process's view; a stall seen only by a reader pod does not show. Issues: [#671](https://github.com/wiebe-xyz/spanbarn/issues/671). Tests: `internal/queue/window_test.go`, `internal/worker/queue_events_test.go`, `internal/service/span_ledger_test.go`, `internal/api/metrics_test.go`.
- **NFR-014**: A stall of up to 5 s on the node under the pods flips no pod and files no BugBarn issue. Every workload probe has a timeout of 5 s and a failure threshold of 3 or more. The queue Redis client uses 5 s timeouts and up to six retries with 0.5 s to 4 s of backoff, so a failing command makes three attempts over 10 s or more before it returns an error. The forwarder keeps a batch in the spool until the publish works, logs WARN while publishes fail, and logs ERROR only after a minute of failures (once per five minutes). The queue Redis keeps an append-only file (`appendfsync everysec`) on the 1Gi ssd2 claim `spanbarn-queue-ssd2` in production (an emptyDir in staging and testing) and runs as `Recreate`, so one Redis owns the file; a restart or a replaced pod reloads the queue and loses at most about a second of pushes. The reader keeps its spool on an emptyDir, which survives a container restart; replacing the reader pod empties it after the SIGTERM drain, because two reader pods during a rolling update cannot share one spool directory. Each pod reports `spanbarn.queue.roundtrip_max_ms` (slowest non-blocking command in 5 minutes) and `spanbarn.queue.timeouts_1h`, and logs one ERROR an hour while a round trip, retries included, exceeds `SPANBARN_QUEUE_STALL_MS` (30000) or the timeouts in an hour exceed `SPANBARN_QUEUE_STALL_TIMEOUTS_PER_HOUR` (10); the round trip value was 5000 until 2026-12-15, when two days of production alerts (#693) showed it firing on stalls the retries absorbed; the timeouts value is still to be recalibrated from a week of the metrics (#673). Issues: [#673](https://github.com/wiebe-xyz/spanbarn/issues/673). Tests: `internal/queue/stall_test.go`, `internal/forward/forwarder_test.go`, `scripts/infracheck`.
- **NFR-014a**: Every point where a span can leave the pipeline unwritten is counted where it happens, with a log line, so a ledger gap names its exit in the pod that still holds the log. Reasons: `ingest_queue_full` (the reader's in-memory queue was full, which a stalled spool flush causes), `spool_write_failed`, `spool_overwritten` (a rotation over an unread file, in bytes), `publish_dropped` (the write queue refused a batch at its maxmemory), `shutdown_unforwarded` (spool bytes the shutdown drain left, in bytes), `write_failed` (the writer gave up after its retries) and `requeue_lost`. Each pod reports `spanbarn.span.exit.spans` and `spanbarn.span.exit.traces` per reason (`spanbarn.span.exit.bytes` for the two byte reasons) and logs one WARN per reason per 10 s with the spans, traces and bytes since the last line and the running totals. Traces count distinct trace ids per log line. A span the trace buffer drops is counted by the ledger (`lost_in_buffer`, `shed_unsampled`, `sampled_out`) and not here. Issues: [#671](https://github.com/wiebe-xyz/spanbarn/issues/671). Tests: `internal/spanexit/spanexit_test.go`, `internal/ingest/exits_test.go`, `internal/forward/forwarder_exits_test.go`, `internal/spool/spool_rotation_test.go`, `internal/worker/redis_worker_ledger_test.go`, `cmd/spanbarn/spanexits_test.go`.
- **NFR-014b**: A stall of the disk under the database costs the ingest and reader pods no request. API keys are served from memory: a key looked up in the last 30 s is answered without the database, an older one is answered from memory while a background lookup refreshes it (kept for up to 30 min while the database cannot answer), and a key the database no longer has leaves the cache at the next refresh. A key never seen is looked up in the request, once more when the pool handed out a lost connection. The admission probe of the volume runs outside its lock; the request that starts it waits at most 250 ms and every other request takes the last reading. An OTLP exporter that does get an error from a failed key lookup receives 503, which it retries. Issues: [#671](https://github.com/wiebe-xyz/spanbarn/issues/671). Tests: `internal/auth/keycache_test.go`, `internal/api/admission_test.go`, `cmd/spanbarn/apikeytouch_retry_test.go`, `cmd/spanbarn/ingest_connection_loss_test.go` (real SQLite file, connections killed mid-burst: every export answers 200 and every span reaches the ingest queue; database down: cached key still lands every span, an unseen key gets 503).
- **NFR-014c**: A pod that cannot take a span batch says so before it accepts one. The OTLP/HTTP trace endpoint, the JSON ingest endpoint (`/api/v1/spans`) and the OTLP gRPC trace service answer 503 (gRPC: UNAVAILABLE) with `Retry-After: 5` while the ingest queue holds 80% of its capacity or more, or the spool refused its last write less than 30 s ago (a good write clears it). The exporter keeps the batch and retries, where it used to get a 200 and the spans went out as `ingest_queue_full` or `spool_write_failed`. The gate sits inside auth like the disk admission gate; metrics, logs, `/internal/v1/ingest` and the session telemetry route are not gated. `ingest_refused_total` counts the refusals. The trace buffer releases spans into the queue after its decision delay, so the 80% mark leaves room for what it still holds. Issues: [#769](https://github.com/wiebe-xyz/spanbarn/issues/769). Tests: `internal/ingest/congested_test.go`, `internal/api/congestion_test.go`, `internal/api/congestion_grpc_test.go`.
- **NFR-014d**: A pod can be profiled without exec. `SPANBARN_PPROF_ADDR` (empty = off) starts a pprof listener on its own mux in reader mode; the address must be loopback (`127.0.0.1:6060` on the ingest deployment), so only `kubectl port-forward` reaches it, and any other address is refused with a warning and starts nothing. Issues: [#765](https://github.com/wiebe-xyz/spanbarn/issues/765). Tests: `cmd/spanbarn/pprof_test.go`.
- **NFR-014e**: One trace cannot push everyone else out, and a staging backlog cannot go unnoticed. The ingest trace buffer holds at most `SPANBARN_TRACE_BUFFER_MAX_TRACE_SPANS` (5000, 0 = off) spans per trace; a trace's further spans are dropped and counted as lost in the buffer (ledger and `spanbarn.trace_buffer.trace_capped_spans`), except its root span and error spans, which still get in up to twice the cap. The first drop of a trace logs WARN with its project and trace id. The staging flush reads only the head of `spans_staging` by id (`ReadyStagingTraceIDs`, `DeleteStagingOlderThan`; 4000 and 1000 rows per pass): ids grow with `ingested_at`, so the oldest rows are the head and a pass costs the same on 10 thousand rows and on 10 million. The age backstop (`SPANBARN_STAGING_MAX_AGE_SECONDS`) deletes unprocessed rows only while the volume is at 90% or more used (or cannot be read: it keeps them), oldest first in batches of 1000, and logs ERROR with the spans lost per project. The GC pass logs the staging depth and `oldest_age_s`, exports `spanbarn.staging.oldest_age_seconds`, and logs ERROR (to BugBarn) every 10 minutes while the oldest staged span has waited 30 minutes or more. On 2026-12-23 the whole-table scans of the two queries held the writer 35 s a minute at 1.7M staged rows, the flush stalled, and trace search showed nothing newer than 15:48 UTC for six hours. Late spans of a trace already decided are not capped. Tests: `internal/tracebuffer/tracecap_test.go`, `internal/repository/repo_spans_staging_head_test.go`, `internal/worker/staging_flush_test.go`.
- **NFR-014f**: A full volume can always be relieved, and the flush cannot outrun the checkpoint. The emergency ballast release truncates `<db>.ballast` to zero in place instead of unlinking it, because the pod user owns the file but not the data directory (unlink failed with permission denied in production on 2026-12-23, so the release never worked). The staging flush stops writing while the write-ahead logs (`WALBytes` of the measured space) are at or above 1 GiB (`DefaultPauseAtWALBytes`) and resumes once a checkpoint has truncated them; it logs a WARN once a minute while paused and runs on when the size cannot be read. After 10 minutes of pause (`DefaultMaxWALPause`) it writes two batches a tick, one from each end, with a WARN, because an open read can keep the logs from being truncated for longer than that. On 2026-12-23 the spans WAL grew to 6.5 GB on a 41 GB volume, the checkpoint failed with "database or disk is full" and could not be completed. Tests: `internal/repository/engine/ballast_test.go`, `internal/worker/staging_wal_gate_test.go`.
- **NFR-014g**: Every second batch of a staging flush tick MUST start from the newest ready rows, the others from the oldest, so a trace that arrives during a backlog becomes readable without waiting for the backlog to drain. Only an oldest-end batch decides that the flush has caught up. Issues: [#780](https://github.com/wiebe-xyz/spanbarn/issues/780). Tests: `internal/worker/staging_wal_gate_test.go::TestFlushTickAlternatesOldestAndNewest`, `internal/repository/repo_spans_staging_newest_test.go`.
- **NFR-015**: A process starts only in a mode that exists. `SPANBARN_MODE` is `standalone` (also when unset), `reader`, `writer` or `ingest`; any other value stops the process at start with an error that names the variable and the valid modes, where it used to start a second standalone process beside the real writer. `SPANBARN_SELF_METRICS_DISABLED` and `SPANBARN_SPAN_STAGING_ENABLED` read the same spellings as every other switch (`1`, `true`, `yes`, `on` and their opposites, case-insensitive); `true` used to read as off. A value that is none of those spellings leaves the default (off). Tests: `TestSelectModeKnowsEveryMode`, `TestSelectModeRejectsAnUnknownMode`, `TestSelfMetricsDisabledAndStagingReadEveryBooleanSpelling`.
- **NFR-016**: A SIGTERM or interrupt that arrives while the writer or a reader still waits for the Redis write queue is a requested stop: the process returns nil (exit 0) and reports no fatal error. The writer answers readiness 200 before it connects to the queue, so a rollout can send the signal at that point; it used to exit with `connect to write queue: context canceled`. The writer shuts its listener down on the way out; the reader has not started one yet. Tests: `TestWriterStopsCleanlyOnSIGTERMWhileWaitingForRedis`, `TestReaderStopsCleanlyOnSIGTERMWhileWaitingForRedis`.

## Key Entities

- **Span**, **Trace summary**, **Aggregate bucket**, **Error sample**: see [data-model.md](./data-model.md). Owned by `internal/repository`.
- **Project**, **API key**, **Web session**: tenancy and auth, `internal/repository`, `internal/auth`.
- **Alert**, **SLO**: `internal/alert`, `internal/slo`.

## Non-Goals

- Continuous replication of the full database. Disaster recovery is a settings-only snapshot ([deploy/docs/disaster-recovery.md](../../deploy/docs/disaster-recovery.md)).
- Time-sharding of spans. See [002](../002-temporal-sharding/spec.md).

## Open Questions

- [#329](https://github.com/wiebe-xyz/spanbarn/issues/329) The only production alert watches profotograaf in the wrong project.
- [#296](https://github.com/wiebe-xyz/spanbarn/issues/296) How many days of raw logs production should keep.
- [#333](https://github.com/wiebe-xyz/spanbarn/issues/333) Span counts inflated by the sample ratio for unchosen traces.
- Whether `POST /api/v1/client-errors` should forward to BugBarn. The original US-13 said so; see Drift.

## Drift

| Claim | Source | Tree |
|---|---|---|
| Litestream integration backs SQLite up to S3 (US-9). | Original spec, [#19](https://github.com/wiebe-xyz/spanbarn/issues/19) | No Go code uses Litestream. Disaster recovery is an hourly settings-only snapshot (`spanbarn db snapshot-settings`, `internal/repository/engine/dr.go`). `deploy/docs/disaster-recovery.md` says so. |
| Full spans are kept for 72 hours by default. | Original spec, US-4 | `SPANBARN_RETENTION_FULL_HOURS` defaults to 0; interesting spans are kept 48 hours and boring spans 30 minutes (`internal/config/load.go`). |
| Errors are kept for `RETENTION_ERROR_DAYS`. | Original spec, US-4 | The variable is `SPANBARN_RETENTION_ERROR_DAYS` and defaults to 90; an error exemplar per operation lives `SPANBARN_RETENTION_ERROR_EXEMPLAR_DAYS` (30). |
| Session tokens are HMAC-signed. | Original spec, US-10 | Sessions are opaque cookies backed by a `web_sessions` row (`internal/repository/repo_sessions_test.go`); CLAUDE.md says the same. |
| Client errors are forwarded to BugBarn when configured (US-13). | Original spec | `internal/api/client_errors.go` truncates and accepts the payload and does not call BugBarn. The BugBarn handler in `internal/observability` captures SpanBarn's own error logs only. Forwarding of browser errors: not established. |
| Pageview and event spans are forwarded to FunnelBarn (US-18). | Original spec | The `SPANBARN_FUNNELBARN_*` settings feed SpanBarn's own web UI analytics (`web/src/funnelbarn.ts`, `cmd/spanbarn/runtime.go`). The web UI uses the `@funnelbarn/js` SDK (vendored tarball in `web/vendor`), records sessions outside `/settings`, `/setup` and `/login`, and sends the conversions `signup` (first sign-in per browser), `project_created` and `first_trace_received` (once per browser). The same web UI loads the BrandTrace tracker when `SPANBARN_BRANDTRACE_SITE_KEY` is set (`web/src/brandtrace.ts`, delivered through `/api/v1/client-config`). No ingest path forwards customer spans to FunnelBarn. |
| `SPANBARN_MODE=ingest` starts an ingest-only pod (US-11). | Original spec | The config marks `ingest` legacy; the modes are `standalone`, `reader`, `writer` and `ingest` (`internal/config/config.go`). Production runs reader and writer pods. |
| Email (SMTP) is a notification channel (US-7). | Original spec | `internal/alert/notifier.go` references SMTP. No test sends email. Whether email ships: not established. |
| Production is deployed manually with a confirmation. | CLAUDE.md before this PR | `.github/workflows/deploy-production.yml` runs on `workflow_run` after "Build and Deploy Testing" succeeds; `workflow_dispatch` stays as the override ([#315](https://github.com/wiebe-xyz/spanbarn/issues/315)). CLAUDE.md corrected in this PR. |

## Proof contract

- [ ] `go test ./...` passes, including the tests named in the FR lines above.
- [ ] The 44 web API types that share a name with a Go struct declare the JSON fields that struct sends: `TestAPITypeContract` (`internal/api/contract_test.go`) keeps `web/src/api/contract/apiTypeFields.ts` current and `tsc -b` compares each type with it (`contract.test.ts`).
- [ ] Posting a span batch to `POST /api/v1/spans` and to `POST /v1/traces` on staging makes the traces appear in the dashboard (the E2E suite in `e2e/`).
- [ ] `GET /api/v1/version` on each environment returns the commit that `assert-version.sh` checked after the deploy.

## Sources

- The original spec text (git history of this file), [plan.md](./plan.md), [tasks.md](./tasks.md), [data-model.md](./data-model.md), [contracts/](./contracts/)
- `internal/api/routes.go` (guards in `route_deps.go`), `internal/config/`, `internal/retention/`, `internal/alert/`, `internal/observability/`
- `CLAUDE.md`, `deploy/docs/disaster-recovery.md`
- GitHub issues #1 to #25 (scaffold), #50, #166, #169 to #171, #176, #193, #222 to #225, #315, #320, #331, #333, #348
| OTLP/JSON ids are accepted as the encoding specifies. | FR-003 | Until this change protojson base64-decoded hex trace ids, storing a 24-byte id of 48 hex characters that no API span could share ([boekslop#82](https://github.com/webwiebe/boekslop/issues/82)). Hex ids of 32 and 16 characters are converted before decoding. |
| The dashboard loads the BrandTrace tracker from `/api/v1/client-config` ([#547](https://github.com/wiebe-xyz/spanbarn/issues/547)). | PR #550 | The public client-config is answered by the `spanbarn-ingest` pods, which take no `spanbarn-config` envFrom, so the site key reached only the writer and the served config had no `brandtrace` block. `deployment-ingest.yaml` now takes `SPANBARN_BRANDTRACE_SITE_KEY` from the ConfigMap by name. |
