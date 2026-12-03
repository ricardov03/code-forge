package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	reviewbench "github.com/ricardov03/code-forge/native/bench/review"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
)

func b1074Call(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	out, e := os.Create(filepath.Join(dir, "out"))
	if e != nil {
		t.Fatal(e)
	}
	errout, e := os.Create(filepath.Join(dir, "err"))
	if e != nil {
		t.Fatal(e)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errout
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr; _ = out.Close(); _ = errout.Close() }()
	code, err := run(append([]string{"bench"}, args...))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(out.Name())
	b, _ := os.ReadFile(errout.Name())
	return code, string(a), string(b)
}
func TestB1074BenchDispatcher(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	code, _, stderr := b1074Call(t, "missing")
	if code != 2 || !strings.Contains(stderr, "review") {
		t.Fatalf("unknown subverb: %d %s", code, stderr)
	}
	code, stdout, stderr := b1074Call(t, "review", "--help")
	if code != 0 || !strings.Contains(stdout, "--cases") || stderr != "" {
		t.Fatalf("help: %d %s %s", code, stdout, stderr)
	}
}
func TestB1074BenchFakeReviewers(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("CODE_FORGE_NO_ERROR_LOG", "1")
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	capture := filepath.Join(root, "prompt")
	t.Setenv("B1074_CAPTURE", capture)
	script := `#!/bin/sh
model=
while [ "$#" -gt 0 ]; do
 if [ "$1" = --model ]; then shift; model="$1"; fi
 shift
done
packet=$(cat)
printf '%s' "$packet" >> "$B1074_CAPTURE"
if [ -f case.go ]; then exit 17; fi
hunk=$(printf '%s\n' "$packet" | sed -nE 's/^(@@ -[0-9,]+ \+[0-9,]+ @@).*$/\1/p')
if [ "$model" = finds ]; then
 findings='{"id":"F1","file":"case.go","line_start":2,"line_end":2,"severity":"warning","category":"logic","claim":"nil input panics","evidence":"dereferences nil","fix":"guard nil"}'
 passed=false
else
 findings=
 passed=true
fi
printf '{"is_error":false,"structured_output":{"passed":%s,"summary":"review complete","reviewed_hunks":["%s"],"findings":[%s]},"usage":{"input_tokens":1000,"output_tokens":300}}' "$passed" "$hunk" "$findings"
`
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := "version: 1\nproject:\n  name: bench-test\n  slug: bench-test\nprovider: anthropic\nlevels:\n  L2:\n    model: finds\n    fallback:\n      - model: quiet\nreview:\n  adaptive:\n    explore: 0\n"
	if err := os.WriteFile(".code-forge.yml", []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	casesDir := filepath.Join(root, "cases")
	if err := os.Mkdir(casesDir, 0700); err != nil {
		t.Fatal(err)
	}
	c := reviewbench.Case{ID: "bug", Difficulty: "easy", Origin: "test", Context: "Nil input must return zero.", File: "case.go", Before: "old", After: "package sample\nfunc value(p *int)int{return *p}\n", Diff: "--- a/case.go\n+++ b/case.go\n@@ -1,2 +1,2 @@\n-package sample\n+package sample\n+func value(p *int)int{return *p}\n", Expected: []reviewbench.Finding{{ID: "hidden-answer", File: "case.go", LineStart: 2, LineEnd: 2, Description: "secret-ground-truth-must-not-leak"}}}
	rawCase, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(rawCase)
	frozen := struct {
		Version int   `json:"version"`
		Cases   []any `json:"cases"`
	}{1, []any{struct {
		SHA256 string          `json:"sha256"`
		Case   json.RawMessage `json:"case"`
	}{hex.EncodeToString(digest[:]), rawCase}}}
	raw, err := json.Marshal(frozen)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(casesDir, "cases.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := b1074Call(t, "review", "--cases", casesDir, "--json")
	if code != 0 {
		t.Fatalf("exit=%d out=%s err=%s", code, stdout, stderr)
	}
	var got struct {
		Run    string                `json:"run"`
		Routes []reviewbench.Metrics `json:"routes"`
	}
	if err = json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Routes) != 2 {
		t.Fatalf("routes=%s stderr=%s", stdout, stderr)
	}
	if got.Routes[0].Recall == nil || *got.Routes[0].Recall != 1 || got.Routes[0].Precision == nil || *got.Routes[0].Precision != 1 || got.Routes[0].Unavailable != 0 || got.Routes[0].USD == nil || *got.Routes[0].USD <= 0 || got.Routes[0].MedianS == nil {
		t.Fatalf("finds: %s stderr=%s", stdout, stderr)
	}
	if got.Routes[1].Recall == nil || *got.Routes[1].Recall != 0 || got.Routes[1].Precision != nil || got.Routes[1].Unavailable != 0 {
		t.Fatalf("quiet: %s stderr=%s", stdout, stderr)
	}
	prompts, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prompts), "secret-ground-truth") || strings.Contains(string(prompts), "hidden-answer") {
		t.Fatal("ground truth leaked")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatal("fixture changed")
	}
	rows := ledgerLines(t, home, "bench-test")
	key, err := os.ReadFile(filepath.Join(home, ".code-forge", "runs", got.Run+".key"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, row := range rows {
		if row["event"] == "bench.review" {
			count++
			v, e := sign.VerifyRow(row, key)
			if e != nil || !v.OK {
				t.Fatalf("unsigned benchmark row: %v %v", v, e)
			}
		}
	}
	if count != 2 {
		t.Fatalf("signed result rows=%d", count)
	}
	code, text, stderr := b1074Call(t, "review", "--cases", casesDir, "--models", "quiet")
	if code != 0 || !strings.Contains(text, "precision recall f1 usd median_s") || !strings.Contains(text, "n/a 0.0000 0.0000") {
		t.Fatalf("text: %d %s %s", code, text, stderr)
	}
}

func TestB1074PreSessionFailureHasUnknownCost(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	cfg := map[string]any{"provider": "openai", "levels": map[string]any{"L2": map[string]any{"model": "codex", "provider": "openai"}}}
	response, err := benchReviewCase(cfg, reviewbench.Route{Provider: "openai", Model: "codex", Level: "L2"}, reviewbench.Case{After: "source", Diff: "patch"}, t.TempDir(), "no-session", "test", func(ledger.Object) error { t.Fatal("unexpected session write"); return nil })
	if err == nil || response.Available || response.USD != nil {
		t.Fatalf("pre-session failure: %+v err=%v", response, err)
	}
}
