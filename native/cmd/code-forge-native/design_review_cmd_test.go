package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewImport(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	var out, errors bytes.Buffer
	oldOut, oldErr := safeStdout, safeStderr
	safeStdout, safeStderr = &out, &errors
	t.Cleanup(func() { safeStdout, safeStderr = oldOut, oldErr })
	if runDesignReview(nil) != 2 || runDesignReview([]string{"other"}) != 2 || runDesignReviewImport(nil) != 2 {
		t.Fatal("bad usage accepted")
	}
	const doc = `{"kind":"code-forge.design-review","version":1,"who":"Owner","created":"2026-12-02T20:00:00Z","items":[{"ref":"home@v1","file":"screens/home/v1.html","verdict":"approve","reason":"","comments":[{"id":"c1","text":"Ship heading","where":"hero"}]}]}`
	if err = os.WriteFile("session.json", []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	if runDesignReviewImport([]string{"session.json"}) != 1 {
		t.Fatal("missing design tree accepted")
	}
	if err = os.Mkdir("design", 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("design/design.json", []byte(`{"scope":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errors.Reset()
	if code := runDesignReview([]string{"import", "session.json"}); code != 0 {
		t.Fatalf("file import exit %d: %s", code, errors.String())
	}
	text := out.String()
	if !strings.Contains(text, "Approve intent: home@v1") || !strings.Contains(text, "Ship heading") || !strings.Contains(text, "hero") || !strings.Contains(text, "code-forge design approve --from 'design/reviews/") {
		t.Fatal("missing review summary or exact signing instruction", text)
	}
	stdinFile, err := os.CreateTemp(root, "B1065-stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer stdinFile.Close()
	if _, err = stdinFile.WriteString(doc); err != nil {
		t.Fatal(err)
	}
	if _, err = stdinFile.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	oldIn := os.Stdin
	os.Stdin = stdinFile
	t.Cleanup(func() { os.Stdin = oldIn })
	if runDesignReviewImport([]string{"-"}) != 0 {
		t.Fatal(errors.String())
	}
	entries, err := os.ReadDir("design/reviews")
	if err != nil || len(entries) != 2 {
		t.Fatal("file and stdin imports should append", entries, err)
	}
	if err = os.WriteFile("bad.json", []byte(strings.Replace(doc, `"verdict":"approve"`, `"verdict":"wrong"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	errors.Reset()
	if runDesignReviewImport([]string{"bad.json"}) != 1 || !strings.Contains(errors.String(), "items[0].verdict") {
		t.Fatal(errors.String())
	}
	if runDesignReviewImport([]string{"missing.json"}) != 1 {
		t.Fatal("missing review accepted")
	}
	if _, err = os.Stat(filepath.Join("design", "outcome.json")); !os.IsNotExist(err) {
		t.Fatal("import must not sign approvals", err)
	}
}
