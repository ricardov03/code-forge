package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/mvp"
)

func b1078Plan() string {
	var b strings.Builder
	b.WriteString("| id | owned_files | lines | acceptance | story | activity | moscow | page |\n|---|---|---|---|---|---|---|---|\n")
	for i := 1; i <= 6; i++ {
		priority := "Should"
		if i == 6 {
			priority = "Won't"
		}
		fmt.Fprintf(&b, "| B%d | page%d.go | 80 | page works | Page %d | Browse | %s | page-%d |\n", i, i, i, priority, i)
	}
	return b.String()
}
func b1078Approval(t *testing.T, repo string, n int) {
	t.Helper()
	files := []design.FileHash{}
	for i := 1; i <= n; i++ {
		hashes, _, err := design.HashFiles(filepath.Join(repo, "design"), []string{fmt.Sprintf("screens/page-%d/v1.html", i)})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hashes {
			h.Path = "design/" + h.Path
			files = append(files, h)
		}
	}
	owner := "owner"
	data, err := json.Marshal(design.Outcome{Skill: "design", Status: "approved", ApprovedBy: &owner, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, repo, "design/outcome.json", string(data))
}
func b1078Fixture(t *testing.T) string {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\nproject:\n  slug: demo\n")
	writeHomeFile(t, repo, "plan.md", b1078Plan())
	for i := 1; i <= 6; i++ {
		prefix := fmt.Sprintf("design/screens/page-%d/", i)
		writeHomeFile(t, repo, prefix+"screen.json", `{"title":"Page","versions":[{"file":"v1.html","tradeoff":"Simple"}]}`)
		writeHomeFile(t, repo, prefix+"v1.html", fmt.Sprintf("<h1>Page %d</h1>", i))
	}
	return repo
}
func TestB1078DesignInitFullPlan(t *testing.T) {
	repo := b1078Fixture(t)
	code, out, stderr := runCaptured(t, "design", "init", "--plan", "plan.md")
	if code != 0 {
		t.Fatalf("init: %d %s %s", code, out, stderr)
	}
	var manifest design.Manifest
	if err := design.ReadJSON(filepath.Join(repo, "design"), "design.json", &manifest); err != nil {
		t.Fatal(err)
	}
	if strings.Join(manifest.Scope, ",") != "page-1,page-2,page-3,page-4,page-5,page-6" {
		t.Fatalf("full-plan scope: %+v", manifest)
	}
	// Repeating with the same plan must preserve manifest bytes.
	first, err := os.ReadFile(filepath.Join(repo, "design/design.json"))
	if err != nil {
		t.Fatal(err)
	}
	if code, out, stderr = runCaptured(t, "design", "init", "--plan", "plan.md"); code != 0 {
		t.Fatalf("repeat: %d %s %s", code, out, stderr)
	}
	again, err := os.ReadFile(filepath.Join(repo, "design/design.json"))
	if err != nil || string(again) != string(first) {
		t.Fatalf("manifest changed: %v", err)
	}
	for _, args := range [][]string{{"design", "init", "--plan"}, {"design", "init", "--plan", ""}, {"design", "init", "--plan", "--bad"}} {
		if code, out, stderr := runCaptured(t, args...); code != 2 || !strings.Contains(stderr, "usage:") {
			t.Fatalf("usage %v: %d %s %s", args, code, out, stderr)
		}
	}
	for _, tc := range []struct{ page, reason string }{{"", "design_scope_missing"}, {"../outside", "design_scope_page"}} {
		plan := "| id | owned_files | lines | acceptance | page |\n|---|---|---|---|---|\n| B1 | a.go | 80 | works | " + tc.page + " |\n"
		writeHomeFile(t, repo, "invalid.md", plan)
		if code, out, stderr := runCaptured(t, "design", "init", "--plan", "invalid.md"); code != 1 || !strings.Contains(stderr, tc.reason) {
			t.Fatalf("invalid page %q: %d %s %s", tc.page, code, out, stderr)
		}
	}
	again, err = os.ReadFile(filepath.Join(repo, "design/design.json"))
	if err != nil || string(again) != string(first) {
		t.Fatalf("invalid input changed manifest: %v", err)
	}
}
func TestB1078FullPlanApprovalGate(t *testing.T) {
	repo := b1078Fixture(t)
	if _, err := design.Init(repo); err != nil {
		t.Fatal(err)
	}
	b1078Approval(t, repo, 5)
	args := []string{"mvp", "cut", "--plan", "plan.md", "--out", "scope/mvp-scope.md", "--json"}
	code, out, stderr := runCaptured(t, args...)
	if code != 1 || out != "" || !strings.Contains(stderr, "mvp_design_not_approved") || !strings.Contains(stderr, "design approve --from <review>") {
		t.Fatalf("five approvals accepted: %d %s %s", code, out, stderr)
	}
	for _, file := range []string{"scope/mvp-scope.md", "scope/mvp-scope.json"} {
		if _, err := os.Stat(filepath.Join(repo, file)); !os.IsNotExist(err) {
			t.Fatalf("refusal wrote %s: %v", file, err)
		}
	}
	var manifest design.Manifest
	if err := design.ReadJSON(filepath.Join(repo, "design"), "design.json", &manifest); err != nil {
		t.Fatal(err)
	}
	if strings.Join(manifest.Scope, ",") != "page-1,page-2,page-3,page-4,page-5,page-6" {
		t.Fatalf("full scope: %+v", manifest)
	}
	b1078Approval(t, repo, 6)
	code, out, stderr = runCaptured(t, args...)
	if code != 0 {
		t.Fatalf("six approvals refused: %d %s %s", code, out, stderr)
	}
	var scope mvp.Scope
	if err := json.Unmarshal([]byte(out), &scope); err != nil {
		t.Fatal(err)
	}
	if len(scope.In) != 5 || len(scope.Out) != 1 || scope.Out[0].Block != "B6" || len(scope.DesignSHA) != 64 {
		t.Fatalf("cut: %+v", scope)
	}
	for _, file := range []string{"scope/mvp-scope.md", "scope/mvp-scope.json"} {
		data, err := os.ReadFile(filepath.Join(repo, file))
		if err != nil || len(data) == 0 {
			t.Fatalf("missing %s: %v", file, err)
		}
		if strings.HasSuffix(file, ".json") && string(data) != out {
			t.Fatalf("stdout differs from JSON artifact")
		}
	}
	report := b1067Report(t, "status")
	if !report.AllApproved || scope.DesignSHA != report.InputHash {
		t.Fatalf("status disagrees: %+v", report)
	}
}
