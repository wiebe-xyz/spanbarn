#!/usr/bin/env bash
# Decides, without waiting, whether a main commit is ready to go to production.
#
# Deploy Production starts on two events: "Build and Deploy Testing" completed
# and "Binary Release" completed. The commit is ready once both are done for it:
# testing and staging are green and the release tag exists. Whichever event
# comes second finds the commit ready and deploys it; the first one finds it not
# ready and ends at once, holding no runner while CI and the release take as
# long as a busy host needs. A fixed timer in the preflight used to turn that
# delay into a red deploy (run 46530115272, 2026-11-30).
#
# Usage: release-ready.sh <sha>
# Output on stdout, one line:
#   deploy=<vX.Y.Z>        ready; the tag is on <sha>
#   skip=covered:<vX.Y.Z>  a newer tag contains <sha>; the run for it deploys it
#   skip=behind            main moved past <sha> and it has no tag; the newer
#                          commit's run deploys it
#   skip=tag-pending       no tag yet; the Binary Release run triggers this again
#   skip=testing-pending   testing is still running; its completion triggers this
#   skip=testing-red       testing did not succeed; nothing is deployed
#   skip=already-live      production already serves <sha>
#
# Environment: REPO (owner/name) and GH_TOKEN for gh; PROD_URL (default
# https://spanbarn.wiebe.xyz).
set -euo pipefail

SHA="${1:?usage: release-ready.sh <sha>}"
REPO="${REPO:?REPO is required}"
PROD_URL="${PROD_URL:-https://spanbarn.wiebe.xyz}"

git fetch --tags --force -q
git fetch -q origin main || true

# "<status> <conclusion>" of the newest push run of the testing workflow.
testing=$(gh api "repos/${REPO}/actions/workflows/build-and-test.yml/runs?head_sha=${SHA}&event=push&per_page=10" \
  --jq '.workflow_runs | sort_by(.created_at) | last | if . == null then "none" else "\(.status) \(.conclusion // "-")" end')

version=$(git tag --points-at "${SHA}" -l 'v*' --sort=-version:refname | head -1)
if [ -z "${version}" ]; then
  newer=$(git tag --contains "${SHA}" -l 'v*' --sort=-version:refname | head -1)
  if [ -n "${newer}" ]; then
    echo "skip=covered:${newer}"
  elif [ "$(git rev-parse origin/main)" != "${SHA}" ]; then
    echo "skip=behind"
  else
    echo "skip=tag-pending"
  fi
  exit 0
fi

case "${testing}" in
  "completed success") ;;
  "completed "*) echo "skip=testing-red"; exit 0 ;;
  *) echo "skip=testing-pending"; exit 0 ;;
esac

# The second trigger of a ready commit finds the first one's deploy done.
live=$(curl -fsS --max-time 15 "${PROD_URL}/api/v1/version" 2>/dev/null |
  sed -nE 's/.*"commit":"([^"]+)".*/\1/p' || true)
if [ "${live}" = "${SHA}" ]; then
  echo "skip=already-live"
  exit 0
fi

echo "deploy=${version}"
