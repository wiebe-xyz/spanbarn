#!/usr/bin/env python3
"""Asserts that Deploy Production starts on events and holds no runner waiting.

Run 46530115272 (2026-11-30) went red because the preflight gave up after a
fixed 10 minutes while CI for the commit still ran on a busy host. A longer
wait would hold a self-hosted runner exactly when the host is short of them, so
the workflow now starts on the completion of "Build and Deploy Testing" and of
"Binary Release". scripts/release-ready.sh decides at once whether the commit
has both its green testing run and its tag; the event that comes second deploys.
The script runs here against stub `git`, `gh` and `curl` commands.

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
SCRIPT = ROOT / "scripts" / "release-ready.sh"
WORKFLOW = ROOT / ".github" / "workflows" / "deploy-production.yml"

SHA = "aa7c08d3ab2b70389664538da632b24e86222bef"
OTHER = "f" * 40

GIT = r"""#!/bin/sh
. "$STUB_DIR/state.env"
case "$1 $2" in
  "fetch --tags"|"fetch -q") ;;
  "tag --points-at") [ -n "$OWN" ] && echo "$OWN" ;;
  "tag --contains") [ -n "$NEWER" ] && echo "$NEWER" ;;
  "rev-parse origin/main") echo "$MAIN" ;;
  *) echo "unexpected git $*" >&2; exit 2 ;;
esac
exit 0
"""

GH = r"""#!/bin/sh
. "$STUB_DIR/state.env"
case "$*" in
  *workflows/build-and-test.yml/runs*event=push*) echo "$TESTING" ;;
  *) echo "unexpected gh $*" >&2; exit 2 ;;
esac
"""

CURL = r"""#!/bin/sh
. "$STUB_DIR/state.env"
[ -n "$LIVE" ] || exit 22
echo "{\"version\":\"v0.3.588\",\"commit\":\"$LIVE\"}"
"""


class ReleaseReadyTest(unittest.TestCase):
    def ready(self, **state) -> subprocess.CompletedProcess:
        base = {"OWN": "", "NEWER": "", "TESTING": "completed success", "MAIN": SHA, "LIVE": "1" * 40}
        base.update(state)
        with tempfile.TemporaryDirectory() as tmp:
            bindir = Path(tmp) / "bin"
            bindir.mkdir()
            for name, body in (("git", GIT), ("gh", GH), ("curl", CURL)):
                path = bindir / name
                path.write_text(body)
                path.chmod(path.stat().st_mode | stat.S_IXUSR)
            (Path(tmp) / "state.env").write_text("".join(f"{k}='{v}'\n" for k, v in base.items()))
            env = {**os.environ, "PATH": f"{bindir}:{os.environ['PATH']}", "STUB_DIR": tmp, "REPO": "o/r"}
            return subprocess.run(["bash", str(SCRIPT), SHA], env=env, capture_output=True, text=True, timeout=60)

    def assertResult(self, expected: str, **state):
        r = self.ready(**state)
        self.assertEqual((r.returncode, r.stdout.strip()), (0, expected), r.stderr)

    def test_a_tagged_commit_with_green_testing_deploys(self):
        self.assertResult("deploy=v0.3.589", OWN="v0.3.589")

    def test_a_commit_without_its_tag_waits_for_the_release_event(self):
        self.assertResult("skip=tag-pending")

    def test_a_commit_main_moved_past_defers_to_the_newer_commit(self):
        self.assertResult("skip=behind", MAIN=OTHER)

    def test_a_newer_tag_covers_the_commit(self):
        self.assertResult("skip=covered:v0.3.590", NEWER="v0.3.590", MAIN=OTHER)

    def test_running_testing_waits_for_the_testing_event(self):
        self.assertResult("skip=testing-pending", OWN="v0.3.589", TESTING="in_progress -")

    def test_no_testing_run_yet_waits(self):
        self.assertResult("skip=testing-pending", OWN="v0.3.589", TESTING="none")

    def test_red_testing_deploys_nothing(self):
        self.assertResult("skip=testing-red", OWN="v0.3.589", TESTING="completed failure")
        self.assertResult("skip=testing-red", OWN="v0.3.589", TESTING="completed cancelled")

    def test_the_second_event_of_a_deployed_commit_does_nothing(self):
        self.assertResult("skip=already-live", OWN="v0.3.589", LIVE=SHA)

    def test_an_unreachable_production_does_not_block_a_deploy(self):
        self.assertResult("deploy=v0.3.589", OWN="v0.3.589", LIVE="")


class WorkflowWiringTest(unittest.TestCase):
    def setUp(self):
        self.wf = yaml.safe_load(WORKFLOW.read_text())
        # PyYAML reads the bare key `on` as True.
        self.triggers = self.wf.get("on") or self.wf[True]
        self.preflight = self.wf["jobs"]["preflight"]

    def test_it_starts_on_testing_and_on_the_release(self):
        run = self.triggers["workflow_run"]
        self.assertEqual(set(run["workflows"]), {"Build and Deploy Testing", "Binary Release"})
        self.assertEqual(run["types"], ["completed"])

    def test_preflight_decides_in_one_pass_and_holds_no_runner_waiting(self):
        script = "\n".join(str(s.get("run", "")) for s in self.preflight["steps"])
        self.assertIn("scripts/release-ready.sh", script)
        for waiting in ("seq 1 40", "sleep "):
            self.assertNotIn(waiting, script)
        self.assertLessEqual(self.preflight["timeout-minutes"], 20)

    def test_preflight_can_read_the_runs_and_tags(self):
        self.assertEqual(self.wf["permissions"].get("actions"), "read")
        self.assertIn("GH_TOKEN", self.preflight["env"])
        self.assertIn("REPO", self.preflight["env"])

    def test_a_red_testing_run_never_starts_a_deploy(self):
        condition = str(self.preflight["if"])
        self.assertIn("'Build and Deploy Testing'", condition)
        self.assertIn("conclusion == 'success'", condition)

    def test_a_second_ready_event_does_not_deploy_again(self):
        steps = self.wf["jobs"]["deploy"]["steps"]
        live = steps[0]
        self.assertEqual(live.get("id"), "live")
        self.assertEqual(live.get("if"), "github.event_name == 'workflow_run'")
        self.assertIn("/api/v1/version", live["run"])
        self.assertIn("skip=true", live["run"])
        for step in steps[1:]:
            name = step.get("name") or step.get("uses")
            self.assertIn("steps.live.outputs.skip != 'true'", str(step.get("if", "")), f"{name} must follow the skip")

    def test_the_deploy_job_holds_the_production_group(self):
        group = self.wf["jobs"]["deploy"]["concurrency"]
        self.assertEqual(group["group"], "deploy-production")
        self.assertIs(group["cancel-in-progress"], False)


if __name__ == "__main__":
    unittest.main()
