"""B1028 behavior checks; optional first argument selects the preserved old checker."""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

CHECKER = Path(sys.argv.pop(1)) if len(sys.argv) > 1 and sys.argv[1].endswith(".py") else Path(__file__).with_name("lane-ledger-check.py")
spec = importlib.util.spec_from_file_location("lane_checker", CHECKER)
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)


class TestB1028LaneLedger(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory(prefix="b1028-")
        cls.root = Path(cls.tmp.name)
        cls.lane = cls.root / "lane"
        cls.lane.mkdir()
        cls.env = {**os.environ, "HOME": str(cls.root), "GIT_CONFIG_GLOBAL": os.devnull,
                   "GIT_CONFIG_NOSYSTEM": "1"}
        cls.env.pop("CODE_FORGE_RUN_ID", None)
        def git(*args):
            return subprocess.check_output(["git", "-C", str(cls.lane), *args], env=cls.env,
                                           stderr=subprocess.DEVNULL).decode().strip()
        git("init")
        git("config", "user.name", "B1028 test")
        git("config", "user.email", "b1028@example.test")
        (cls.lane / "a").write_text("before")
        git("add", ".")
        git("commit", "-m", "base")
        cls.base = git("rev-parse", "HEAD")
        (cls.lane / "a").write_text("reviewed")
        (cls.lane / "b").write_text("answer")
        git("add", ".")
        git("commit", "-m", "B1028: fixture")
        cls.digest = hashlib.sha256(b"reviewed").hexdigest()
        cls.by_hash = hashlib.sha256(b"answer").hexdigest()
        record = {"project": "b1028", "blocks": {"B1028": {
            "opened_at": "2000-01-01T00:00:00Z", "status": "closed", "owned_files": ["a", "b"]}}}
        cli = cls.root / "cf"
        cli.write_text("#!/bin/sh\ncat <<'EOF'\n" + json.dumps(record) + "\nEOF\n")
        cli.chmod(0o755)
        cls.env["CODE_FORGE"] = str(cli)
        cls.ledger = cls.root / ".code-forge" / "ledger"
        cls.ledger.mkdir(parents=True)

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def row(self, event, **kw):
        return dict(run="b1028", block="B1028", file="a", content_hash=self.digest, event=event, **kw)

    def result(self, approved=False, **kw):
        return self.row("review.result", status="reviewed", approved=approved, open=[] if approved else ["F1"], **kw)

    def answers(self):
        return [self.row("review.answered", finding="F1", by_file="b", by_hash=self.by_hash)]

    def check(self, rows, expected, rotations=None):
        for file in self.ledger.iterdir():
            file.unlink()
        rows = [*rows, dict(self.result(True), file="b", content_hash=self.by_hash)]
        ledgers = {"b1028.jsonl": rows, **(rotations or {})}
        for name, contents in ledgers.items():
            (self.ledger / name).write_text("".join(json.dumps(r) + "\n" for r in contents))
        out, err = io.StringIO(), io.StringIO()
        with patch.dict(os.environ, self.env, clear=True), contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            actual = checker.main([str(self.lane), self.base, "--run", "b1028", "--json"])
        self.assertEqual(actual, expected, err.getvalue())
        self.assertEqual(json.loads(out.getvalue())["ok"], expected == 0)

    def test_latest_verdict(self):
        for status in ["reviewed", "refused", "excluded", "stopped"]:
            with self.subTest(status=status):
                refusal = dict(self.result(), status=status)
                self.check([self.result(True), refusal], 1)
        for status in ["unavailable", "stale"]:
            self.check([self.result(True), dict(self.result(), status=status)], 0)
        self.check([self.result(), self.result(True)], 0)
        self.check([self.result(True), dict(self.result(), content_hash="older-content")], 0)
        self.check([self.result(True), self.row("review.result", status="answers", approved=False)], 0)
        self.check([self.result(True), dict(self.result(), run="other-run")], 0)
        self.check([self.result(True), dict(self.result(), block="B2")], 0)

    def test_answer_hashes_and_latest_refusal(self):
        rows = [self.row("review.round"), self.result()]
        self.check(rows + self.answers(), 0)
        self.check(rows, 1)
        self.check(rows + [dict(self.answers()[0], by_hash="stale")], 1)
        self.check(rows + [dict(self.answers()[0], content_hash="stale")], 1)
        self.check(rows + [dict(self.answers()[0], by_file="a")], 1)
        self.check(rows + [dict(self.answers()[0], by_file="missing")], 1)
        self.check(rows + self.answers() + [dict(self.result(), open=["F2"])], 1)
        self.check(rows + self.answers() + [self.row("review.result", status="answers", approved=False)], 0)
        self.check([self.result()] + self.answers(), 1)

    def test_superseded_caps(self):
        cap = self.row("review.cap", open=["old-finding"])
        round_ = self.row("review.round")
        for reopen in [self.row("review.reopened", by="human"),
                       self.row("review.reopened", by="agent", verdict={"verdict": "agree"}),
                       self.row("review.reopened", by="auto", reason="auto-requeue: content changed after stopped review",
                                **{"from": "stopped", "from_hash": "old", "to_hash": self.digest})]:
            with self.subTest(reopen=reopen):
                self.check([cap, reopen, round_, self.result()] + self.answers(), 0)
                self.check([dict(cap, content_hash="old"), reopen, round_, self.result()] + self.answers(), 0)

    def test_caps_require_ordered_eligible_reopen(self):
        cap = self.row("review.cap", open=["old-finding"])
        round_ = self.row("review.round")
        human = self.row("review.reopened", by="human")
        for prefix in [[cap], [cap, human], [human, cap, round_], [cap, round_, human],
                       [cap, human, dict(round_, content_hash="old")],
                       [cap, human, dict(round_, run="other")],
                       [cap, dict(human, run="other"), round_],
                       [cap, dict(human, file="b"), round_],
                       [cap, dict(human, block="B2"), round_],
                       [cap, dict(human, by="agent", verdict={"verdict": "disagree"}), round_],
                       [cap, dict(human, by="agent", verdict="agree"), round_],
                       [cap, dict(human, by="auto", reason="wrong"), round_],
                       [cap, human, round_, cap]]:
            with self.subTest(prefix=prefix):
                self.check([round_, *prefix, self.result()] + self.answers(), 1)

    def test_multiple_caps(self):
        cap = self.row("review.cap", open=["old-finding"])
        reopen = self.row("review.reopened", by="human")
        round_ = self.row("review.round")
        self.check([cap, reopen, round_, cap, reopen, round_, self.result()] + self.answers(), 0)
        self.check([cap, reopen, round_, cap, self.result()] + self.answers(), 1)

    def test_reused_ids_need_fresh_answers(self):
        rows = [self.row("review.round"), self.result(), *self.answers(), self.result()]
        self.check(rows, 1)
        self.check(rows + self.answers(), 0)

    def test_rotation_order(self):
        self.check([self.result()], 1, {"b1028.1.jsonl": [self.result(True)]})
        self.check([self.result(True)], 0, {"b1028.1.jsonl": [self.result()]})
        # Numeric rotation 10 is later than 2, irrespective of timestamps.
        self.check([], 1, {"b1028.2.jsonl": [self.result(True)], "b1028.10.jsonl": [self.result()]})


if __name__ == "__main__":
    unittest.main()
