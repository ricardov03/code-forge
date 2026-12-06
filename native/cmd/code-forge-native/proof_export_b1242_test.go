package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

// b1242Repo is the customer sample of B1242 (B1234-B1236 sharing
// review_staged.go): block B1 changes lib/shared.go and adds its test; block
// B2 of the same run also edited lib/shared.go so that it calls sibling(), in
// B2's untracked new lib/sibling.go, which uses the Dir field B2 added to the
// tracked lib/dep.go. writeSibling false leaves lib/sibling.go out of the
// checkout. sibling is B2's record (nil: no B2).
func b1242Repo(t *testing.T, writeSibling bool, sibling ledger.Object) (home, repo string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	home, repo = b827Fixture(t, "", func(t *testing.T, repo string) {
		w := func(rel, body string) { b462Write(t, filepath.Join(repo, rel), []byte(body), 0o644) }
		w("go.mod", "module example.invalid/proof\n\ngo 1.22\n")
		w("lib/dep.go", "package lib\n\ntype Store struct{ Root string }\n")
		w("lib/shared.go", "package lib\n\nfunc Value() int { return 3 }\n")
		b827Commit(t, repo, "base")
		w("lib/dep.go", "package lib\n\ntype Store struct{ Root, Dir string }\n")
		if writeSibling {
			w("lib/sibling.go", "package lib\n\nfunc sibling() string { return Store{Dir: \"d\"}.Dir }\n")
		}
		w("lib/shared.go", "package lib\n\nfunc Value() int { return 7 }\n\nfunc Wired() string { return sibling() }\n")
		w("lib/shared_test.go", "package lib\n\nimport \"testing\"\n\nfunc TestValue(t *testing.T) {\n\tif Value() != 7 {\n\t\tt.Fatalf(\"Value() = %d, want 7\", Value())\n\t}\n}\n")
	})
	record, err := state.ReadRun(home, b462Run)
	if err != nil {
		t.Fatal(err)
	}
	blocks, _ := record.Get("blocks").(ledger.Object)
	b1, _ := blocks.Get("B1").(ledger.Object)
	b1.Set("owned_files", []any{"lib/shared.go", "lib/shared_test.go"})
	blocks.Set("B1", b1)
	if sibling != nil {
		sibling.Set("base_sha", b1.Get("base_sha"))
		blocks.Set("B2", sibling)
	}
	record.Set("blocks", blocks)
	if err := state.SaveRun(home, record); err != nil {
		t.Fatal(err)
	}
	return home, repo
}

func b1242Block(status string, files ...string) ledger.Object {
	list := make([]any, len(files))
	for i, f := range files {
		list[i] = f
	}
	return ledger.Object{{Key: "status", Value: status}, {Key: "owned_files", Value: list}, {Key: "owned_kinds", Value: ledger.Object{}}}
}

type b1242Result struct {
	Proven  bool
	Red     string
	RedKind string `json:"red_kind"`
	Green   any
	Export  struct {
		Siblings []string
	}
}

func b1242RedGreen(t *testing.T, home, repo string) (int, b1242Result, string, string) {
	t.Helper()
	code, stdout, stderr := b827Call(t, home, repo, b827Args("lib/shared_test.go")...)
	var got b1242Result
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("proof JSON: %v %d %s %s", err, code, stdout, stderr)
	}
	return code, got, stdout, stderr
}

// The customer sample: RED is B1's change reverted (an assertion failure),
// GREEN is the tree as it is in the checkout, with B2's new and changed files.
func TestB1242SharedFileSiblingProven(t *testing.T) {
	home, repo := b1242Repo(t, true, b1242Block("open", "lib/shared.go", "lib/sibling.go", "lib/dep.go"))
	code, got, stdout, stderr := b1242RedGreen(t, home, repo)
	if code != 0 || !got.Proven || got.Red != "RED" || got.RedKind != "assertion" || got.Green != "GREEN" {
		t.Fatalf("want RED assertion then GREEN, proven, exit 0; got %d %s %s", code, stdout, stderr)
	}
	if len(got.Export.Siblings) != 1 || got.Export.Siblings[0] != "B2" {
		t.Fatalf("export siblings = %v, want [B2]: %s", got.Export.Siblings, stdout)
	}
	for rel, want := range map[string]string{
		"lib/sibling.go": "package lib\n\nfunc sibling() string { return Store{Dir: \"d\"}.Dir }\n",
		"lib/dep.go":     "package lib\n\ntype Store struct{ Root, Dir string }\n",
	} {
		data, err := os.ReadFile(filepath.Join(repo, ".code-forge/export/B1", rel))
		if err != nil || string(data) != want {
			t.Errorf("export %s = %q %v, want the checkout's content", rel, data, err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(repo, "lib/shared.go"))
	if !strings.Contains(string(data), "return 7") {
		t.Fatalf("checkout changed: %s", data)
	}
}

// A sibling-owned file the shared file calls into, absent from the checkout:
// GREEN does not build and nothing is proven.
func TestB1242MissingSiblingFileFails(t *testing.T) {
	home, repo := b1242Repo(t, false, b1242Block("open", "lib/shared.go", "lib/sibling.go", "lib/dep.go"))
	code, got, stdout, stderr := b1242RedGreen(t, home, repo)
	if code != 1 || got.Proven || got.Green != "NOT_GREEN" {
		t.Fatalf("want NOT_GREEN, not proven, exit 1; got %d %s %s", code, stdout, stderr)
	}
	if _, err := os.Lstat(filepath.Join(repo, ".code-forge/export/B1/lib/sibling.go")); !os.IsNotExist(err) {
		t.Fatalf("export holds a sibling file the checkout does not have: %v", err)
	}
}

type b1242Export struct {
	Owned        []string
	Siblings     []string
	SiblingFiles []string `json:"sibling_files"`
}

func b1242ExportOf(t *testing.T, home, repo string) (b1242Export, string) {
	t.Helper()
	code, stdout, stderr := b827Call(t, home, repo, "proof", "export", "B1", "--run", b462Run)
	if code != 0 {
		t.Fatalf("proof export: %d %s %s", code, stdout, stderr)
	}
	var got b1242Export
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("export JSON: %v %s", err, stdout)
	}
	return got, stdout
}

// No sibling shares a file: the export holds only B1's files, with no
// sibling keys. A sharing sibling is carried, and named.
func TestB1242PlainCaseUnchanged(t *testing.T) {
	for _, c := range []struct {
		name    string
		sibling ledger.Object
	}{
		{"lone-block", nil},
		{"closed-sibling", b1242Block("closed", "lib/shared.go", "lib/sibling.go", "lib/dep.go")},
		{"open-sibling-sharing-nothing", b1242Block("open", "lib/sibling.go", "lib/dep.go")},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, repo := b1242Repo(t, true, c.sibling)
			got, stdout := b1242ExportOf(t, home, repo)
			if strings.Contains(stdout, "sibling") || len(got.Owned) != 2 || got.Owned[0] != "lib/shared.go" || got.Owned[1] != "lib/shared_test.go" {
				t.Fatalf("plain export changed: %s", stdout)
			}
			if _, err := os.Lstat(filepath.Join(repo, ".code-forge/export/B1/lib/sibling.go")); !os.IsNotExist(err) {
				t.Fatalf("plain export holds lib/sibling.go: %v", err)
			}
			data, _ := os.ReadFile(filepath.Join(repo, ".code-forge/export/B1/lib/dep.go"))
			if string(data) != "package lib\n\ntype Store struct{ Root string }\n" {
				t.Fatalf("plain export lib/dep.go = %q, want base", data)
			}
		})
	}
	t.Run("sharing-sibling", func(t *testing.T) {
		home, repo := b1242Repo(t, true, b1242Block("open", "lib/shared.go", "lib/sibling.go", "lib/dep.go"))
		got, stdout := b1242ExportOf(t, home, repo)
		if strings.Join(got.Siblings, ",") != "B2" || strings.Join(got.SiblingFiles, ",") != "lib/dep.go,lib/sibling.go" {
			t.Fatalf("siblings=%v files=%v: %s", got.Siblings, got.SiblingFiles, stdout)
		}
	})
}

// Carrying a sibling adds no git call to the export (no extra seconds).
func TestB1242NoExtraGitCalls(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	count := func(sibling ledger.Object) int {
		home, repo := b1242Repo(t, true, sibling)
		shim := t.TempDir()
		log := filepath.Join(shim, "calls")
		b462Write(t, filepath.Join(shim, "git"), []byte("#!/bin/sh\necho \"$*\" >> '"+log+"'\nexec '"+realGit+"' \"$@\"\n"), 0o755)
		t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
		got, stdout := b1242ExportOf(t, home, repo)
		if (sibling != nil) != (len(got.Siblings) == 1) {
			t.Fatalf("sibling carried = %v: %s", got.Siblings, stdout)
		}
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", strings.TrimPrefix(os.Getenv("PATH"), shim+string(os.PathListSeparator)))
		return strings.Count(string(data), "\n")
	}
	plain := count(nil)
	shared := count(b1242Block("open", "lib/shared.go", "lib/sibling.go", "lib/dep.go"))
	if plain == 0 || shared != plain {
		t.Fatalf("git calls: plain %d, with a sharing sibling %d; want equal", plain, shared)
	}
}
