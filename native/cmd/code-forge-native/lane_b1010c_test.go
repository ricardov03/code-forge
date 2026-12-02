package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func b1010cFixture(t *testing.T, signed bool) (startFixture, string, string, string, string) {
	t.Helper()
	f, base, head := b1010bLane(t)
	body := strings.ReplaceAll(string(b1010bRead(t, filepath.Join(f.repo, "feature_test.go"))), "func TestUnrelated(t *testing.T) { t.Fatal(\"must not run\") }\n", "")
	b1010bWrite(t, filepath.Join(f.repo, "feature_test.go"), []byte(body))
	b1010Git(t, f.repo, "add", ".")
	b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: green combined fixture")
	b1010bApprove(t, f, "feature_test.go", body, true)
	head = b1010Git(t, f.repo, "rev-parse", "HEAD")
	dir := b1010bCombine(t, f, head)
	if signed {
		// The real combine produces the signed generated tip under test.
		b1010Git(t, dir, "checkout", "--detach", base)
		b1010Git(t, dir, "checkout", "-b", "generated-combine")
		if err := laneCombine(f.home, "r-combine", []string{"r-lane"}); err != nil {
			t.Fatal(err)
		}
		head = b1010Git(t, dir, "rev-parse", "HEAD")
	}
	main := filepath.Join(t.TempDir(), "main")
	b1010Git(t, dir, "worktree", "add", "-b", "main", main, base)
	log := filepath.Join(t.TempDir(), "review.txt")
	t.Setenv("B1010C_REVIEW_LOG", log)
	t.Setenv("B1010C_REVIEW_MODE", "approve")
	t.Setenv("B1010C_INTEGRATION", dir)
	script := filepath.Join(t.TempDir(), "review")
	scriptBody := `#!/bin/sh
[ "$1" = review ] || exit 9
[ -z "$CODE_FORGE_RUN_ID" ] || exit 8
printf '%s\n' "$*" "$(git rev-parse HEAD)" "$PWD" >> "$B1010C_REVIEW_LOG"
if [ "$B1010C_REVIEW_MODE" = moved ]; then git -C "$B1010C_INTEGRATION" commit --allow-empty -qm moved; fi
if [ "$B1010C_REVIEW_MODE" = dirty-trial ]; then echo dirty > leaked.txt; fi
if [ "$B1010C_REVIEW_MODE" = deny ]; then echo '{"ok":false}'; exit 1; fi
printf '%s\n' '{"ok":true,"base":"` + base + `","totals":{"files":1,"approved":1,"unavailable":0,"stopped":0,"with_findings":0},"files":[{"file":"feature_test.go","status":"approved"}]}'
`
	if err := os.WriteFile(script, []byte(scriptBody), 0700); err != nil {
		t.Fatal(err)
	}
	previous := runWorkerBinary
	t.Cleanup(func() { runWorkerBinary = previous })
	runWorkerBinary = func() (string, error) { return script, nil }
	return f, base, head, dir, main
}

func TestB1010cFinishPromotesExactTip(t *testing.T) {
	f, base, head, dir, main := b1010cFixture(t, true)
	bare := filepath.Join(t.TempDir(), "remote.git")
	b1010Git(t, dir, "init", "--bare", bare)
	b1010Git(t, dir, "remote", "add", "origin", bare)
	gh := landCIFakeGhSeq(t, map[string]string{"runs-" + head + "-1.json": "[]", "runs-" + head + ".json": landCIGreen})
	landCIFakeClock(t)
	laneHead := b1010Git(t, f.repo, "rev-parse", "HEAD")
	// A new test CLI invocation must not inherit the enclosing gate's run id.
	t.Setenv("CODE_FORGE_RUN_ID", "parent-run")
	code, out, errs := runCaptured(t, "lane", "combine", "--finish", "--run", "r-combine")
	if code != 0 || !strings.Contains(out, "promoted") {
		t.Fatalf("finish %d: %s %s", code, out, errs)
	}
	if got := b1010Git(t, main, "rev-parse", "HEAD"); got != head {
		t.Fatalf("main=%s want combined %s", got, head)
	}
	if got := b1010Git(t, f.repo, "rev-parse", "HEAD"); got != laneHead {
		t.Fatal("lane moved")
	}
	review := string(b1010bRead(t, os.Getenv("B1010C_REVIEW_LOG")))
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(review, "\n"+realDir+"\n") {
		t.Fatalf("review ran in the integration checkout: %s", review)
	}
	if !strings.Contains(review, "--base "+base) || !strings.Contains(review, "\n"+head+"\n") || strings.Contains(review, "\n"+dir+"\n") {
		t.Fatalf("review not isolated at combined tip: %s", review)
	}
	calls := strings.Join(landCICalls(t, gh), "\n")
	if strings.Count(calls, "pr create ") != 1 || !strings.Contains(calls, "run list --commit "+head) {
		t.Fatalf("one combined CI expected: %s", calls)
	}
	// Resume is idempotent: approved review and CI are bound to this same tip.
	if code, out, errs := runCaptured(t, "lane", "combine", "--finish", "--run", "r-combine"); code != 0 {
		t.Fatalf("resume %d %s %s", code, out, errs)
	}
	if got := string(b1010bRead(t, os.Getenv("B1010C_REVIEW_LOG"))); got != review {
		t.Fatal("resume repeated completed review")
	}
	// Simulate losing the final ledger append after git already fast-forwarded.
	ledgerPath := filepath.Join(f.home, ".code-forge", "ledger", "unit.jsonl")
	rows := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b1010bRead(t, ledgerPath))), "\n") {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		if row["event"] != "lane.combine.promoted" {
			rows = append(rows, line)
		}
	}
	b1010bWrite(t, ledgerPath, []byte(strings.Join(rows, "\n")+"\n"))
	if code, out, errs := runCaptured(t, "lane", "combine", "--finish", "--run", "r-combine"); code != 0 {
		t.Fatalf("recover lost promotion record %d %s %s", code, out, errs)
	}
	if got := string(b1010bRead(t, os.Getenv("B1010C_REVIEW_LOG"))); got != review {
		t.Fatal("recovery repeated completed review")
	}
	if calls := strings.Join(landCICalls(t, gh), "\n"); strings.Count(calls, "pr create ") != 1 {
		t.Fatalf("recovery started another CI: %s", calls)
	}

}

func TestB1010cFinishRefusesUnsafePromotion(t *testing.T) {
	for _, kind := range []string{"unsigned", "stale", "dirty-main", "deny", "red-ci", "moved", "dirty-trial"} {
		t.Run(kind, func(t *testing.T) {
			_, base, head, dir, main := b1010cFixture(t, kind != "unsigned")
			want := ""
			switch kind {
			case "unsigned":
				want = "signed combine"
			case "stale":
				b1010Git(t, dir, "commit", "--allow-empty", "-qm", "later")
				want = "combined tip"
			case "dirty-main":
				b1010bWrite(t, filepath.Join(main, "scratch.txt"), []byte("dirty"))
				want = "main checkout"
			case "deny":
				t.Setenv("B1010C_REVIEW_MODE", "deny")
				want = "combined tip review did not approve every reviewed file"
			case "red-ci":
				want = "CI is red"
				bare := filepath.Join(t.TempDir(), "remote.git")
				b1010Git(t, dir, "init", "--bare", bare)
				b1010Git(t, dir, "remote", "add", "origin", bare)
			case "moved":
				t.Setenv("B1010C_REVIEW_MODE", "moved")
				want = "changed"
			case "dirty-trial":
				t.Setenv("B1010C_REVIEW_MODE", "dirty-trial")
				want = "review checkout"
			}
			runs := landCIGreen
			if kind == "red-ci" {
				runs = `[{"databaseId":7,"status":"completed","conclusion":"failure","name":"CI"}]`
			}
			gh := landCIFakeGhSeq(t, map[string]string{"runs-" + head + ".json": runs, "jobs-7.json": "{\"jobs\":[]}"})
			code, out, errs := runCaptured(t, "lane", "combine", "--finish", "--run", "r-combine")
			if code != 1 || !strings.Contains(out+errs, want) {
				t.Fatalf("%s: %d %s %s want %s", kind, code, out, errs, want)
			}
			if got := b1010Git(t, main, "rev-parse", "HEAD"); got != base {
				t.Fatalf("refused finish moved main to %s", got)
			}
			if kind == "deny" {
				review := string(b1010bRead(t, os.Getenv("B1010C_REVIEW_LOG")))
				if !strings.Contains(review, "\n"+head+"\n") {
					t.Fatalf("denial was not from the reviewer at the combined tip: %s", review)
				}
			}
			if kind == "red-ci" && !strings.Contains(strings.Join(landCICalls(t, gh), "\n"), "run list --commit "+head) {
				t.Fatalf("CI not checked at combined tip: %v", landCICalls(t, gh))
			}
			if kind != "red-ci" && len(landCICalls(t, gh)) != 0 {
				t.Fatalf("CI ran before review/preflight passed: %v", landCICalls(t, gh))
			}
		})
	}
}

func TestB1010cCombineFixtureScope(t *testing.T) {
	f, _, _ := b1010bLane(t)
	if err := os.MkdirAll(filepath.Join(f.repo, "testdata"), 0700); err != nil {
		t.Fatal(err)
	}
	b1010bWrite(t, filepath.Join(f.repo, "testdata", "input.json"), []byte("{}"))
	b1010Git(t, f.repo, "add", ".")
	b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: fixture")
	_, err := laneCombinedTests(f.repo, "r-combine", &laneVerifiedBlock{id: "B1", files: []string{"testdata/input.json"}, entry: ledger.Object{{Key: "acceptance", Value: []any{ledger.Object{{Key: "tests", Value: []any{"TestLaneFeature"}}}}}}})
	if err == nil || !strings.Contains(err.Error(), "TestUnrelated") {
		t.Fatalf("fixture change omitted parent package regression: %v", err)
	}
}

func TestB1010cFinishReviewsRollingCombine(t *testing.T) {
	f, base, first, dir, main := b1010cFixture(t, true)
	b1010bWrite(t, filepath.Join(dir, "second.txt"), []byte("second integration delta"))
	b1010Git(t, dir, "add", ".")
	b1010Git(t, dir, "commit", "-qm", "second generated combine")
	head := b1010Git(t, dir, "rev-parse", "HEAD")
	if _, err := state.WriteSigned(f.home, "r-combine", ledger.Object{{Key: "event", Value: "lane.combine"}, {Key: "base", Value: first}, {Key: "head", Value: head}}); err != nil {
		t.Fatal(err)
	}
	landCIFakeGhSeq(t, map[string]string{"runs-" + head + ".json": landCIGreen})
	code, out, errs := runCaptured(t, "lane", "combine", "--finish", "--run", "r-combine")
	if code != 0 {
		t.Fatalf("rolling finish %d %s %s", code, out, errs)
	}
	review := string(b1010bRead(t, os.Getenv("B1010C_REVIEW_LOG")))
	if !strings.Contains(review, "--base "+base) || !strings.Contains(review, "\n"+head+"\n") || strings.Contains(review, "--base "+first) {
		t.Fatalf("rolling review omitted the first combined delta: %s", review)
	}
	if got := b1010Git(t, main, "rev-parse", "HEAD"); got != head {
		t.Fatalf("main=%s want %s", got, head)
	}
}
