"""Simulate the release gates in ci.yml. Requires Python 3.9+ and PyYAML."""

from graphlib import TopologicalSorter
from hashlib import sha256
import os
from pathlib import Path
from shutil import which
import subprocess
from tempfile import TemporaryDirectory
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
        self.assertIn("${{ matrix.command }}", [step.get("run") for step in checks["steps"]])
        self.assertFalse(any(step.get("continue-on-error") for step in checks["steps"]))

    def test_format_gate(self):
        rows = jobs["checks"]["strategy"]["matrix"]["include"]
        command = next(row["command"] for row in rows if row["name"] == "Format")
        with TemporaryDirectory() as directory:
            for source, valid in (("package sample\n", True),
                                  ("package  sample\n", False),
                                  ("package\n", False)):
                with self.subTest(source=source):
                    (Path(directory) / "sample.go").write_bytes(source.encode())
                    result = subprocess.run([which("bash"), "-e", "-c", command],
                                            cwd=directory, capture_output=True)
                    self.assertEqual(result.returncode == 0, valid, result)

    def test_failed_job_blocks_draft_on_version_tag(self):
        for failed in ("checks", "verify", "native-tests", "native-package-smoke", "attest"):
            with self.subTest(failed=failed):
                result = simulate("push", "refs/tags/v1.2.3", failed)
                self.assertEqual(result["draft"], "skipped")
                if failed == "checks":
                    self.assertEqual(result["verify"], "skipped")
                    self.assertEqual(result["attest"], "skipped")

    def test_native_tests_run_independently_on_windows_and_macos(self):
        native = jobs["native-tests"]
        self.assertFalse(native.get("needs"))
        platforms = {row["os"] for row in native["strategy"]["matrix"]["include"]}
        self.assertEqual(platforms, {"windows-2022", "macos-15-intel"})
        self.assertIn("go test -count=1 ./...", [step.get("run") for step in native["steps"]])
        self.assertIn("native-tests", jobs["attest"]["needs"])

    def test_native_package_smoke_runs_matching_archive_and_gates_attestation(self):
        native = jobs["native-package-smoke"]
        self.assertEqual(native["needs"], "verify")
        platforms = {row["os"] for row in native["strategy"]["matrix"]["include"]}
        self.assertEqual(platforms, {"windows-2022", "macos-15-intel"})
        commands = [step.get("run", "") for step in native["steps"]]
        self.assertTrue(any("verify_release.py" in command for command in commands))
        self.assertIn("native-package-smoke", jobs["attest"]["needs"])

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

    def test_draft_requires_verified_packages_and_unchanged_tag(self):
        script = next(step["run"] for step in jobs["draft"]["steps"]
                      if step.get("name") == "Draft release for owner review")
        fake_github = r"""
gh() {
  printf '%s\n' "$*" >> github-calls
  case "$1 $2" in
    'attestation verify') [[ "$FIXTURE_MODE" != bad-attestation ]] ;;
    'api repos/example/bot/commits/refs/tags/v1.2.3')
      if [[ "$FIXTURE_MODE" == moved-tag ]]; then
        printf '%s\n' different-commit
      else
        printf '%s\n' "$SOURCE_COMMIT"
      fi ;;
    'release create') return 0 ;;
    *) return 2 ;;
  esac
}
"""
        for mode, expected_calls in (
            ("verified", ("attestation", "attestation", "api", "release")),
            ("bad-checksum", ()),
            ("bad-attestation", ("attestation",)),
            ("moved-tag", ("attestation", "attestation", "api")),
        ):
            with self.subTest(mode=mode), TemporaryDirectory() as directory:
                root = Path(directory)
                packages = root / "packages"
                packages.mkdir()
                payload = b"release fixture\n"
                (packages / "archive.zip").write_bytes(
                    b"corrupted" if mode == "bad-checksum" else payload)
                (packages / "SHA256SUMS").write_bytes(
                    f"{sha256(payload).hexdigest()}  archive.zip\n".encode("ascii"))
                env = dict(os.environ, LC_ALL="C", FIXTURE_MODE=mode, GITHUB_REPOSITORY="example/bot",
                           GITHUB_REF="refs/tags/v1.2.3", VERSION="v1.2.3",
                           SOURCE_COMMIT="reviewed-commit")
                result = subprocess.run([which("bash"), "-e", "-c", fake_github + script],
                                        cwd=directory, env=env, capture_output=True)
                self.assertEqual(result.returncode == 0, mode == "verified", result.stderr)
                call_log = root / "github-calls"
                calls = call_log.read_text().splitlines() if call_log.exists() else []
                self.assertEqual(tuple(call.split()[0] for call in calls), expected_calls)
                if mode == "verified":
                    for artifact, call in zip(("SHA256SUMS", "archive.zip"), calls):
                        self.assertIn(f"attestation verify packages/{artifact}", call)
                        self.assertIn("--signer-workflow example/bot/.github/workflows/ci.yml", call)
                        self.assertIn("--source-ref refs/tags/v1.2.3", call)
                        self.assertIn("--source-digest reviewed-commit", call)
                        self.assertIn("--deny-self-hosted-runners", call)
                    self.assertIn("--verify-tag --draft", calls[-1])


if __name__ == "__main__":
    unittest.main()
