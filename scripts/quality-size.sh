# quality-size.sh — file-length and complexity measurement for the web app
# (TypeScript) and the Python SDK, sourced by scripts/quality-gate.sh and
# exercised against fixtures by scripts/quality-size.test.sh.
#
# The Go side is measured inline in quality-gate.sh with gocyclo and wc. The
# two other languages get the same two metrics here:
#
#   file length — production source files over a line limit, tests excluded
#   complexity  — functions over a cyclomatic limit, tests excluded
#
# Tools: oxlint's `complexity` rule for TypeScript (the oxlint the web app
# already pins in web/package.json) and ruff's C901 for Python (pinned by
# RUFF_VERSION in scripts/quality-thresholds.conf, installed into a venv under
# .cache). A measurement that cannot run exits 2. Zero offenders from a tool
# that read nothing must never pass for a clean tree, so each measurement also
# checks that it analysed at least a floor of files.
#
# Nothing here reads a threshold from the environment: the caller passes every
# number in, and quality-gate.sh takes them from the committed conf.

# qs_web_sources DIR — TypeScript production sources under DIR.
qs_web_sources() {
  find "$1" -type f \( -name '*.ts' -o -name '*.tsx' \) \
    ! -name '*.test.ts' ! -name '*.test.tsx' ! -name '*.d.ts' \
    ! -path '*/node_modules/*' | sort
}

# qs_py_sources DIR — Python production sources under DIR.
qs_py_sources() {
  find "$1" -type f -name '*.py' \
    ! -path '*/tests/*' ! -path '*/node_modules/*' ! -path '*/.venv/*' \
    ! -name 'test_*.py' ! -name '*_test.py' ! -name 'conftest.py' | sort
}

# qs_long_files LIMIT — read file paths on stdin, print "LINES PATH" for each
# one with more than LIMIT lines.
qs_long_files() {
  local limit=$1 f
  while IFS= read -r f; do
    [ -n "$f" ] || continue
    wc -l < "$f" | awk -v t="$limit" -v p="$f" '$1 > t { print $1 " " p }'
  done
}

# qs_floor WHAT FOUND MIN — exit 2 when a measurement read fewer than MIN files.
qs_floor() {
  local what=$1 found=$2 min=$3
  if [ "$found" -lt "$min" ]; then
    echo "quality gate: $what read $found file(s), expected at least $min: the measurement did not read the tree" >&2
    exit 2
  fi
}

# qs_oxlint_bin ROOT — path of the oxlint the web app pins, or exit 2.
qs_oxlint_bin() {
  local bin="$1/web/node_modules/.bin/oxlint"
  if [ ! -x "$bin" ]; then
    echo "quality gate: oxlint not found at $bin" >&2
    echo "Install the web dependencies first: pnpm install --frozen-lockfile" >&2
    exit 2
  fi
  printf '%s' "$bin"
}

# qs_web_cyclo OXLINT DIR LIMIT MINFILES — print one "FILE: MESSAGE" line per
# function over LIMIT in the TypeScript under DIR, tests excluded.
qs_web_cyclo() {
  local oxlint=$1 dir=$2 limit=$3 min=$4 cfg out files
  cfg=$(mktemp)
  cat > "$cfg" <<JSON
{
  "plugins": [],
  "categories": { "correctness": "off" },
  "rules": { "complexity": ["error", { "max": $limit }] },
  "ignorePatterns": ["**/*.test.ts", "**/*.test.tsx", "**/*.d.ts", "**/node_modules/**"]
}
JSON
  out=$("$oxlint" -c "$cfg" --format json "$dir" 2>/dev/null) || true
  rm -f "$cfg"
  files=$(printf '%s' "$out" | jq -r '.number_of_files // 0' 2>/dev/null) || files=0
  qs_floor "oxlint complexity" "${files:-0}" "$min"
  printf '%s' "$out" | jq -r '.diagnostics[] | select(.code == "eslint(complexity)") | "\(.filename): \(.message)"'
}

# qs_ruff_bin ROOT VERSION — path of the pinned ruff, installing it into
# ROOT/.cache/quality-venv when the venv does not hold that version. Exit 2 when
# it cannot be had.
qs_ruff_bin() {
  local root=$1 version=$2 venv bin
  venv="$root/.cache/quality-venv"
  bin="$venv/bin/ruff"
  if [ -x "$bin" ] && [ "$("$bin" --version 2>/dev/null)" = "ruff $version" ]; then
    printf '%s' "$bin"
    return 0
  fi
  if ! { python3 -m venv "$venv" >&2 && "$venv/bin/python" -m pip install --quiet --disable-pip-version-check "ruff==$version" >&2; }; then
    echo "quality gate: could not install ruff==$version into $venv" >&2
    exit 2
  fi
  if [ "$("$bin" --version 2>/dev/null)" != "ruff $version" ]; then
    echo "quality gate: $bin is not ruff $version" >&2
    exit 2
  fi
  printf '%s' "$bin"
}

# qs_py_cyclo RUFF LIMIT MINFILES — read Python source paths on stdin and print
# one line per function over LIMIT (ruff C901).
qs_py_cyclo() {
  local ruff=$1 limit=$2 min=$3 files out
  files=$(cat)
  qs_floor "ruff complexity" "$(printf '%s\n' "$files" | grep -c . || true)" "$min"
  # --isolated ignores the project's [tool.ruff] table, so the rule set is
  # exactly C901 at the committed limit. Exit 0 is clean, 1 is findings, and
  # anything else is ruff failing to run, which is never a pass.
  local rc=0 args=() f
  while IFS= read -r f; do
    if [ -n "$f" ]; then args+=("$f"); fi
  done <<< "$files"
  out=$("$ruff" check --isolated --no-cache --select C901 \
    --config "lint.mccabe.max-complexity = $limit" --output-format concise "${args[@]}" 2>&1) || rc=$?
  if [ "$rc" -gt 1 ]; then
    echo "quality gate: ruff failed (exit $rc):" >&2
    printf '%s\n' "$out" >&2
    exit 2
  fi
  printf '%s\n' "$out" | grep ' C901 ' || true
}
