"""B1127: exclusions affect reviews, never ownership."""
import hashlib
import json
import unittest
from unittest.mock import patch
from test_lane_ledger_b1028 import TestB1028LaneLedger, checker


class TestB1127LaneLedger(TestB1028LaneLedger):
    def test_directory_shared_and_lockfile(self):
        record = {"project": "b1028", "blocks": {"B1028": {
            "opened_at": "2000-01-01T00:00:00Z", "status": "closed",
            "owned_files": ["native", "CHANGELOG.md"],
            "owned_kinds": {"native": "dir", "CHANGELOG.md": "file"},
            "shared_files": ["CHANGELOG.md"]}}}
        real = checker.git
        def git(lane, *args, **kw):
            # Keep real commit bytes and history; fixture paths stand in for the
            # committed Go source and lockfile to avoid rebuilding a repository.
            if args[:3] == ("show", "--format=", "--name-only"):
                return "native/tool/main.go\nnative/go.sum\nCHANGELOG.md\n"
            if args and args[0] == "show" and ":" in args[1]:
                sha, file = args[1].split(":", 1)
                return real(lane, "show", sha + ":" + ("b" if file == "native/go.sum" else "a"), **kw)
            return real(lane, *args, **kw)
        def rows():
            return [dict(self.result(True), file=f) for f in ["native/tool/main.go", "CHANGELOG.md"]]
        # Use the fake CLI's real response, changing its fixture record only.
        from pathlib import Path
        cli = Path(self.env["CODE_FORGE"])
        original = cli.read_text()
        def configure():
            cli.write_text("#!/bin/sh\ncat <<'EOF'\n" + json.dumps(record) + "\nEOF\n")
        try:
            configure()
            with patch.object(checker, "git", git):
                self.check(rows(), 0)
                entry = record["blocks"]["B1028"]
                for paths, kinds, expected in [
                    (["native/**", "CHANGELOG.md"], {}, 0),
                    (["native", "CHANGELOG.md"], {"native": "file"}, 1),
                    (["native/tool", "CHANGELOG.md"], {}, 1),
                    (["native"], {}, 1)]:
                    entry["owned_files"], entry["owned_kinds"] = paths, kinds
                    configure()
                    self.check(rows(), expected)
                entry["owned_files"], entry["owned_kinds"] = ["native", "CHANGELOG.md"], {}
                # Frozen review.exclude overrides defaults; explicit [] reviews lockfiles.
                for excludes, expected in [([], 1), (["**/go.sum"], 0), (["native"], 1)]:
                    cfg = {"review": {"exclude": excludes}}
                    digest = hashlib.sha256(json.dumps(cfg, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
                    record["config"] = {"hash": digest, "snapshots": {digest: cfg}}
                    configure()
                    self.check(rows(), expected)
                record["config"]["snapshots"] = {}  # corrupt snapshot disables exclusions
                configure()
                self.check(rows(), 1)
        finally:
            cli.write_text(original)


if __name__ == "__main__":
    unittest.main()
