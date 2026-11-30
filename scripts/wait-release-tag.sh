#!/usr/bin/env bash
# Waits for the release tag of a main commit, for Deploy Production's preflight.
#
# Binary Release cuts the tag after CI passed on the commit, so on a busy host
# the tag can come half an hour after the testing deploy finished. A fixed timer
# turned that delay into a red deploy (run 46530115272, 2026-11-30). This waits
# on the state of the real runs instead: it keeps going while CI and Binary
# Release are still running and stops, red, only when one of them ended without
# producing the tag.
#
# Usage: wait-release-tag.sh <sha>
# Output on stdout, one line:
#   tag=<vX.Y.Z>      the tag on <sha>; deploy it
#   covered=<vX.Y.Z>  a newer tag contains <sha>; its own run deploys it
#   behind            main moved past <sha> and it will get no tag; the newer
#                     commit's run deploys it
# Exit 1 with a message on stderr when CI or the release ended without a tag on
# the head of main, or when MAX_WAIT_SECONDS passed.
#
# Environment: REPO (owner/name) and GH_TOKEN for the gh calls; POLL_SECONDS
# (default 60); MAX_WAIT_SECONDS (default 10800).
set -euo pipefail

SHA="${1:?usage: wait-release-tag.sh <sha>}"
REPO="${REPO:?REPO is required}"
POLL_SECONDS="${POLL_SECONDS:-60}"
MAX_WAIT_SECONDS="${MAX_WAIT_SECONDS:-10800}"

# "<status> <conclusion>" of the newest run of a workflow for the commit, "none"
# when there is no run yet. CI runs on push; Binary Release runs on the CI
# workflow_run event and reports the head commit of that CI run.
run_state() {
  gh api "repos/${REPO}/actions/workflows/$1/runs?head_sha=${SHA}&event=$2&per_page=10" \
    --jq '.workflow_runs | sort_by(.created_at) | last | if . == null then "none" else "\(.status) \(.conclusion // "-")" end'
}

behind_main() {
  [ "$(git rev-parse origin/main)" != "${SHA}" ]
}

started=$(date +%s)
until false; do
  # The run states come before the tags: a run that finished before this read
  # has pushed its tag before the fetch below, so "finished, no tag" is not a
  # race with the tag arriving.
  ci=$(run_state ci.yml push)
  release=none
  if [ "${ci}" = "completed success" ]; then
    release=$(run_state binary-release.yml workflow_run)
  fi

  git fetch --tags --force -q
  git fetch -q origin main || true

  version=$(git tag --points-at "${SHA}" -l 'v*' --sort=-version:refname | head -1)
  if [ -n "${version}" ]; then
    echo "tag=${version}"
    exit 0
  fi
  newer=$(git tag --contains "${SHA}" -l 'v*' --sort=-version:refname | head -1)
  if [ -n "${newer}" ]; then
    echo "covered=${newer}"
    exit 0
  fi

  case "${ci}" in
    "completed success") ;;
    "completed "*)
      if behind_main; then echo "behind"; exit 0; fi
      echo "ERROR: CI for ${SHA} ended as ${ci#completed }; Binary Release cuts no tag" >&2
      exit 1
      ;;
    *) echo "CI for ${SHA}: ${ci}; waiting for it" >&2 ;;
  esac

  case "${release}" in
    "completed "*)
      # The release run finished and no tag is on the commit or after it.
      if behind_main; then echo "behind"; exit 0; fi
      echo "ERROR: Binary Release for ${SHA} ended as ${release#completed } without a tag" >&2
      exit 1
      ;;
    none) ;;
    *) echo "Binary Release for ${SHA}: ${release}; waiting for the tag" >&2 ;;
  esac

  if [ $(( $(date +%s) - started )) -ge "${MAX_WAIT_SECONDS}" ]; then
    echo "ERROR: no release tag for ${SHA} after ${MAX_WAIT_SECONDS}s (CI: ${ci})" >&2
    exit 1
  fi
  sleep "${POLL_SECONDS}"
done
