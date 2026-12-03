package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
	"github.com/ricardov03/code-forge/native/state"
)

func b849Setup(t *testing.T) (string, string) {
	t.Helper()
	return b849SetupPlan(t, nil)
}

func b849SetupPlan(t *testing.T, transform func(string) string) (string, string) {
	t.Helper()
	home, repo, scope := b844Setup(t)
	plan := "# Full plan\n\n## Wave 1\n\n| id | level | owned_files | cases | lines | acceptance | depends_on |\n|---|---|---|---|---|---|---|\n| B1 | L1 | app.go | 1 | 80 | works | — |\n| Bsafe | L1 | safe.go | 1 | 80 | works | B1 |\n| Bfull | L2 | full.go | 1 | 80 | works | B1 |\n| B2 | L0 | view.go | 1 | 80 | works | B1 |\n| B3 | L1 | auth/login.go | 1 | 80 | works | B2 |\n"
	if transform != nil {
		plan = transform(plan)
	}
	writeHomeFile(t, repo, "plan.md", plan)
	scope.PlanSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(plan)))
	scope.Out = []mvp.Excluded{{Block: "B2", Story: "View", Phase: 2}, {Block: "B3", Story: "Login", Phase: 2}}
	for _, skill := range []string{"plan", "harden"} {
		if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "outcome.recorded"}, {Key: "skill", Value: skill}, {Key: "status", Value: "approved"}, {Key: "step", Value: scope.PlanSHA}}); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := scope.JSON()
	writeHomeFile(t, repo, "scope.json", string(data))
	if c, o, e := runCaptured(t, "mvp", "approve", "--run", "r-design", "--scope", "scope.json"); c != 0 {
		t.Fatalf("approve %d %s %s", c, o, e)
	}
	b848Git(t, repo, "init", "-q", "--initial-branch=fixture")
	b848Git(t, repo, "config", "user.name", "Fixture")
	b848Git(t, repo, "config", "user.email", "fixture@example.invalid")
	writeHomeFile(t, repo, ".gitignore", ".code-forge/\n")
	for _, f := range []string{"app.go", "safe.go", "full.go"} {
		writeHomeFile(t, repo, f, "old\n")
	}
	b848Git(t, repo, "add", ".")
	b848Git(t, repo, "commit", "-qm", "base")
	base := b848Git(t, repo, "rev-parse", "HEAD")
	for _, f := range []string{"app.go", "safe.go", "full.go"} {
		writeHomeFile(t, repo, f, "new\n")
	}
	b848Git(t, repo, "add", ".")
	b848Git(t, repo, "commit", "-qm", "delivered")
	tip := b848Git(t, repo, "rev-parse", "HEAD")
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		blocks := ledger.Object{}
		for i, id := range []string{"B1", "Bsafe", "Bfull"} {
			level := "L1"
			if id == "Bfull" {
				level = "L2"
			}
			blocks.Set(id, ledger.Object{{Key: "block", Value: id}, {Key: "base_sha", Value: base}, {Key: "level", Value: level}, {Key: "kind", Value: "light"}, {Key: "status", Value: "closed"}, {Key: "owned_files", Value: []any{[]string{"app.go", "safe.go", "full.go"}[i]}}})
		}
		r.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "mvp.released"}, {Key: "scope_sha", Value: fmt.Sprintf("%x", sha256.Sum256(data))}, {Key: "commit", Value: tip}, {Key: "tag", Value: "fixture"}}); err != nil {
		t.Fatal(err)
	}
	// Current high paths may differ from the MVP's frozen routing profile.
	cfg, err := os.ReadFile(filepath.Join(repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, repo, ".code-forge.yml", string(cfg)+"\nproof:\n  tiers:\n    high:\n      paths: [app.go, full.go, auth/**]\n")
	return home, repo
}

func b849Next(t *testing.T) map[string]any {
	t.Helper()
	c, o, e := runCaptured(t, "mvp", "next", "--run", "r-design", "--json")
	if c != 0 {
		t.Fatalf("next %d %s %s", c, o, e)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(o), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func TestB849NextPipeline(t *testing.T) {
	home, repo := b849Setup(t)
	scope, err := os.ReadFile(filepath.Join(repo, "scope.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.WriteSigned(home, "r-design", ledger.Object{{Key: "event", Value: "mvp.released"}, {Key: "scope_sha", Value: fmt.Sprintf("%x", sha256.Sum256(scope))}, {Key: "commit", Value: strings.Repeat("f", 40)}}); err != nil {
		t.Fatal(err)
	}
	result := b849Next(t)
	entries, ok := result["pipeline"].([]any)
	if !ok || len(entries) != 2 {
		t.Fatalf("pipeline %v", result)
	}
	for i, want := range []struct {
		id, level string
		deps      []any
	}{{"B2", "L0", []any{"B1"}}, {"B3", "L2", []any{"B2"}}} {
		got := entries[i].(map[string]any)
		if got["id"] != want.id || got["level"] != want.level || !reflect.DeepEqual(got["depends_on"], want.deps) || got["kind"] != "code" {
			t.Fatalf("entry %d = %v", i, got)
		}
	}
	path, ok := result["plan"].(string)
	if !ok {
		t.Fatalf("plan %v", result)
	}
	data, err := os.ReadFile(filepath.Join(repo, path))
	if err != nil {
		t.Fatal(err)
	}
	parsed, _, _ := parsePlan(string(data))
	if len(parsed) != 2 || parsed[0].id != "B2" || parsed[0].level != "L0" || !reflect.DeepEqual(parsed[0].dependsOn, []string{"B1"}) || parsed[1].id != "B3" || parsed[1].level != "L2" || !reflect.DeepEqual(parsed[1].dependsOn, []string{"B2"}) {
		t.Fatalf("normal plan %s", data)
	}
	r, err := state.ReadRun(home, "r-design")
	if err != nil {
		t.Fatal(err)
	}
	if r.Get("mode") != "plan" {
		t.Fatalf("still in MVP mode: %v", r.Get("mode"))
	}
	before := len(b844Rows(t, home, "mvp.next"))
	again := b849Next(t)
	if !reflect.DeepEqual(again, result) || before != 1 || len(b844Rows(t, home, "mvp.next")) != 1 {
		t.Fatal("retry duplicated or changed promotion")
	}
}
func TestB849NextDebtAndLand(t *testing.T) {
	home, repo := b849Setup(t)
	result := b849Next(t)
	debts, ok := result["debt"].([]any)
	if !ok || len(debts) != 1 || debts[0].(map[string]any)["source"] != "B1" {
		t.Fatalf("exact L1 high debt %v", result)
	}
	debt := debts[0].(map[string]any)
	review := debt["review_block"].(string)
	queueFiles, err := os.ReadDir(filepath.Join(repo, ".code-forge/queue"))
	if err != nil {
		t.Fatal(err)
	}
	if len(queueFiles) == 0 {
		t.Fatal("debt review not queued")
	}
	c, o, e := runCaptured(t, "block", "land", "B2", "--run", "r-design", "--report", "unused", "--transcript", "unused")
	if c != 1 || !strings.Contains(e, "hardening debt") || !strings.Contains(e, "B1") || !strings.Contains(e, review) {
		t.Fatalf("land %d %s %s", c, o, e)
	}
	r, err := state.ReadRun(home, "r-design")
	if err != nil {
		t.Fatal(err)
	}
	blocks := blockObject(r.Get("blocks"))
	entry := blockObject(blocks.Get(review))
	if entry.Get("level") != "L2" || entry.Get("feature_review") != true {
		t.Fatalf("not full L2 review: %v", entry)
	}
	// A record status alone cannot close debt; exact signed full-review evidence can.
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		blocks := blockObject(r.Get("blocks"))
		entry := blockObject(blocks.Get(review))
		entry.Set("status", "approved")
		blocks.Set(review, entry)
		r.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if c, _, e := runCaptured(t, "block", "land", "B2", "--run", "r-design", "--report", "unused", "--transcript", "unused"); c != 1 || !strings.Contains(e, "hardening debt") {
		t.Fatal("unsigned status cleared debt")
	}
	root := blockString(blockObject(entry.Get("worktree")).Get("path"))
	hash, err := gitx.ContentHash(root, "app.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []ledger.Object{
		{{Key: "event", Value: "review.approved"}, {Key: "block", Value: review}, {Key: "file", Value: "app.go"}, {Key: "content_hash", Value: hash}, {Key: "tree_sha", Value: debt["tree_sha"]}},
		{{Key: "event", Value: "review.frozen_result"}, {Key: "block", Value: review}, {Key: "tree_sha", Value: debt["tree_sha"]}, {Key: "outcomes", Value: ledger.Object{{Key: "app.go", Value: ledger.Object{{Key: "approved", Value: true}, {Key: "review_scope", Value: "block_diff"}}}}}},
	} {
		if _, err := state.WriteSigned(home, "r-design", row); err != nil {
			t.Fatal(err)
		}
	}
	if c, _, e := runCaptured(t, "block", "land", "B2", "--run", "r-design", "--report", "unused", "--transcript", "unused"); c != 1 || strings.Contains(e, "hardening debt") || strings.Contains(e, review) {
		t.Fatal(e)
	}
	writeHomeFile(t, root, "app.go", "changed after review\n")
	if c, _, e := runCaptured(t, "block", "land", "B2", "--run", "r-design", "--report", "unused", "--transcript", "unused"); c != 1 || !strings.Contains(e, "hardening debt") {
		t.Fatal("stale full review cleared debt")
	}
}
func TestB849NextRefusesChangedPlan(t *testing.T) {
	home, repo := b849Setup(t)
	writeHomeFile(t, repo, "plan.md", "changed\n")
	c, o, e := runCaptured(t, "mvp", "next", "--run", "r-design")
	if c != 1 || !strings.Contains(e, "plan sha") || len(b844Rows(t, home, "mvp.next")) != 0 {
		t.Fatalf("changed plan %d %s %s", c, o, e)
	}
}

func TestB849NextFeatureDebt(t *testing.T) {
	home, repo := b849Setup(t)
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		blocks := blockObject(r.Get("blocks"))
		original := blockObject(blocks.Get("Bsafe"))
		entry := original.Clone()
		entry.Set("block", "feature-fixture")
		entry.Set("level", "L2")
		entry.Set("kind", "code")
		entry.Set("feature_review", true)
		entry.Set("worktree", ledger.Object{{Key: "path", Value: repo}, {Key: "base_sha", Value: original.Get("base_sha")}})
		blocks.Set("feature-fixture", entry)
		r.Set("blocks", blocks)
		r.Set("mvp_features", ledger.Object{{Key: "F1", Value: ledger.Object{{Key: "parts", Value: []any{"Bsafe"}}, {Key: "review_block", Value: "feature-fixture"}}}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	result := b849Next(t)
	debts := result["debt"].([]any)
	sources := []string{}
	for _, raw := range debts {
		sources = append(sources, raw.(map[string]any)["source"].(string))
	}
	if !reflect.DeepEqual(sources, []string{"B1", "F1"}) {
		t.Fatalf("group debt %v", debts)
	}
	if c, _, e := runCaptured(t, "block", "land", "B2", "B3", "--run", "r-design"); c != 1 || !strings.Contains(e, "B1") || !strings.Contains(e, "F1 (feature-fixture)") {
		t.Fatalf("batch debt %d %s", c, e)
	}
	// Recover a signed promotion after a crash before the run snapshot persisted.
	if err := state.UpdateRun(home, "r-design", func(r *ledger.Object) error {
		r.Delete("mvp_next")
		blocks := blockObject(r.Get("blocks"))
		blocks.Delete(debts[0].(map[string]any)["review_block"].(string))
		r.Set("blocks", blocks)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if c, _, e := runCaptured(t, "block", "land", "B2", "--run", "r-design", "--report", "unused", "--transcript", "unused"); c != 1 || !strings.Contains(e, "hardening debt") {
		t.Fatalf("lost snapshot bypassed signed debt: %d %s", c, e)
	}
	again := b849Next(t)
	if !reflect.DeepEqual(result, again) || len(b844Rows(t, home, "mvp.next")) != 1 {
		t.Fatal("recovery lost group debt or duplicated promotion")
	}
}

func TestB849NextRequiresRelease(t *testing.T) {
	home, _ := b849Setup(t)
	path := filepath.Join(home, ".code-forge/ledger/repo.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		var row map[string]any
		_ = json.Unmarshal([]byte(line), &row)
		if row["event"] != "mvp.released" {
			lines = append(lines, line)
		}
	}
	writeHomeFile(t, home, ".code-forge/ledger/repo.jsonl", strings.Join(lines, "\n"))
	if c, _, e := runCaptured(t, "mvp", "next", "--run", "r-design"); c != 1 || !strings.Contains(e, "release the approved MVP") || len(b844Rows(t, home, "mvp.next")) != 0 {
		t.Fatalf("unreleased %d %s", c, e)
	}
}

func TestB849NextDependencyRefusal(t *testing.T) {
	for _, test := range []struct{ before, after, want string }{
		{"works | B1 |\n| B3", "works | B2 |\n| B3", "dependency cycle: B2"},
		{"works | B1 |\n| B3", "works | B3 |\n| B3", "dependency cycle:"},
		{"works | B1 |\n| B3", "works | missing |\n| B3", "unknown phase 2 dependency B2 -> missing"},
	} {
		t.Run(test.want, func(t *testing.T) {
			home, _ := b849SetupPlan(t, func(plan string) string { return strings.Replace(plan, test.before, test.after, 1) })
			if c, _, e := runCaptured(t, "mvp", "next", "--run", "r-design"); c != 1 || !strings.Contains(e, test.want) || len(b844Rows(t, home, "mvp.next")) != 0 {
				t.Fatalf("dependency refusal %d %s", c, e)
			}
		})
	}
}
