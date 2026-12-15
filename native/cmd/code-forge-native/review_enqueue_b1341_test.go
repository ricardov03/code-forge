package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/worker"
)

func TestB1341PlainReviewFileRequeuesSplitRequired(t *testing.T) {
	b1341RetrySplit(t, false)
}

func TestB1341FreshReviewFileRequeuesSplitRequired(t *testing.T) {
	b1341RetrySplit(t, true)
}

func b1341RetrySplit(t *testing.T, fresh bool) {
	t.Helper()
	f := newB489Fix(t)
	initial := strings.Replace(b884Config, "review:\n", "review:\n  budgets:\n    quick_in: 1\n    full_in: 1\n", 1)
	b460Write(t, filepath.Join(f.root, config.Filename), initial)
	cfg, _, err := config.LoadOrdered(f.root)
	if err != nil {
		t.Fatal(err)
	}
	base, err := gitx.Run(f.root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.withConfig(t, strings.TrimSpace(base), string(data))
	b727LiveWorker(t, f.root, "r1", "")
	calls := 0
	w := &worker.TicketRunner{Home: f.home, RunID: "r1", RepoRoot: f.root, Slug: "unit", Key: f.key, Cfg: cfg, RunRootDir: f.tmpRoot}
	w.ReviewSession = func(o review.SpawnOpts) (ledger.Object, error) {
		calls++
		packet := string(b564Read(t, o.PromptPath))
		hunks := []any{}
		for _, line := range strings.Split(packet, "\n") {
			if strings.HasPrefix(line, "- @@ ") {
				hunks = append(hunks, strings.TrimPrefix(line, "- "))
			}
		}
		return ledger.Object{{Key: "status", Value: "ok"}, {Key: "provider", Value: "anthropic"}, {Key: "model", Value: "claude-opus-5-5"},
			{Key: "usage", Value: ledger.Object{{Key: "tokens_in", Value: 1000.0}, {Key: "tokens_out", Value: 300.0}}}, {Key: "answer", Value: ledger.Object{
				{Key: "passed", Value: true}, {Key: "summary", Value: "fake review"}, {Key: "reviewed_hunks", Value: hunks}, {Key: "findings", Value: []any{}},
			}}}, nil
	}
	args := []string{"review-file", "a.txt", "--block", "B1", "--run", "r1"}
	enqueue := func() ledger.Object {
		t.Helper()
		code, out, errText := b460Call(t, args...)
		if code != 0 {
			t.Fatalf("review-file exit=%d, want 0 without enqueue-cached refusal: stdout=%s stderr=%s", code, out, errText)
		}
		obj, err := ledger.DecodeObject([]byte(out))
		if err != nil || obj.Get("status") != "queued" {
			t.Fatalf("enqueue=%s err=%v; want queued", out, err)
		}
		return obj
	}
	first := enqueue()
	id, ok := first.Get("ticket").(string)
	if !ok || id == "" {
		t.Fatalf("missing initial ticket: %v", first)
	}
	serve := func() ledger.Object {
		t.Helper()
		if n, poison, err := w.RunTicket(id); err != nil || poison || n != 1 {
			t.Fatalf("RunTicket=%d,%v,%v", n, poison, err)
		}
		result, err := ledger.DecodeObject(b564Read(t, filepath.Join(f.root, ".code-forge", "reviews", "r1", id+".json")))
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	assertSplit := func(result ledger.Object) {
		t.Helper()
		if result.Get("status") != "split_required" || result.Get("lens") == nil || calls != 0 {
			t.Fatalf("want split with lens and zero sessions: result=%v sessions=%d", result, calls)
		}
	}
	assertSplit(serve())
	if fresh {
		args = append(args, "--fresh")
	}
	retryKey := "retry"
	if fresh {
		retryKey = "fresh"
	}
	assertRetry := func() {
		t.Helper()
		out := enqueue()
		if out.Get("ticket") != id || out.Get(retryKey) != true {
			t.Fatalf("retry=%v; want same ticket %s and %s:true", out, id, retryKey)
		}
	}
	// An unchanged budget must split again, without consuming a session.
	assertRetry()
	assertSplit(serve())
	b460Write(t, filepath.Join(f.root, config.Filename), strings.Replace(initial, "full_in: 1", "full_in: 32000", 1))
	code, out, errText := b460Call(t, "run", "reload", "--run", "r1")
	if code != 0 || !strings.Contains(out, "review.budgets.full_in") {
		t.Fatalf("reload=%d %s %s; want budget reloaded", code, out, errText)
	}
	assertRetry()
	result := serve()
	if result.Get("status") != "reviewed" || result.Get("approved") != true || calls != 1 {
		t.Fatalf("retry result=%v sessions=%d; want one approved real review using live config", result, calls)
	}
	t.Logf("split sessions=0; after reload sessions=%d; ticket=%s", calls, id)
}

func TestB1341RecheckSplitStaysCached(t *testing.T) {
	f := newB489Fix(t)
	b727LiveWorker(t, f.root, "r1", "")
	args := []string{"review-file", "a.txt", "--block", "B1", "--run", "r1"}
	code, out, errText := b460Call(t, args...)
	first, err := ledger.DecodeObject([]byte(out))
	if code != 0 || err != nil {
		t.Fatalf("initial enqueue=%d %s %s %v", code, out, errText, err)
	}
	id := first.Get("ticket").(string)
	rel := filepath.Join(".code-forge", "reviews", "r1", id+".json")
	result := `{"status":"stopped","stopped":"split_required","lens":"recheck"}`
	b460Write(t, filepath.Join(f.root, rel), result)
	marker := `{"ticket":"` + id + `","status":"stopped","result":"` + rel + `"}`
	markerPath := filepath.Join(worker.QueueDir(f.root), id+".done")
	b460Write(t, markerPath, marker)
	if _, err := state.WriteSigned(f.home, "r1", ledger.Object{{Key: "event", Value: "review.cap"}, {Key: "block", Value: "B1"}, {Key: "file", Value: "a.txt"}, {Key: "content_hash", Value: b489Sha("hello\nworld\n")}}); err != nil {
		t.Fatal(err)
	}
	code, out, errText = b460Call(t, args...)
	cached, err := ledger.DecodeObject([]byte(out))
	if code != 0 || err != nil || cached.Get("ticket") != id || cached.Get("status") != "done" || cached.Get("retry") != nil {
		t.Fatalf("plain recheck stop=%d %s %s; want cached same ticket", code, out, errText)
	}
	code, out, errText = b460Call(t, append(args, "--fresh")...)
	refusal, err := ledger.DecodeObject([]byte(out))
	if code != 1 || err != nil || refusal.Get("reason") != "fresh-needs-reopen" || refusal.Get("ticket") != id {
		t.Fatalf("fresh recheck stop=%d %s %s; want fresh-needs-reopen", code, out, errText)
	}
	if got := string(b564Read(t, markerPath)); got != marker {
		t.Fatalf("cached stop changed: %s", got)
	}
}
