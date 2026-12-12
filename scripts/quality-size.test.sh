#!/usr/bin/env bash
#
# quality-size.test.sh — tests for the web and Python measurements the quality
# gate ratchets (scripts/quality-size.sh), driven against fixture trees that
# never touch the real one: a file one line over the limit, a function one
# branch over, tests that must not count, and a tool that read nothing.
#
# Needs the web app's oxlint (pnpm install) and the pinned ruff, which the
# library installs under .cache. Neither is optional: a test that skips for a
# missing tool is a gate that passes without running.
#
# Run with `make quality-gate-test`.
set -uo pipefail

SCRIPT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -- "$SCRIPT_DIR/.." && pwd)
# shellcheck source=scripts/quality-lib.sh
. "$SCRIPT_DIR/quality-lib.sh"
# shellcheck source=scripts/quality-size.sh
. "$SCRIPT_DIR/quality-size.sh"
QG_THRESHOLDS_FILE="$SCRIPT_DIR/quality-thresholds.conf"

pass=0
fail=0
check() {
  local name=$1 want=$2 got=$3
  if [ "$want" = "$got" ]; then
    pass=$((pass + 1))
    printf '  ok   %s\n' "$name"
  else
    fail=$((fail + 1))
    printf '  FAIL %s: want %q, got %q\n' "$name" "$want" "$got"
  fi
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

OXLINT=$(qs_oxlint_bin "$REPO_ROOT") || exit 2
RUFF=$(qs_ruff_bin "$REPO_ROOT" "$(qg_threshold RUFF_VERSION)") || exit 2

# lines N — N lines of a comment, to size a fixture file.
lines() { awk -v n="$1" 'BEGIN { for (i = 0; i < n; i++) print "// line " i }'; }
# ts_fn NAME BRANCHES — a TypeScript function of complexity BRANCHES + 1.
ts_fn() {
  echo "export function $1(a: number): number {"
  echo "  let x = 0"
  for _ in $(seq 1 "$2"); do echo "  if (a > x) x++"; done
  echo "  return x"
  echo "}"
}
# py_fn NAME BRANCHES — a Python function of complexity BRANCHES + 1.
py_fn() {
  echo "def $1(a):"
  echo "    x = 0"
  for _ in $(seq 1 "$2"); do echo "    if a > x:"; echo "        x += 1"; done
  echo "    return x"
}

echo "== quality-size =="

# --- source listing: tests and declaration files never count ----------------
W="$TMP/web/src"
mkdir -p "$W/pages"
lines 500 > "$W/pages/exact.ts"
lines 501 > "$W/pages/over.tsx"
lines 900 > "$W/pages/over.test.tsx"
lines 900 > "$W/types.d.ts"
check "web sources leave out tests and declarations" \
  "$W/pages/exact.ts $W/pages/over.tsx" "$(qs_web_sources "$W" | tr '\n' ' ' | sed 's/ $//')"

P="$TMP/sdk"
mkdir -p "$P/pkg" "$P/tests"
lines 3 > "$P/pkg/mod.py"
lines 3 > "$P/tests/test_mod.py"
lines 3 > "$P/pkg/test_helper.py"
lines 3 > "$P/pkg/conftest.py"
check "python sources leave out tests" "$P/pkg/mod.py" "$(qs_py_sources "$P")"

# --- file length -------------------------------------------------------------
check "a file on the limit is not long" "" "$(printf '%s\n' "$W/pages/exact.ts" | qs_long_files 500)"
check "a file one line over is long" "501 $W/pages/over.tsx" "$(printf '%s\n' "$W/pages/over.tsx" | qs_long_files 500)"
check "an empty list has no long files" "" "$(printf '' | qs_long_files 500)"

# --- web complexity ----------------------------------------------------------
F="$TMP/cx/src"
mkdir -p "$F"
ts_fn atLimit 14 > "$F/a.ts"
ts_fn overLimit 15 > "$F/b.ts"
ts_fn inTest 30 > "$F/c.test.ts"
out=$(qs_web_cyclo "$OXLINT" "$F" 15 1)
check "one function over the limit is one offender" "1" "$(printf '%s' "$out" | grep -c .)"
case "$out" in
  *"b.ts"*"overLimit"*) check "and it names the function" "yes" "yes" ;;
  *) check "and it names the function" "yes" "no: $out" ;;
esac
rm "$F/b.ts"
check "functions at the limit and in tests are clean" "0" "$(qs_web_cyclo "$OXLINT" "$F" 15 1 | grep -c . || true)"

# --- a measurement that read nothing exits 2, never reads as clean -----------
mkdir -p "$TMP/empty"
(qs_web_cyclo "$OXLINT" "$TMP/empty" 15 1 >/dev/null 2>&1)
check "web complexity over an empty tree exits 2" "2" "$?"
(qs_web_cyclo "$OXLINT" "$F" 15 5 >/dev/null 2>&1)
check "web complexity under its file floor exits 2" "2" "$?"
(printf '' | qs_py_cyclo "$RUFF" 15 1 >/dev/null 2>&1)
check "python complexity over no files exits 2" "2" "$?"
printf '#!/bin/sh\necho boom >&2\nexit 3\n' > "$TMP/broken-ruff"
chmod +x "$TMP/broken-ruff"
(printf '%s\n' "$P/pkg/mod.py" | qs_py_cyclo "$TMP/broken-ruff" 15 1 >/dev/null 2>&1)
check "a ruff that fails to run exits 2" "2" "$?"
(qs_oxlint_bin "$TMP/nowhere" >/dev/null 2>&1)
check "a missing oxlint exits 2" "2" "$?"

# --- python complexity --------------------------------------------------------
py_fn at_limit 14 > "$P/pkg/mod.py"
check "a python function at the limit is clean" "0" "$(qs_py_sources "$P" | qs_py_cyclo "$RUFF" 15 1 | grep -c . || true)"
py_fn over_limit 15 > "$P/pkg/mod.py"
py_fn in_a_test 30 > "$P/tests/test_mod.py"
out=$(qs_py_sources "$P" | qs_py_cyclo "$RUFF" 15 1)
check "a python function over the limit is one offender" "1" "$(printf '%s' "$out" | grep -c .)"
case "$out" in
  *over_limit*) check "and it names the function" "yes" "yes" ;;
  *) check "and it names the function" "yes" "no: $out" ;;
esac

# --- the ratchet decision for these counts is the shared one -----------------
check "more offenders than the baseline fails" "over" "$(qg_cmp_count 14 13)"
check "offenders on the baseline pass" "ok" "$(qg_cmp_count 13 13)"
check "fewer offenders than the baseline is stale" "stale" "$(qg_cmp_count 12 13)"

# --- the committed conf carries every key the size section reads --------------
missing=""
for key in WEB_FILELEN_MAX_COUNT WEB_CYCLO_MAX_COUNT WEB_MIN_FILES \
           PY_FILELEN_MAX_COUNT PY_CYCLO_MAX_COUNT PY_MIN_FILES RUFF_VERSION; do
  (qg_threshold "$key" >/dev/null 2>&1) || missing="$missing $key"
done
check "the committed file defines the web and python thresholds" "" "$missing"

echo
if [ "$fail" -ne 0 ]; then
  echo "quality-size: $fail failed, $pass passed"
  exit 1
fi
echo "quality-size: $pass passed"
