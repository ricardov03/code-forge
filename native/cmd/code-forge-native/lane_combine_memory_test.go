package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/memory"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1158CombineCapturesLaneMemory(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f, base, _ := b1010bLane(t)
	body := strings.ReplaceAll(string(b1010bRead(t, filepath.Join(f.repo, "feature_test.go"))), "func TestUnrelated(t *testing.T) { t.Fatal(\"must not run\") }\n", "")
	b1010bWrite(t, filepath.Join(f.repo, "feature_test.go"), []byte(body))
	b1010Git(t, f.repo, "add", ".")
	b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: green fixture")
	b1010bApprove(t, f, "feature_test.go", body, true)
	second := filepath.Join(t.TempDir(), "second-lane")
	b1010Git(t, f.repo, "worktree", "add", "-b", "lane-second", second, base)
	code, out, errs := runCaptured(t, "lane", "start", "--cwd", second, "--base", base, "--run", "r-second", "--worker-pid", strconv.Itoa(os.Getpid()))
	if code != 0 {
		t.Fatalf("start second: %d %s %s", code, out, errs)
	}
	secondBody := "package fixture\nimport \"testing\"\nfunc TestSecond(t *testing.T) {}\n"
	b1010bWrite(t, filepath.Join(second, "second_test.go"), []byte(secondBody))
	b1010Git(t, second, "add", ".")
	b1010Git(t, second, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B2: second fixture")
	b1010EditRecord(t, f.home, "r-second", func(r map[string]any) {
		r["blocks"] = map[string]any{"B2": map[string]any{"status": "closed", "opened_at": "2000-01-01T00:00:00Z", "owned_files": []string{"second_test.go"}, "base_sha": base}}
	})
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(secondBody)))
	for _, row := range []ledger.Object{
		{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B2"}},
		{{Key: "event", Value: "proof"}, {Key: "block", Value: "B2"}, {Key: "step", Value: "red-green"}, {Key: "runner", Value: "go"}, {Key: "test", Value: "second_test.go"}, {Key: "red_kind", Value: "assertion"}, {Key: "red", Value: "RED"}, {Key: "green", Value: "GREEN"}, {Key: "proven", Value: true}, {Key: "covers", Value: []any{"second_test.go"}}},
		{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B2"}},
		{{Key: "event", Value: "review.approved"}, {Key: "block", Value: "B2"}, {Key: "file", Value: "second_test.go"}, {Key: "content_hash", Value: hash}},
		{{Key: "event", Value: "review.result"}, {Key: "block", Value: "B2"}, {Key: "file", Value: "second_test.go"}, {Key: "content_hash", Value: hash}, {Key: "approved", Value: true}, {Key: "open", Value: []any{}}},
	} {
		if _, err := state.WriteSigned(f.home, "r-second", row); err != nil {
			t.Fatal(err)
		}
	}
	for _, lane := range []struct{ run, root, block, gate string }{{"r-lane", f.repo, "B1", "first-fixture-gate"}, {"r-second", second, "B2", "second-fixture-gate"}} {
		for _, row := range []ledger.Object{
			{{Key: "event", Value: "gate.red"}, {Key: "block", Value: lane.block}, {Key: "gate", Value: lane.gate}},
			{{Key: "event", Value: "gate.done"}, {Key: "block", Value: lane.block}, {Key: "all_ok", Value: true}, {Key: "results", Value: []any{ledger.Object{{Key: "gate", Value: lane.gate}, {Key: "ok", Value: true}}}}},
		} {
			if _, err := state.WriteSigned(f.home, lane.run, row); err != nil {
				t.Fatal(err)
			}
		}
		// Already captured lanes must still contribute each event exactly once.
		if n, err := memory.CaptureRun(lane.root, f.home, lane.run, nil); err != nil || n != 1 {
			t.Fatalf("source capture %s: %d %v", lane.run, n, err)
		}
	}
	dir := b1010bCombine(t, f, base)
	check := func() {
		t.Helper()
		lessons, err := memory.Open(dir).Lessons()
		if err != nil || len(lessons) != 2 {
			t.Fatalf("combined lessons: %+v err=%v, want exactly both lane lessons", lessons, err)
		}
		seen := map[string]bool{}
		for _, lesson := range lessons {
			if lesson.Hits != 1 {
				t.Fatalf("lesson %s hits=%d, want 1", lesson.ID, lesson.Hits)
			}
			for _, gate := range []string{"first-fixture-gate", "second-fixture-gate"} {
				if strings.Contains(lesson.Text, gate) {
					seen[gate] = true
				}
			}
		}
		if len(seen) != 2 {
			t.Fatalf("missing lane lesson: %+v", lessons)
		}
	}
	if err := laneCombine(f.home, "r-combine", []string{"r-lane", "r-second"}); err != nil {
		t.Fatal(err)
	}
	check()
	before, err := memory.Open(dir).Lessons()
	if err != nil {
		t.Fatal(err)
	}
	// A repeated combine replays capture without repeating merges or tests.
	if err := laneCombine(f.home, "r-combine", []string{"r-lane", "r-second"}); err != nil {
		t.Fatal(err)
	}
	check()
	after, err := memory.Open(dir).Lessons()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatal("combine replay changed lessons")
	}
}
