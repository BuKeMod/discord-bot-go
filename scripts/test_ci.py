"""Simulate the release gates in ci.yml. Requires Python 3.9+ and PyYAML."""

from graphlib import TopologicalSorter
from pathlib import Path
import unittest

import yaml


workflow = Path(__file__).resolve().parents[1] / ".github/workflows/ci.yml"
jobs = yaml.safe_load(workflow.read_text(encoding="utf-8"))["jobs"]


def simulate(event, ref, failed=None):
    # Model the implicit success() gate and only the tag condition used here.
    dependencies = {}
    for name, job in jobs.items():
        needs = job.get("needs", [])
        dependencies[name] = [needs] if isinstance(needs, str) else needs
    results = {}
    for name in TopologicalSorter(dependencies).static_order():
        job = jobs[name]
        allowed = all(results[parent] == "success" for parent in dependencies[name])
        if "if" in job:
            if job["if"] != "github.event_name == 'push' && startsWith(github.ref, 'refs/tags/v')":
                raise AssertionError(f"Unmodelled condition on {name}")
            allowed &= event == "push" and ref.startswith("refs/tags/v")
        if not allowed:
            results[name] = "skipped"
        elif name == failed and not job.get("continue-on-error"):
            results[name] = "failure"
        else:
            results[name] = "success"
    return results


class ReleaseGates(unittest.TestCase):
    def test_checks_run_independently(self):
        checks = jobs["checks"]
        self.assertFalse(checks.get("needs"))
        self.assertFalse(checks["strategy"]["fail-fast"])
        rows = checks["strategy"]["matrix"]["include"]
        self.assertEqual(len(rows), len({row["name"] for row in rows}))
        self.assertEqual(checks["name"], "${{ matrix.name }}")
        commands = [row["command"] for row in rows]
        for command in ("go vet ./...", "go run ./cmd/featuregen -check",
                        "go test -count=1 ./...", "go test -race ./..."):
            self.assertIn(command, commands)
        self.assertTrue(any("gofmt -l ." in cmd for cmd in commands))
        self.assertIn("${{ matrix.command }}", [step.get("run") for step in checks["steps"]])
        self.assertFalse(any(step.get("continue-on-error") for step in checks["steps"]))

    def test_failed_job_blocks_draft_on_version_tag(self):
        for failed in ("checks", "verify", "attest"):
            with self.subTest(failed=failed):
                result = simulate("push", "refs/tags/v1.2.3", failed)
                self.assertEqual(result["draft"], "skipped")
                if failed == "checks":
                    self.assertEqual(result["verify"], "skipped")
                    self.assertEqual(result["attest"], "skipped")

    def test_only_version_tag_push_attests_and_drafts(self):
        for event, ref, expected in (
            ("push", "refs/tags/v1.2.3", "success"),
            ("push", "refs/tags/nightly", "skipped"),
            ("push", "refs/heads/main", "skipped"),
            ("pull_request", "refs/pull/5/merge", "skipped"),
            ("workflow_dispatch", "refs/tags/v1.2.3", "skipped"),
        ):
            with self.subTest(event=event, ref=ref):
                result = simulate(event, ref)
                self.assertEqual(result["attest"], expected)
                self.assertEqual(result["draft"], expected)


if __name__ == "__main__":
    unittest.main()
