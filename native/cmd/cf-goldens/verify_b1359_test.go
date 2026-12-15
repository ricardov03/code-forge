package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1359GoldenVerifySinceOption(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"commit", "--allow-empty", "-qm", "base"}} {
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = root
		cmd.Env = append(gitx.ChildEnv(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	for _, name := range []string{"output option", "unknown revision"} {
		t.Run(name, func(t *testing.T) {
			outputFile := filepath.Join(t.TempDir(), "diff-output")
			since := "--output=" + outputFile
			if name == "unknown revision" {
				since = "b1359-unknown-revision"
			}
			var out bytes.Buffer
			err := goldenCommand(root, []string{"verify", "--changed-since", since}, &out)
			if err == nil {
				t.Errorf("--changed-since %q must return an error; output: %s", since, &out)
			} else if !strings.Contains(err.Error(), "resolve --changed-since") || !strings.Contains(err.Error(), since) {
				t.Errorf("--changed-since %q must identify the unresolved revision: %v", since, err)
			}
			if _, err := os.Stat(outputFile); !os.IsNotExist(err) {
				t.Errorf("--changed-since %q must not write %s; stat error: %v", since, outputFile, err)
			}
			if strings.Contains(out.String(), "nothing to verify") {
				t.Errorf("--changed-since %q must not report nothing to verify; output: %s", since, &out)
			}
		})
	}
}

func TestB1359GoldenVerify(t *testing.T) {
	root := t.TempDir()
	// Exercise a real, small golden and its Go implementation in an isolated repo.
	source, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	copyDir := func(from, to string) {
		t.Helper()
		err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(from, p)
			if d.IsDir() {
				return os.MkdirAll(filepath.Join(to, rel), 0755)
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(to, rel), data, 0644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	copyDir(source, filepath.Join(root, "native"))
	git := func(args ...string) string {
		cmd := testexec.Command(t, "git", args...)
		cmd.Dir = root
		env := []string{}
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if key != "GIT_DIR" && key != "GIT_WORK_TREE" && key != "GIT_INDEX_FILE" {
				env = append(env, entry)
			}
		}
		cmd.Env = append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", "native")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	path := "native/yamledit/testdata/plain_golden.json"
	var out bytes.Buffer
	check := func(args ...string) error {
		out.Reset()
		return goldenCommand(root, args, &out)
	}
	if err := check("verify", "--changed-since", base); err != nil || !strings.Contains(out.String(), "nothing to verify") {
		t.Fatalf("unchanged range must skip: %v: %s", err, &out)
	}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"} {
		t.Setenv(key, filepath.Join(root, "poison-"+key))
	}
	envTest := "package yamledit\nimport (\"os\";\"testing\")\nfunc TestB1359ChildGitEnv(t *testing.T) { _ = \"plain_golden.json\"; for _, key := range []string{\"GIT_DIR\",\"GIT_WORK_TREE\",\"GIT_INDEX_FILE\"} { if os.Getenv(key) != \"\" { t.Fatalf(\"golden test inherited %s\", key) } } }\n"
	if err := os.WriteFile(filepath.Join(root, "native/yamledit/b1359_git_env_test.go"), []byte(envTest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := check("record", path); err != nil {
		t.Fatalf("real golden regeneration failed: %v: %s", err, &out)
	}
	original, _ := os.ReadFile(filepath.Join(root, path))
	if diff := git("diff", "--", path); diff != "" {
		t.Fatalf("base golden must regenerate byte-for-byte: %s", diff)
	}
	// Change only a Go-produced output, retaining the real golden's inputs.
	edited := bytes.Replace(original, []byte(`"out": "{}\n"`), []byte(`"out": "hand edit\n"`), 1)
	if bytes.Equal(edited, original) {
		t.Fatal("real golden did not contain the chosen output")
	}
	if err := os.WriteFile(filepath.Join(root, path), edited, 0644); err != nil {
		t.Fatal(err)
	}
	git("add", path)
	git("commit", "-qm", "hand edit")
	if err := check("verify", "--changed-since", base); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "line ") || !strings.Contains(err.Error(), "record") {
		t.Fatalf("hand-edited output must be refused with path, line and fix: %v: %s", err, &out)
	}
	if err := check("record", path); err != nil {
		t.Fatal(err)
	}
	restored, _ := os.ReadFile(filepath.Join(root, path))
	if !bytes.Equal(restored, original) {
		t.Fatal("record must repair the hand-edited output exactly")
	}
	if err := check("verify", "--changed-since", base); err != nil || !strings.Contains(out.String(), "1 files equal") {
		t.Fatalf("repaired golden: %v: %s", err, &out)
	}
	widePath := "native/yamledit/testdata/plain_wide_golden.json"
	wideBytes, err := os.ReadFile(filepath.Join(root, widePath))
	if err != nil {
		t.Fatal(err)
	}
	var wide map[string]any
	if err := json.Unmarshal(wideBytes, &wide); err != nil {
		t.Fatal(err)
	}
	// Index 58 is a historical Node-only output for an unsupported input.
	wide["out"].([]any)[58] = "hand-edited Node-only output"
	wideEdit, err := json.Marshal(wide)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, widePath), wideEdit, 0644); err != nil {
		t.Fatal(err)
	}
	wideBase := git("rev-parse", "HEAD")
	git("add", widePath)
	git("commit", "-qm", "hand edit Node-only output")
	if err := check("verify", "--changed-since", wideBase); err == nil || !strings.Contains(err.Error(), "plain_wide_golden.json") || !strings.Contains(err.Error(), "Node-only output bytes changed") {
		t.Fatalf("Node-only output edit must also be refused: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, widePath), wideBytes, 0644); err != nil {
		t.Fatal(err)
	}
	orphan := "native/yamledit/testdata/orphan_golden.json"
	if err := os.WriteFile(filepath.Join(root, orphan), []byte("{}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := check("record", orphan); err == nil || !strings.Contains(err.Error(), "no test") {
		t.Fatalf("unread golden must be refused: %v", err)
	}
	git("add", orphan)
	git("commit", "-qm", "orphan")
	if err := check("verify", "--changed-since", base); err == nil || !strings.Contains(err.Error(), "no test") {
		t.Fatalf("verify must refuse unread golden: %v", err)
	}
	orphanBase := git("rev-parse", "HEAD")
	other := filepath.Join(root, "native/other/other_test.go")
	if err := os.MkdirAll(filepath.Dir(other), 0755); err != nil {
		t.Fatal(err)
	}
	otherText := "package other\nimport \"testing\"\nfunc TestOtherGolden(t *testing.T) { _ = \"orphan_golden.json\" }\n"
	if err := os.WriteFile(other, []byte(otherText), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, orphan)); err != nil {
		t.Fatal(err)
	}
	git("add", orphan)
	git("commit", "-qm", "delete orphan")
	if err := check("verify", "--changed-since", orphanBase); err != nil || !strings.Contains(out.String(), "nothing to verify") {
		t.Fatalf("deleted golden without a reader: %v: %s", err, &out)
	}
	crossReader := "package other\nimport (\"os\";\"path/filepath\";\"testing\")\nfunc TestOtherGolden(t *testing.T) { b1359OtherRead(t,\"orphan_golden.json\") }\nfunc b1359OtherRead(t *testing.T, name string) { t.Helper(); if _,err:=os.ReadFile(filepath.Join(\"..\",\"yamledit\",\"testdata\",name)); err!=nil { t.Fatalf(\"reader still expects golden: %v\",err) } }\n"
	for _, join := range []string{`filepath.Join("..","yamledit","testdata",name)`, `filepath.Join("../yamledit","testdata",name)`, `filepath.Join("..","yamledit","testdata/"+name)`} {
		body := strings.Replace(crossReader, `filepath.Join("..","yamledit","testdata",name)`, join, 1)
		if err := os.WriteFile(other, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		if err := check("verify", "--changed-since", orphanBase); err == nil || !strings.Contains(err.Error(), "reader still expects golden") {
			t.Fatalf("cross-package reader %s of deleted golden must fail: %v", join, err)
		}
	}
	if err := os.WriteFile(other, []byte(otherText), 0644); err != nil {
		t.Fatal(err)
	}
	nested := "native/cmd/example/testdata/nested_golden.json"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, nested)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, nested), []byte("{}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	nestedBase := git("rev-parse", "HEAD")
	git("add", nested)
	git("commit", "-qm", "nested unrelated golden")
	if err := check("verify", "--changed-since", nestedBase); err != nil || !strings.Contains(out.String(), "nothing to verify") {
		t.Fatalf("nested path outside the golden glob: %v: %s", err, &out)
	}
	special := "native/yamledit/testdata/é_golden.json"
	if err := os.WriteFile(filepath.Join(root, special), []byte("{}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	specialBase := git("rev-parse", "HEAD")
	git("add", special)
	git("commit", "-qm", "unread Unicode golden")
	if err := check("verify", "--changed-since", specialBase); err == nil || !strings.Contains(err.Error(), special) || !strings.Contains(err.Error(), "no test") {
		t.Fatalf("Unicode golden must not be skipped: %v", err)
	}
	if err := os.Remove(filepath.Join(root, special)); err != nil {
		t.Fatal(err)
	}
	git("add", special)
	git("commit", "-qm", "delete Unicode orphan")

	if err := os.WriteFile(filepath.Join(root, "native/yamledit/b1359_failure_test.go"), []byte("package yamledit\nimport \"testing\"\nfunc TestB1359Failure(t *testing.T) { _ = \"plain_golden.json\"; t.Fatal(\"golden test failed\") }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	git("add", "native/yamledit/b1359_failure_test.go")
	git("commit", "-qm", "failing reader")
	if err := check("verify", "--changed-since", base); err == nil || !strings.Contains(err.Error(), "golden test failed") {
		t.Fatalf("failed golden test must be refused: %v", err)
	}
}
