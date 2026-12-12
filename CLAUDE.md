# CLAUDE.md

## Project Overview

SpanBarn is a self-hosted telemetry aggregator written in Go. It collects distributed traces (OTLP-compatible), stores full-fidelity spans for a short window, then aggregates into long-term performance metrics. Part of the Barn family alongside BugBarn (errors) and FunnelBarn (analytics).

## Specs And Constitution

Work here is spec-driven. Before changing behaviour, read:

- `.specify/memory/constitution.md`: the principles CI and the tests enforce, each with its source.
- `specs/README.md`: the index of feature specs and the workflow.
- The `specs/NNN-<area>/spec.md` for the area you are changing.

A new feature starts as a spec or a spec change referenced from its issue. A PR
that changes behaviour updates the spec it implements in the same PR, including
its Drift section. When a spec, `docs/` and the code disagree, the code is the
fact; fix the document that is wrong.

## Build & Development

```bash
make setup    # install all dependencies
make test     # run spec checks + all tests
make lint     # run linters
make build    # compile everything
make dev      # docker compose up --build
```

## Architecture

- **Go binary** (`cmd/spanbarn/main.go`) — `SPANBARN_MODE` picks `standalone` (default, one process), or the k8s split of one `writer` and a `reader` joined by a Redis write queue; `ingest` is a legacy forwarder. No external database
- **SQLite**, no continuous replication — disaster recovery is a periodic
  settings-only snapshot shipped to S3, not full-DB WAL streaming (see
  `deploy/docs/disaster-recovery.md`)
- **Spool-based ingest** — in `standalone`: in-memory queue → NDJSON WAL → background worker → SQLite. In the split deploy the `reader` publishes to the Redis write queue and only the `writer` writes SQLite
- **React + Vite frontend** (`web/`) — served by Caddy/Nginx
- **SDKs** (`sdks/`) — JavaScript, Go, Python

## Key Patterns (mirror BugBarn/FunnelBarn)

- Config via environment variables (`SPANBARN_*`)
- Auth: bcrypt passwords + token-bound server-side sessions (opaque cookie -> web_sessions row; OIDC tokens live server-side with refresh) + SHA256 API keys
- CLI subcommands: `spanbarn user/project/apikey create`
- Spool rotation at 64 MiB
- Dead-letter on 3 failed processing attempts
- Self-reporting to BugBarn for error tracking

## Testing

- Go: `go test ./...` (race detector in CI)
- Frontend: Vitest
- E2E: Playwright

## Quality gate (`make quality-gate`)

`scripts/quality-gate.sh` is a ratchet. It fails in **both** directions: a metric
worse than its baseline is new debt, and a metric better than its baseline is a
win nobody locked in — a baseline with slack in it silently re-opens room for a
regression. Run `make quality-gate-update` to refresh the count baselines, then
commit the diff.

Every threshold lives in **`scripts/quality-thresholds.conf`** and nowhere else.
The gate refuses to run if a threshold name is set in the environment, so
`COMPLEXITY=99 make quality-gate` exits 2 instead of passing. Changing a number
means changing a committed file, which a reviewer sees in the diff. That is the
only escape hatch.

Blocking metrics:
- **Coverage** — `internal/service` and `internal/repository` (the root package and `internal/repository/engine`, run with `-coverpkg` over the tree so engine files count the repository tests too) stay above their package floors, AND every individual source file in them stays above a per-file floor (no fully-uncovered file hiding behind well-covered siblings; migration DDL and test files excluded). Coverage floors are raised by hand from a CI measurement: the workstation and CI measure these packages several points apart, so `--update-baseline` deliberately leaves them alone. Every other Go package with tests has its own floor (`COVERAGE_PKG_<PATH>` in the thresholds file, measured by its own tests), the packages without tests are listed with a verdict in `scripts/coverage-untested.txt` (a new package with neither a floor nor a verdict fails), and a repo-wide total floor (`COVERAGE_TOTAL_MIN`) covers every package. A floor more than the stale margin under its measurement is stale and fails.
- **Cyclomatic complexity** — the count of functions over gocyclo 15, exactly.
- **File length** — the count of files over 500 lines, exactly, and no file over the hard cap.
- **Duplication** — the count of `dupl` clone groups, exactly.

Structure checks — both run in `enforce` mode (`BOUNDARIES_MODE` and `INFRA_MODE`
in the thresholds file) with empty baselines, so any finding fails the gate.
- **Boundaries** (`scripts/boundarycheck`) — `internal/api` must reach persistence through `internal/service`, and neither `internal/service` nor `internal/repository` may depend on transport. Baseline: `scripts/boundaries-baseline.txt`, empty.
- **Infra** (`scripts/infracheck`) — every kustomize overlay renders, and the rendered workloads have resource requests and limits, readiness and liveness probes, non-floating image tags and no reference to a Secret nobody applies. An overlay that fails to render is a hard error, never a pass. Baseline: `scripts/infra-baseline.txt`, empty.

Layering is enforced by `depguard` in `.golangci.yml`, run by `make lint` and the
`code` CI job (blocking, outside the ratchet counts). Rules: only `repository`
and `cmd` import `writescheduler`, `database/sql` or the SQLite driver; `service`
and `repository` import no transport (`net/http`, `api`, `auth`, `ingest`); leaf
packages import nothing else from the module. `api` -> `repository` stays with
`boundarycheck`. One baselined exclusion exists (`internal/api/setup.go`); its
exit criterion is in `scripts/quality-thresholds.conf`. Do not add exclusions.

Dead code has two gates. Go uses the `unused` linter in `.golangci.yml`
(blocking in `make lint` and the `code` CI job, zero findings, no baseline). The
web app uses knip through `web/scripts/knip-ratchet.mjs`: unused files, exports,
types and dependencies are compared item by item with `web/knip-baseline.json`,
and the gate fails both when an item appears and when a baseline item is gone
(`pnpm --filter @spanbarn/web run lint:knip -- --write` refreshes the baseline).
Its test (`lint:knip-test`) and the gate itself both block in CI. The baseline
is 0.

knip and oxlint report zero findings when they read nothing, which on a zero
baseline reads as clean. Both ratchets therefore carry a file-count floor that
exits 2 in every mode, `--write` and `--report-only` included: knip must analyse
at least `MIN_ANALYSED_FILES` (100; 139 today) and oxlint must lint at least
`MIN_LINTED_FILES` (100; 133 today). The floor tests run the real tool over an
empty tree. `tsc` needs no floor: it fails with TS18003 when it finds no input.

The gate scripts have their own tests: `make quality-gate-test` runs the ratchet
semantics (violation present, violation baselined, baseline beatable, clean
tree) against fixtures without touching the real tree.

Complexity and file length are both at zero offenders, so the baselines are 0:
any function over 15 or file over 500 lines fails the gate. The answer to a
failing count is decomposition, not a bigger number. `cmd/spanbarn` is split
into per-mode files (`mode_*.go`) plus shared helpers (`serve.go`,
`consumers.go`, `wiring.go`).

## CI/CD (GitHub Actions)

- `ci.yml` — spec, lint/test/build (`code`), the `quality` gate and `secret-scan` (gitleaks 8.30.1 via `scripts/secret-scan.sh`, self-tested with a planted fake secret; blocking since 2026-11-16; known history hits are fingerprints in `.gitleaksignore`, which may only shrink) on every push/PR
- `build-and-test.yml` — Docker build + deploy to k3s testing, then staging + E2E. The
  `quality-backend` job runs the same `scripts/quality-gate.sh`, so the gate is in the
  deploy path and not only in a `quality` job no deploy job depends on
- `deploy-production.yml` — production rolls forward after "Build and Deploy Testing" succeeded
  (staging and E2E green), asserts the running version and rolls back on failure; a manual
  `workflow_dispatch` with confirmation stays as the override. It starts on the completion of
  "Build and Deploy Testing" and of "Binary Release"; `scripts/release-ready.sh` decides in one
  pass whether the commit has its green testing run and its tag, so the event that comes second
  deploys and the first ends at once. Nothing waits on a runner, so a slow CI run delays the
  deploy and never fails it
- `binary-release.yml` — semver tags, .deb packages, macOS tarballs, npm/PyPI SDK publish.
  Triggered by `workflow_run` on a **successful** CI run and checks out
  `workflow_run.head_sha`, so a red build cuts no tag and publishes nothing, and the
  release is built from the commit CI actually tested

## Deployment

- K8s on k3s (nijmegen cluster for testing/staging, layer7 for production). In production the writer, the reader and the settings snapshot job run on node ssd2; web and both Redis run on layer7-prod (`deploy/docs/placement.md`)
- GHCR for container images
- SOPS + age for secret encryption
