package worker

import (
	"fmt"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
)

func TestC30FrozenFoundIntake(t *testing.T) {
	fx, w, _, _ := b1046Fixture(t, b545Cfg, false)
	spawn := w.ReviewSession
	entry := ledger.Object{{Key: "title", Value: "friction"}, {Key: "evidence", Value: "help.go:12"}, {Key: "label", Value: "papercut"}}
	w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
		res, err := spawn(o)
		if err == nil {
			answer := res.Get("answer").(ledger.Object)
			answer.Set("found", []any{entry})
			res.Set("answer", answer)
		}
		return res, err
	}
	intake := []ledger.Object{}
	w.Found = func(block string, entries []ledger.Object) {
		if block != "L" {
			t.Fatalf("found block=%s", block)
		}
		intake = append(intake, entries...)
	}
	first := b1046Ticket(t, fx, w, "a.txt")
	second := b1046Ticket(t, fx, w, "b.txt")
	if first.Get("approved") != true || second.Get("approved") != true {
		t.Fatalf("found work lost approval: %s / %s", mustJSON(t, first), mustJSON(t, second))
	}
	sessions, _ := first.Get("sessions").([]any)
	if len(sessions) != 1 || mustJSON(t, sessions[0].(ledger.Object).Get("found")) != mustJSON(t, []any{entry}) {
		t.Fatalf("found work lost from session: %v", sessions)
	}
	if mustJSON(t, intake) != mustJSON(t, []ledger.Object{entry}) {
		t.Fatalf("found intake must run once across cached peers: %v", intake)
	}
}

func TestC30FrozenAuditFoundIntake(t *testing.T) {
	fx, w, _, _ := b1046Fixture(t, b545Cfg, false)
	block := ""
	for i := 0; i < 100; i++ {
		candidate := fmt.Sprintf("Audit%d", i)
		if frozenAuditSample("r1", candidate) {
			block = candidate
			break
		}
	}
	if block == "" {
		t.Fatal("missing audit sample")
	}
	fx.blocksRecord(t, `,"blocks":{"`+block+`":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","b.txt"],"kind":"light"}}`)
	spawn := w.ReviewSession
	w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
		res, err := spawn(o)
		if err == nil && o.RowExtra.Get("review_scope") == "block_diff_audit" {
			answer := res.Get("answer").(ledger.Object)
			answer.Set("found", []any{ledger.Object{{Key: "title", Value: o.RowExtra.Get("file")}, {Key: "evidence", Value: "audit context"}, {Key: "label", Value: "papercut"}}})
			res.Set("answer", answer)
		}
		return res, err
	}
	intake := []ledger.Object{}
	w.Found = func(gotBlock string, entries []ledger.Object) {
		if gotBlock != block {
			t.Fatalf("found block=%s, want %s", gotBlock, block)
		}
		intake = append(intake, entries...)
	}
	out := b1047Ticket(t, fx, w, block, "a.txt")
	if out.Get("approved") != true || len(intake) != 2 || intake[0].Get("title") != "a.txt" || intake[1].Get("title") != "b.txt" {
		t.Fatalf("audit found work lost: result=%s intake=%v", mustJSON(t, out), intake)
	}
}
