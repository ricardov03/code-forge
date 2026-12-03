"""B1139: committed-content verdicts ignore non-review ticket outcomes."""
import unittest
from test_lane_ledger_b1028 import TestB1028LaneLedger


class TestB1139LaneLedger(TestB1028LaneLedger):
    def test_non_terminal_results(self):
        for status in ["answers", "stale", "unavailable"]:
            with self.subTest(status=status):
                row = dict(self.result(), status=status)
                self.check([self.result(True), row], 0)
                self.check([row], 1)
                self.check([dict(row, approved=True)], 1)
        self.check([self.result(True), dict(self.result(), status="refused", reason="other-run")], 0)

    def test_only_current_content_verdicts(self):
        self.check([self.result(True), dict(self.result(), content_hash="other")], 0)
        self.check([dict(self.result(True), content_hash="other")], 1)
        self.check([self.result(True), self.result()], 1)
        self.check([self.result(True), dict(self.result(), status="resolved")], 1)
        self.check([dict(self.result(True), status="resolved")], 0)
        self.check([self.result(True), dict(self.result(), status="stale"), self.result()], 1)


if __name__ == "__main__":
    unittest.main()
