# quality-lib.sh — threshold loading and ratchet comparison for the quality gate.
#
# Sourced by scripts/quality-gate.sh and exercised directly by
# scripts/quality-lib.test.sh. The functions here are pure: they read a
# committed thresholds file and compare numbers. Nothing in this file runs a
# linter or a test suite, which is what makes the ratchet semantics cheap to
# test.

# QG_THRESHOLDS_FILE — path to the committed thresholds file. The caller sets
# it; scripts/quality-gate.sh derives it from its own location and never from
# the environment, so the path itself is not an override either.

# qg_threshold KEY — echo the value of KEY from QG_THRESHOLDS_FILE.
# Exits 2 if the file is missing or the key is not in it. A threshold that
# cannot be read is a hard error, never a default: "did not run" must not look
# like "passed".
qg_threshold() {
  local key=$1 value
  if [ ! -f "$QG_THRESHOLDS_FILE" ]; then
    echo "quality gate: thresholds file not found: $QG_THRESHOLDS_FILE" >&2
    exit 2
  fi
  value=$(awk -F= -v k="$key" '
    /^[[:space:]]*#/ { next }
    /^[[:space:]]*$/ { next }
    $1 == k { print $2; found = 1; exit }
    END { exit !found }
  ' "$QG_THRESHOLDS_FILE") || {
    echo "quality gate: no threshold '$key' in $QG_THRESHOLDS_FILE" >&2
    exit 2
  }
  printf '%s' "$value"
}

# qg_guard_env KEY... — refuse to run if any threshold name is set in the
# environment. Thresholds are committed; an environment override would change
# what CI enforces while leaving no trace in a diff.
qg_guard_env() {
  local key found=""
  for key in "$@"; do
    if [ -n "${!key+set}" ]; then
      found="$found $key"
    fi
  done
  if [ -n "$found" ]; then
    echo "quality gate: threshold(s) set in the environment:${found}" >&2
    echo "Thresholds come from $QG_THRESHOLDS_FILE and nowhere else." >&2
    echo "Unset them, or change the committed value so the change shows up in the diff." >&2
    exit 2
  fi
}

# qg_cmp_count MEASURED BASELINE — echo ok | over | stale.
#   over  = measured exceeds the baseline (new debt)
#   stale = measured is below the baseline (a win nobody locked in)
# A count baseline must sit exactly on the measurement. This is ratchet
# property 3: a baseline with slack in it silently re-opens room for a
# regression.
qg_cmp_count() {
  local measured=$1 baseline=$2
  if [ "$measured" -gt "$baseline" ]; then
    printf 'over'
  elif [ "$measured" -lt "$baseline" ]; then
    printf 'stale'
  else
    printf 'ok'
  fi
}

# qg_cmp_pct MEASURED FLOOR MARGIN — echo ok | under | stale.
#   under = measured is below the floor
#   stale = measured sits more than MARGIN above the floor
# Percentages carry a margin because two Go toolchains in the same pipeline do
# not report identical aggregates; see COVERAGE_STALE_MARGIN in the thresholds
# file.
qg_cmp_pct() {
  awk -v m="$1" -v f="$2" -v s="$3" 'BEGIN {
    if (m + 0 < f + 0)      { printf "under" }
    else if (m + 0 > f + s) { printf "stale" }
    else                    { printf "ok" }
  }'
}

# qg_set_threshold KEY VALUE — rewrite KEY in place in the thresholds file.
# Used only by --update-baseline.
qg_set_threshold() {
  local key=$1 value=$2 tmp
  tmp=$(mktemp)
  awk -F= -v k="$key" -v v="$value" '
    $1 == k && $0 !~ /^[[:space:]]*#/ { print k "=" v; done = 1; next }
    { print }
    END { if (!done) { print k "=" v } }
  ' "$QG_THRESHOLDS_FILE" > "$tmp"
  mv "$tmp" "$QG_THRESHOLDS_FILE"
}

# qg_has_threshold KEY — succeed when KEY is in QG_THRESHOLDS_FILE. Unlike
# qg_threshold it never exits, so a missing per-package floor can be reported
# as a gate finding instead of a crash.
qg_has_threshold() {
  awk -F= -v k="$1" '
    /^[[:space:]]*#/ { next }
    $1 == k { found = 1; exit }
    END { exit !found }
  ' "$QG_THRESHOLDS_FILE"
}

# qg_pkg_key PACKAGE — the threshold name holding a package's coverage floor.
# PACKAGE is an import path or a repo-relative path; the module prefix and a
# leading ./ go, the rest is upper-cased with / and - as underscores:
# github.com/wiebe-xyz/spanbarn/internal/api -> COVERAGE_PKG_INTERNAL_API.
qg_pkg_key() {
  printf 'COVERAGE_PKG_%s' "$(printf '%s' "$1" \
    | sed -e 's#^github.com/wiebe-xyz/spanbarn/##' -e 's#^\./##' \
    | tr 'a-z/-' 'A-Z__')"
}

# qg_pkg_coverage — read `go test -cover` output on stdin and print one line
# per package: "IMPORTPATH PCT" when it has tests, "IMPORTPATH none" when it has
# no test files, "IMPORTPATH nostmt" when it has no statements to cover.
qg_pkg_coverage() {
  awk '
    $1 == "ok" && /coverage:/ {
      if ($0 ~ /no statements/) { print $2, "nostmt"; next }
      for (i = 1; i <= NF; i++) if ($i == "coverage:") { sub(/%/, "", $(i + 1)); print $2, $(i + 1) }
      next
    }
    $1 ~ /^github\.com\// && /coverage:/ { print $1, "none"; next }
    $1 == "?" && /no test files/ { print $2, "none" }
  '
}

# qg_block_total PROFILE... — percent of statements covered across Go cover
# profiles, migration DDL excluded. With -coverpkg a block can appear in several
# profiles; each block counts once and is covered if any line ran it.
qg_block_total() {
  awk '
    FNR == 1 { next }
    {
      split($1, a, ":");
      if (index(a[1], "/migrations/") > 0) next;
      stmts[$1] = $2; if ($3 > 0) hit[$1] = 1;
    }
    END {
      for (b in stmts) { total += stmts[b]; if (b in hit) covered += stmts[b] }
      if (total > 0) printf "%.1f", 100 * covered / total
    }' "$@"
}

# qg_pkg_findings UNTESTED_FILE MARGIN — read the rows qg_pkg_coverage prints on
# stdin and print one line per finding, "FAIL|STALE PACKAGE message", then a
# last line "CHECKED N" counting the packages with tests.
#
#   - a package with tests and no floor, or under its floor     -> FAIL
#   - a package with no tests and no verdict in UNTESTED_FILE   -> FAIL
#   - a floor more than MARGIN under the measurement            -> STALE
#   - a listed package that has tests now                       -> STALE
#   - a floor for a package with no tests or no code            -> STALE
#
# UNTESTED_FILE holds one "path<TAB>verdict" line per package without tests.
qg_pkg_findings() {
  local untested=$1 margin=$2 rows pkg pct rel key floor checked=0 listed
  rows=$(cat)
  while read -r pkg pct; do
    [ -n "$pkg" ] || continue
    rel=${pkg#github.com/wiebe-xyz/spanbarn/}
    listed=0
    if [ -f "$untested" ] && grep -q "^$rel	" "$untested"; then listed=1; fi
    case "$pct" in
      nostmt) continue ;;
      none)
        if [ "$listed" -eq 0 ]; then
          echo "FAIL $rel no tests and no verdict in scripts/coverage-untested.txt"
        fi
        continue ;;
    esac
    checked=$((checked + 1))
    key=$(qg_pkg_key "$pkg")
    if [ "$listed" -eq 1 ]; then
      echo "STALE $rel has tests now ($pct%): drop it from scripts/coverage-untested.txt and add $key"
      continue
    fi
    if ! qg_has_threshold "$key"; then
      echo "FAIL $rel no floor ($pct% measured): add $key to the thresholds file"
      continue
    fi
    floor=$(qg_threshold "$key")
    case "$(qg_cmp_pct "$pct" "$floor" "$margin")" in
      under) echo "FAIL $rel $pct% is under its floor of $floor%" ;;
      stale) echo "STALE $rel $pct% is more than $margin points over its floor of $floor%: raise $key" ;;
    esac
  done <<< "$rows"
  for key in $(grep -oE '^COVERAGE_PKG_[A-Z0-9_]+' "$QG_THRESHOLDS_FILE" || true); do
    listed=0
    while read -r pkg pct; do
      [ -n "$pkg" ] || continue
      if [ "$(qg_pkg_key "$pkg")" = "$key" ] && [ "$pct" != none ] && [ "$pct" != nostmt ]; then listed=1; fi
    done <<< "$rows"
    if [ "$listed" -eq 0 ]; then
      echo "STALE $key is a floor for a package with no tests or no code: delete it"
    fi
  done
  echo "CHECKED $checked"
}
