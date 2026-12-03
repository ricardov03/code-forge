package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/mvp"
)

const b843Plan = `# Full scope
| id | level | owned_files | cases | lines | acceptance | story | activity | moscow | page | depends_on |
|---|---|---|---|---|---|---|---|---|---|---|
| B1 | L1 | app.go | 1 | 80 | Read works | Browse | Browse | Must | home | — |
| B2 | L1 | save.go | 1 | 80 | Save works | Save | Browse | Should | home | B1 |
`

func TestB843MVPCutCLI(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\nproject:\n  slug: demo\n")
	writeHomeFile(t, repo, "plan.md", b843Plan)
	if _, err := design.Init(repo); err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, repo, "design/screens/home/screen.json", `{"title":"Home","versions":[{"file":"v1.html","tradeoff":"Simple"}]}`)
	writeHomeFile(t, repo, "design/screens/home/v1.html", "<h1>Home</h1>")
	hashes, _, err := design.HashFiles(filepath.Join(repo, "design"), []string{"screens/home/v1.html"})
	if err != nil {
		t.Fatal(err)
	}
	hashes[0].Path = "design/" + hashes[0].Path
	owner := "owner"
	approval, err := json.Marshal(design.Outcome{Skill: "design", Status: "approved", ApprovedBy: &owner, Files: hashes})
	if err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, repo, "design/outcome.json", string(approval))

	var first, firstMD []byte
	for i := 0; i < 2; i++ {
		code, out, stderr := runCaptured(t, "mvp", "cut", "--plan", "plan.md", "--out", "scope/mvp-scope.md", "--json")
		if code != 0 {
			t.Fatalf("cut: %d %s %s", code, out, stderr)
		}
		var scope mvp.Scope
		if err := json.Unmarshal([]byte(out), &scope); err != nil {
			t.Fatal(err)
		}
		approvalReport := design.Check(filepath.Join(repo, "design"))
		if !approvalReport.AllApproved || scope.DesignSHA != approvalReport.InputHash {
			t.Fatalf("cut does not bind the synchronized approved scope: %+v %+v", scope, approvalReport)
		}
		if len(scope.In) != 2 || scope.In[0].Story != "Browse" || scope.In[0].Moscow != "Must" || scope.Plan != "plan.md" || len(scope.PlanSHA) != 64 || !scope.SkeletonOK {
			t.Fatalf("scope: %+v", scope)
		}
		data, err := os.ReadFile(filepath.Join(repo, "scope/mvp-scope.json"))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = data
		} else if !bytes.Equal(first, data) {
			t.Fatal("fixture JSON changed")
		}
		md, err := os.ReadFile(filepath.Join(repo, "scope/mvp-scope.md"))
		if err != nil || !bytes.Contains(md, []byte("# MVP scope")) {
			t.Fatalf("Markdown: %v %s", err, md)
		}
		if i == 0 {
			firstMD = md
		} else if !bytes.Equal(firstMD, md) {
			t.Fatal("fixture Markdown changed")
		}
		if !bytes.Equal(data, []byte(out)) {
			t.Fatalf("stdout differs from artifact: %s", out)
		}
	}
	if code, out, stderr := runCaptured(t, "mvp", "cut", "--plan", "plan.md"); code != 0 || !strings.Contains(out, "# MVP scope") {
		t.Fatalf("default: %d %s %s", code, out, stderr)
	}
	files, _ := filepath.Glob(filepath.Join(repo, "plans", "*", "mvp-scope.json"))
	if len(files) != 1 {
		t.Fatalf("default output: %v", files)
	}
}
func TestB843MVPUsageAndRegistration(t *testing.T) {
	for _, args := range [][]string{{"mvp", "--help"}, {"mvp", "cut", "--help"}} {
		if code, out, stderr := runCaptured(t, args...); code != 0 || !strings.Contains(out, "usage:") {
			t.Fatalf("help %v: %d %s %s", args, code, out, stderr)
		}
	}
	for _, args := range [][]string{{"mvp", "missing"}, {"mvp", "cut"}, {"mvp", "cut", "--plan", "x", "--bad"}, {"mvp", "cut", "--plan", "plan.md", "--hours", "no"}} {
		if code, _, stderr := runCaptured(t, args...); code != 2 || !strings.Contains(stderr, "usage:") {
			t.Fatalf("usage %v: %d %s", args, code, stderr)
		}
	}
	mvpSubs["b843-extension"] = func([]string) int { return 17 }
	t.Cleanup(func() { delete(mvpSubs, "b843-extension") })
	if code, _, _ := runCaptured(t, "mvp", "b843-extension"); code != 17 {
		t.Fatalf("registration: %d", code)
	}
}
