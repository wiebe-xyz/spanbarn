#!/usr/bin/env python3
"""Asserts that Deploy Production waits for the release tag instead of timing out.

Run 46530115272 (2026-11-30) went red because the preflight gave up after a
fixed 10 minutes while CI for the commit still ran on a busy host. The wait now
follows the CI and Binary Release runs: it goes on while they run and ends red
only when one of them finished without a tag. scripts/wait-release-tag.sh is run
here against stub `git` and `gh` commands that replay one state per poll.

Run with:  python3 -m unittest discover -s scripts -p 'test_*.py'
"""

from __future__ import annotations

import os
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parent.parent
SCRIPT = ROOT / "scripts" / "wait-release-tag.sh"
WORKFLOW = ROOT / ".github" / "workflows" / "deploy-production.yml"

SHA = "aa7c08d3ab2b70389664538da632b24e86222bef"

# The stubs read the poll number from `count` (bumped by each `git fetch --tags`)
# and take the state from the newest step-N.env at or below it.
GIT = r"""#!/bin/sh
d="$STUB_DIR"
n=$(cat "$d/count" 2>/dev/null || echo 0)
state() { f=""; i=0; while [ "$i" -le "$n" ]; do [ -f "$d/step-$i.env" ] && f="$d/step-$i.env"; i=$((i+1)); done; . "$f"; }
case "$1 $2" in
  "fetch --tags") echo $((n+1)) > "$d/count" ;;
  "fetch -q") ;;
  "tag --points-at") state; [ -n "$OWN" ] && echo "$OWN" ;;
  "tag --contains") state; [ -n "$NEWER" ] && echo "$NEWER" ;;
  "rev-parse origin/main") state; echo "$MAIN" ;;
  *) echo "unexpected git $*" >&2; exit 2 ;;
esac
exit 0
"""

GH = r"""#!/bin/sh
d="$STUB_DIR"
n=$(cat "$d/count" 2>/dev/null || echo 0)
f=""; i=0; while [ "$i" -le "$n" ]; do [ -f "$d/step-$i.env" ] && f="$d/step-$i.env"; i=$((i+1)); done
. "$f"
case "$*" in
  *workflows/ci.yml/runs*event=push*) echo "$CI" ;;
  *workflows/binary-release.yml/runs*event=workflow_run*) echo "$REL" ;;
  *) echo "unexpected gh $*" >&2; exit 2 ;;
esac
"""


class WaitReleaseTagTest(unittest.TestCase):
    def run_wait(self, steps: list[dict], **env) -> subprocess.CompletedProcess:
        with tempfile.TemporaryDirectory() as tmp:
            bindir = Path(tmp) / "bin"
            bindir.mkdir()
            for name, body in (("git", GIT), ("gh", GH)):
                path = bindir / name
                path.write_text(body)
                path.chmod(path.stat().st_mode | stat.S_IXUSR)
            for i, step in enumerate(steps):
                base = {"OWN": "", "NEWER": "", "CI": "none", "REL": "none", "MAIN": SHA}
                base.update(step)
                (Path(tmp) / f"step-{i}.env").write_text("".join(f"{k}='{v}'\n" for k, v in base.items()))
            full = {
                **os.environ,
                "PATH": f"{bindir}:{os.environ['PATH']}",
                "STUB_DIR": tmp,
                "REPO": "o/r",
                "POLL_SECONDS": "0",
                **env,
            }
            return subprocess.run(
                ["bash", str(SCRIPT), SHA], env=full, capture_output=True, text=True, timeout=60
            )

    def test_a_tag_already_there_is_returned(self):
        r = self.run_wait([{"OWN": "v0.3.589", "CI": "completed success"}])
        self.assertEqual((r.returncode, r.stdout.strip()), (0, "tag=v0.3.589"), r.stderr)

    def test_a_slow_ci_run_delays_instead_of_failing(self):
        steps = [{"CI": "none"}, {"CI": "queued -"}, {"CI": "in_progress -"}] + [
            {"CI": "completed success", "REL": "none"},
            {"CI": "completed success", "REL": "in_progress -"},
            {"CI": "completed success", "REL": "completed success", "OWN": "v0.3.589"},
        ]
        r = self.run_wait(steps)
        self.assertEqual((r.returncode, r.stdout.strip()), (0, "tag=v0.3.589"), r.stderr)
        self.assertIn("waiting for it", r.stderr)

    def test_a_failed_ci_run_ends_red(self):
        r = self.run_wait([{"CI": "in_progress -"}, {"CI": "completed failure"}])
        self.assertEqual(r.returncode, 1)
        self.assertIn("ended as failure", r.stderr)

    def test_a_failed_ci_run_behind_main_defers_to_the_newer_commit(self):
        r = self.run_wait([{"CI": "completed cancelled", "MAIN": "f" * 40}])
        self.assertEqual((r.returncode, r.stdout.strip()), (0, "behind"), r.stderr)

    def test_a_newer_tag_covers_the_commit(self):
        r = self.run_wait([{"CI": "in_progress -"}, {"NEWER": "v0.3.590", "MAIN": "f" * 40}])
        self.assertEqual((r.returncode, r.stdout.strip()), (0, "covered=v0.3.590"), r.stderr)

    def test_a_finished_release_without_a_tag_ends_red(self):
        r = self.run_wait([{"CI": "completed success", "REL": "completed success"}])
        self.assertEqual(r.returncode, 1)
        self.assertIn("without a tag", r.stderr)

    def test_a_finished_release_without_a_tag_behind_main_defers(self):
        r = self.run_wait([{"CI": "completed success", "REL": "completed success", "MAIN": "f" * 40}])
        self.assertEqual((r.returncode, r.stdout.strip()), (0, "behind"), r.stderr)

    def test_the_wait_has_an_upper_bound(self):
        r = self.run_wait([{"CI": "in_progress -"}], MAX_WAIT_SECONDS="0")
        self.assertEqual(r.returncode, 1)
        self.assertIn("no release tag", r.stderr)


class PreflightWiringTest(unittest.TestCase):
    def setUp(self):
        self.wf = yaml.safe_load(WORKFLOW.read_text())
        self.preflight = self.wf["jobs"]["preflight"]

    def test_preflight_uses_the_wait_script_not_a_fixed_loop(self):
        script = "\n".join(str(s.get("run", "")) for s in self.preflight["steps"])
        self.assertIn("scripts/wait-release-tag.sh", script)
        self.assertNotIn("seq 1 40", script)
        self.assertNotIn("sleep 15", script)

    def test_preflight_can_outlast_a_slow_ci_run(self):
        self.assertGreaterEqual(self.preflight["timeout-minutes"], 190)
        self.assertEqual(self.wf["permissions"].get("actions"), "read")
        self.assertIn("GH_TOKEN", self.preflight["env"])
        self.assertIn("REPO", self.preflight["env"])


if __name__ == "__main__":
    unittest.main()
