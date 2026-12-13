#!/usr/bin/env bash
#
# quality-gate.sh — a ratchet over the code-quality metrics.
#
# Every threshold lives in scripts/quality-thresholds.conf. None of them can be
# set from the environment: the gate refuses to run if a threshold name is
# exported, so `COMPLEXITY=99 make quality-gate` fails instead of passing. The
# only way to move a number is to change the committed file, which shows up in
# the pull-request diff.
#
# The gate fails in both directions:
#   - a metric worse than its baseline is new debt
#   - a metric BETTER than its baseline is a win nobody locked in, and a
#     baseline with slack in it silently re-opens room for a regression
#     (ratchet property 3)
# Refresh with `make quality-gate-update`.
#
# Metrics:
#   1. Coverage    — service & repository packages, plus a per-file floor, a
#                    floor for every other package with tests, a list of the
#                    packages without tests, and a repo-wide total floor.
#   2. Cyclomatic  — count of functions over COMPLEXITY.
#   3. File length — count of large files, plus a hard per-file cap.
#   4. Duplication — count of duplicate clone groups.
#   5. Boundaries  — soak (scripts/boundarycheck).
#   6. Infra       — soak (scripts/infracheck).
#   7. Web and Python SDK — file length and complexity (scripts/quality-size.sh),
#      the same two metrics as the Go side, one count baseline per language.
#
# Run locally with `make quality-gate`.
set -euo pipefail

SCRIPT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -- "$SCRIPT_DIR/.." && pwd)
# shellcheck source=scripts/quality-lib.sh
. "$SCRIPT_DIR/quality-lib.sh"
# shellcheck source=scripts/quality-size.sh
. "$SCRIPT_DIR/quality-size.sh"
QG_THRESHOLDS_FILE="$SCRIPT_DIR/quality-thresholds.conf"

UPDATE=0
case "${1:-}" in
  --update-baseline) UPDATE=1 ;;
  "") ;;
  *) echo "usage: quality-gate.sh [--update-baseline]" >&2; exit 2 ;;
esac

THRESHOLD_KEYS=(
  COVERAGE_SERVICE_MIN COVERAGE_REPOSITORY_MIN MIN_FILE_COVERAGE
  COVERAGE_STALE_MARGIN COMPLEXITY CYCLO_MAX_COUNT FILE_LINES
  FILELEN_MAX_COUNT FILE_HARD_CAP DUPL_TOKENS DUPL_MAX_GROUPS
  BOUNDARIES_MODE INFRA_MODE
  WEB_FILELEN_MAX_COUNT WEB_CYCLO_MAX_COUNT WEB_MIN_FILES
  PY_FILELEN_MAX_COUNT PY_CYCLO_MAX_COUNT PY_MIN_FILES RUFF_VERSION
)
# One coverage floor per package outside service and repository lives in the
# thresholds file as COVERAGE_PKG_<PATH>; the guard covers those names too.
while IFS= read -r key; do THRESHOLD_KEYS+=("$key"); done < <(grep -oE '^COVERAGE_PKG_[A-Z0-9_]+' "$QG_THRESHOLDS_FILE" || true)
THRESHOLD_KEYS+=(COVERAGE_TOTAL_MIN)
qg_guard_env "${THRESHOLD_KEYS[@]}"

COVERAGE_SERVICE_MIN=$(qg_threshold COVERAGE_SERVICE_MIN)
COVERAGE_REPOSITORY_MIN=$(qg_threshold COVERAGE_REPOSITORY_MIN)
MIN_FILE_COVERAGE=$(qg_threshold MIN_FILE_COVERAGE)
COVERAGE_STALE_MARGIN=$(qg_threshold COVERAGE_STALE_MARGIN)
COVERAGE_TOTAL_MIN=$(qg_threshold COVERAGE_TOTAL_MIN)
COMPLEXITY=$(qg_threshold COMPLEXITY)
CYCLO_MAX_COUNT=$(qg_threshold CYCLO_MAX_COUNT)
FILE_LINES=$(qg_threshold FILE_LINES)
FILELEN_MAX_COUNT=$(qg_threshold FILELEN_MAX_COUNT)
FILE_HARD_CAP=$(qg_threshold FILE_HARD_CAP)
DUPL_TOKENS=$(qg_threshold DUPL_TOKENS)
DUPL_MAX_GROUPS=$(qg_threshold DUPL_MAX_GROUPS)
BOUNDARIES_MODE=$(qg_threshold BOUNDARIES_MODE)
INFRA_MODE=$(qg_threshold INFRA_MODE)
WEB_FILELEN_MAX_COUNT=$(qg_threshold WEB_FILELEN_MAX_COUNT)
WEB_CYCLO_MAX_COUNT=$(qg_threshold WEB_CYCLO_MAX_COUNT)
WEB_MIN_FILES=$(qg_threshold WEB_MIN_FILES)
PY_FILELEN_MAX_COUNT=$(qg_threshold PY_FILELEN_MAX_COUNT)
PY_CYCLO_MAX_COUNT=$(qg_threshold PY_CYCLO_MAX_COUNT)
PY_MIN_FILES=$(qg_threshold PY_MIN_FILES)
RUFF_VERSION=$(qg_threshold RUFF_VERSION)

# Pinned tool versions (avoid @latest drift across CI runs).
GOCYCLO="go run github.com/fzipp/gocyclo/cmd/gocyclo@v0.6.0"
DUPL="go run github.com/mibk/dupl@v1.1.0"

# Directories of Go source to inspect (production + CLI).
SRC_DIRS="internal cmd"

cd "$REPO_ROOT"

fail=0
stale=0
note() { printf '  %-46s %s\n' "$1" "$2"; }
regressed() { note "$1" "FAIL"; fail=1; }
is_stale() { note "$1" "STALE"; stale=1; }

echo "== quality gate =="

# --- 1. Coverage (per-package aggregate + per-file floor) -------------------
# internal/repository is a package tree: the query layer in the root package and
# the SQLite engine in internal/repository/engine. Most engine statements run
# under the root package's tests (every repository test opens an engine.DB), so
# the repository run uses -coverpkg over the whole tree. Without it the engine
# files would only count their own few tests, and moving code into engine would
# read as lost coverage. The service run keeps go test's own per-package number.
# The repository aggregate is computed from the profile (migration DDL excluded)
# over the root and engine packages together, the same set of statements the
# root package held before the engine moved out.
cover_profile=$(mktemp)
repo_profile=$(mktemp)
other_profile=$(mktemp)
trap 'rm -f "$cover_profile" "$repo_profile" "$other_profile"' EXIT
# A failing test fails the gate and prints the go test output.
if ! cov_out=$(go test -p 2 -timeout 25m -cover -coverprofile="$cover_profile" ./internal/service/... 2>&1); then
  echo "service tests failed:"; printf '%s\n' "$cov_out" | grep -vE 'goose| OK +[0-9]{3}_' | tail -80; exit 1
fi
if ! repo_out=$(go test -p 2 -timeout 25m -cover -coverpkg=./internal/repository/... -coverprofile="$repo_profile" ./internal/repository/... 2>&1); then
  echo "repository tests failed:"; printf '%s\n' "$repo_out" | grep -vE 'goose| OK +[0-9]{3}_' | tail -80; exit 1
fi
svc_cov=$(echo "$cov_out" | grep -E 'internal/service[[:space:]]' | grep -oE '[0-9.]+% of statements' | grep -oE '[0-9.]+' | head -1)
# With -coverpkg each test binary writes its own line for a block, so a block can
# appear more than once. Count each block ($1) once: covered if any line ran it.
repo_cov=$(awk '
  NR>1 {
    split($1, a, ":"); f=a[1];
    if (index(f, "/migrations/") > 0) next;
    stmts[$1]=$2; if ($3>0) hit[$1]=1;
  }
  END {
    for (b in stmts) { total+=stmts[b]; if (b in hit) covered+=stmts[b] }
    if (total>0) printf "%.1f", 100*covered/total
  }' "$repo_profile")
: "${svc_cov:=0}"; : "${repo_cov:=0}"
# One profile for the per-file floor: the service profile plus the repository
# tree's, without the second "mode:" header.
tail -n +2 "$repo_profile" >> "$cover_profile"

# Per-file floor — aggregate the profile per file (excluding migration DDL and
# test files). min_file_cov is the lowest of them. Engine files are in it.
per_file=$(awk '
  NR>1 {
    split($1, a, ":"); f=a[1];
    if (index(f, "/migrations/") > 0) next;
    if (f ~ /_test\.go$/) next;
    stmts[$1]=$2; file[$1]=f; if ($3>0) hit[$1]=1;
  }
  END {
    for (b in stmts) { f=file[b]; total[f]+=stmts[b]; if (b in hit) covered[f]+=stmts[b] }
    for (f in total) {
      pct = total[f]>0 ? 100*covered[f]/total[f] : 100;
      printf "%.1f %s\n", pct, f;
    }
  }' "$cover_profile" | sort -n)
min_file_cov=$(printf '%s\n' "$per_file" | head -1 | awk '{print $1+0}')
: "${min_file_cov:=0}"

# --update-baseline deliberately does NOT touch the coverage floors. The
# workstation and CI measure these packages on different Go toolchains and do
# not agree: CI run 32776709389 reported internal/service at 80.5% where a local
# `go test -cover` reports 84.0%. Auto-refreshing from a local run would write a
# floor of 83.0 and turn CI red on the next push. Coverage floors are raised by
# hand from a CI measurement; the counts below are toolchain-independent and are
# refreshed automatically.

for spec in "service:$svc_cov:$COVERAGE_SERVICE_MIN" "repository:$repo_cov:$COVERAGE_REPOSITORY_MIN"; do
  name=${spec%%:*}; rest=${spec#*:}; measured=${rest%%:*}; floor=${rest#*:}
  label=$(printf 'coverage %-11s %s%% (min %s%%)' "$name:" "$measured" "$floor")
  case "$(qg_cmp_pct "$measured" "$floor" "$COVERAGE_STALE_MARGIN")" in
    ok)    note "$label" "OK" ;;
    under) regressed "$label" ;;
    stale) is_stale "$label" ;;
  esac
done

floor_label=$(printf 'per-file floor: lowest %s%% (min %s%%)' "$min_file_cov" "$MIN_FILE_COVERAGE")
case "$(qg_cmp_pct "$min_file_cov" "$MIN_FILE_COVERAGE" "$COVERAGE_STALE_MARGIN")" in
  ok)    note "$floor_label" "OK" ;;
  under)
    regressed "$floor_label"
    echo "    files at/under the floor:"
    printf '%s\n' "$per_file" | awk -v min="$MIN_FILE_COVERAGE" '$1+0 <= min+0 {print "      " $0}'
    ;;
  stale) is_stale "$floor_label" ;;
esac

# --- 1b. Every other package: a floor each, a verdict for the untested, a total
# internal/service and internal/repository are gated above. Every other package
# with tests carries its own floor (COVERAGE_PKG_<PATH> in the thresholds file),
# measured by its own tests. A package without tests must be named in
# scripts/coverage-untested.txt with a verdict, so a new package cannot slip in
# unmeasured. A listed package that gained tests and a floor for a package that
# is gone are stale. The repo-wide total is taken over every profile.
other_pkgs=$(go list ./... | grep -v '/internal/service$' | grep -v '/internal/repository')
# shellcheck disable=SC2086
if ! other_out=$(go test -p 2 -timeout 25m -cover -coverprofile="$other_profile" $other_pkgs 2>&1); then
  echo "package tests failed:"; printf '%s\n' "$other_out" | grep -vE 'goose| OK +[0-9]{3}_' | tail -80; exit 1
fi
pkg_findings=$(printf '%s\n' "$other_out" | qg_pkg_coverage | qg_pkg_findings "$SCRIPT_DIR/coverage-untested.txt" "$COVERAGE_STALE_MARGIN")
pkg_checked=$(printf '%s\n' "$pkg_findings" | awk '$1 == "CHECKED" {print $2}')
pkg_fail=$(printf '%s\n' "$pkg_findings" | grep -c '^FAIL ' || true)
pkg_stale=$(printf '%s\n' "$pkg_findings" | grep -c '^STALE ' || true)
label="package floors: ${pkg_checked:-0} checked, $pkg_fail fail, $pkg_stale stale"
if [ "$pkg_fail" -gt 0 ]; then regressed "$label"
elif [ "$pkg_stale" -gt 0 ]; then is_stale "$label"
else note "$label" "OK"; fi
printf '%s\n' "$pkg_findings" | grep -E '^(FAIL|STALE) ' | sed 's/^/    /' || true

total_cov=$(qg_block_total "$cover_profile" "$other_profile")
: "${total_cov:=0}"
label=$(printf 'coverage total:      %s%% (min %s%%)' "$total_cov" "$COVERAGE_TOTAL_MIN")
case "$(qg_cmp_pct "$total_cov" "$COVERAGE_TOTAL_MIN" "$COVERAGE_STALE_MARGIN")" in
  ok)    note "$label" "OK" ;;
  under) regressed "$label" ;;
  stale) is_stale "$label" ;;
esac

# --- 2. Cyclomatic complexity (production code only) ------------------------
# gocyclo -over exits non-zero when it finds matches; capture output regardless.
cyclo_out=$($GOCYCLO -over "$COMPLEXITY" -ignore '_test\.go' $SRC_DIRS 2>/dev/null || true)
cyclo_count=$(printf '%s' "$cyclo_out" | grep -c . || true)
if [ "$UPDATE" -eq 1 ]; then qg_set_threshold CYCLO_MAX_COUNT "$cyclo_count"; fi
label="functions over cyclo $COMPLEXITY: $cyclo_count (baseline $CYCLO_MAX_COUNT)"
case "$(qg_cmp_count "$cyclo_count" "$CYCLO_MAX_COUNT")" in
  ok)    note "$label" "OK" ;;
  over)  regressed "$label"; echo "    offenders:"; printf '%s\n' "$cyclo_out" | sed 's/^/      /' ;;
  stale) is_stale "$label" ;;
esac

# --- 3. File length (production code only) ----------------------------------
big_files=$(find $SRC_DIRS -name '*.go' -not -name '*_test.go' | xargs wc -l 2>/dev/null \
  | awk -v t="$FILE_LINES" '$2!="total" && $1>t {print $1" "$2}')
big_count=$(printf '%s' "$big_files" | grep -c . || true)
over_cap=$(printf '%s\n' "$big_files" | awk -v cap="$FILE_HARD_CAP" '$1>cap {print}')
if [ "$UPDATE" -eq 1 ]; then qg_set_threshold FILELEN_MAX_COUNT "$big_count"; fi
label="files over $FILE_LINES lines: $big_count (baseline $FILELEN_MAX_COUNT, cap $FILE_HARD_CAP)"
if [ -n "$over_cap" ]; then
  regressed "$label"
  echo "    over hard cap $FILE_HARD_CAP:"; printf '%s\n' "$over_cap" | sed 's/^/      /'
else
  case "$(qg_cmp_count "$big_count" "$FILELEN_MAX_COUNT")" in
    ok)    note "$label" "OK" ;;
    over)  regressed "$label"; echo "    large files:"; printf '%s\n' "$big_files" | sed 's/^/      /' ;;
    stale) is_stale "$label" ;;
  esac
fi

# Headroom against the hard cap, printed every run. cmd/spanbarn/main.go sits a
# few dozen lines under it; the fix is decomposition, not a bigger cap.
printf '%s\n' "$big_files" | sort -rn | head -3 | while read -r lines path; do
  if [ -z "$lines" ]; then continue; fi
  printf '    %5d  %-38s %d lines under the cap\n' "$lines" "$path" "$((FILE_HARD_CAP - lines))"
done

# --- 4. Duplication ---------------------------------------------------------
dupl_out=$($DUPL -threshold "$DUPL_TOKENS" $(printf './%s ' $SRC_DIRS) 2>/dev/null || true)
dupl_groups=$(printf '%s' "$dupl_out" | grep -c '^found' || true)
if [ "$UPDATE" -eq 1 ]; then qg_set_threshold DUPL_MAX_GROUPS "$dupl_groups"; fi
label="dupl clone groups (@$DUPL_TOKENS): $dupl_groups (baseline $DUPL_MAX_GROUPS)"
case "$(qg_cmp_count "$dupl_groups" "$DUPL_MAX_GROUPS")" in
  ok)    note "$label" "OK" ;;
  over)  regressed "$label" ;;
  stale) is_stale "$label" ;;
esac

# --- 5. Web (TypeScript) and Python SDK: file length and complexity ---------
# The same two ratchets as sections 2 and 3, one count baseline per language.
# FILE_LINES, FILE_HARD_CAP and COMPLEXITY are shared with the Go side. Tests
# are excluded. A measurement that reads fewer files than its floor exits 2
# (scripts/quality-size.sh), so an empty read never passes for a clean tree.
WEB_DIR=web/src
PY_DIR=sdks/python

# size_ratchet LABEL KEY MEASURED BASELINE OFFENDERS — one count ratchet line.
# --update-baseline rewrites KEY to the measurement.
size_ratchet() {
  local what=$1 key=$2 measured=$3 baseline=$4 offenders=$5 label
  if [ "$UPDATE" -eq 1 ]; then qg_set_threshold "$key" "$measured"; fi
  label="$what: $measured (baseline $baseline)"
  case "$(qg_cmp_count "$measured" "$baseline")" in
    ok)    note "$label" "OK" ;;
    over)  regressed "$label"; echo "    offenders:"; printf '%s\n' "$offenders" | sed 's/^/      /' ;;
    stale) is_stale "$label" ;;
  esac
}

# size_filelen LANG KEY BASELINE SOURCES — file length for one language, with
# the hard cap checked on top of the count.
size_filelen() {
  local lang=$1 key=$2 baseline=$3 sources=$4 big count over_cap
  big=$(printf '%s\n' "$sources" | qs_long_files "$FILE_LINES")
  count=$(printf '%s' "$big" | grep -c . || true)
  over_cap=$(printf '%s\n' "$big" | awk -v cap="$FILE_HARD_CAP" '$1 > cap {print}')
  if [ -n "$over_cap" ]; then
    regressed "$lang files over $FILE_LINES lines: $count (cap $FILE_HARD_CAP)"
    echo "    over hard cap $FILE_HARD_CAP:"; printf '%s\n' "$over_cap" | sed 's/^/      /'
    return
  fi
  size_ratchet "$lang files over $FILE_LINES lines" "$key" "$count" "$baseline" "$big"
}

web_sources=$(qs_web_sources "$WEB_DIR")
qs_floor "web source listing" "$(printf '%s\n' "$web_sources" | grep -c . || true)" "$WEB_MIN_FILES"
size_filelen "web" WEB_FILELEN_MAX_COUNT "$WEB_FILELEN_MAX_COUNT" "$web_sources"
oxlint_bin=$(qs_oxlint_bin "$REPO_ROOT")
web_cyclo=$(qs_web_cyclo "$oxlint_bin" "$WEB_DIR" "$COMPLEXITY" "$WEB_MIN_FILES")
size_ratchet "web functions over complexity $COMPLEXITY" WEB_CYCLO_MAX_COUNT \
  "$(printf '%s' "$web_cyclo" | grep -c . || true)" "$WEB_CYCLO_MAX_COUNT" "$web_cyclo"

py_sources=$(qs_py_sources "$PY_DIR")
size_filelen "python" PY_FILELEN_MAX_COUNT "$PY_FILELEN_MAX_COUNT" "$py_sources"
ruff_bin=$(qs_ruff_bin "$REPO_ROOT" "$RUFF_VERSION")
py_cyclo=$(printf '%s\n' "$py_sources" | qs_py_cyclo "$ruff_bin" "$COMPLEXITY" "$PY_MIN_FILES")
size_ratchet "python functions over complexity $COMPLEXITY" PY_CYCLO_MAX_COUNT \
  "$(printf '%s' "$py_cyclo" | grep -c . || true)" "$PY_CYCLO_MAX_COUNT" "$py_cyclo"

# --- 6. Boundaries (soak) ---------------------------------------------------
# --- 7. Infra (soak) --------------------------------------------------------
# Both run their own ratchet. While the mode is `report` they print and never
# fail the build; flipping the mode to `enforce` in the thresholds file is the
# whole of the change that makes them blocking.
run_soak() {
  local name=$1 mode=$2; shift 2
  local args=()
  if [ "$mode" = report ]; then args+=(-report-only); fi
  if [ "$UPDATE" -eq 1 ]; then args+=(-update); fi
  echo
  echo "-- $name soak (mode: $mode)"
  if ! "$@" ${args[@]+"${args[@]}"}; then
    fail=1
  fi
}

run_soak boundaries "$BOUNDARIES_MODE" go run ./scripts/boundarycheck
run_soak infra "$INFRA_MODE" go run ./scripts/infracheck

echo
if [ "$UPDATE" -eq 1 ]; then
  echo "baselines refreshed in scripts/quality-thresholds.conf — commit the diff."
  exit 0
fi
if [ "$stale" -ne 0 ]; then
  echo "quality gate FAILED — a baseline is beatable and was left stale."
  echo "A baseline with slack in it re-opens room for a regression nobody sees."
  echo "Counts:   make quality-gate-update    (then commit scripts/quality-thresholds.conf)"
  echo "Coverage: raise the COVERAGE_* floor in scripts/quality-thresholds.conf by hand,"
  echo "          to the CI-measured percentage minus 1.0pp — a local run measures higher."
  fail=1
fi
if [ "$fail" -ne 0 ]; then
  echo "quality gate FAILED — see scripts/quality-thresholds.conf for the thresholds."
  exit 1
fi
echo "quality gate passed."
