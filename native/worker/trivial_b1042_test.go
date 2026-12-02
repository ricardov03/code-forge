package worker

import (
	"strings"
	"testing"
)

func TestB1042TrivialBatch(t *testing.T) {
	fx, w, calls, packets := b1046Fixture(t, b545Cfg, false)
	fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","b.txt"],"kind":"trivial"}}`)
	first := b1046Ticket(t, fx, w, "a.txt")
	second := b1046Ticket(t, fx, w, "b.txt")
	if *calls != 1 || first.Get("review_scope") != "block_diff" || second.Get("review_scope") != "block_diff" || first.Get("approved") != true || second.Get("approved") != true {
		t.Fatalf("trivial frozen batch: calls=%d first=%s second=%s", *calls, mustJSON(t, first), mustJSON(t, second))
	}
	if first.Get("tree_sha") == nil || first.Get("tree_sha") != second.Get("tree_sha") || first.Get("review_session") != second.Get("review_session") {
		t.Fatal("trivial approvals must share the frozen tree and session")
	}
	if len(*packets) != 1 || !strings.Contains((*packets)[0], "### a.txt") || !strings.Contains((*packets)[0], "### b.txt") {
		t.Fatal("trivial review omitted a changed file")
	}
}
