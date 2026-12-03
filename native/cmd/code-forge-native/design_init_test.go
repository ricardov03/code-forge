package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1061DesignInitTree(t *testing.T) {
	_, repo := smallProject(t, "")
	code, out, stderr := runCaptured(t, "design", "init")
	if code != 0 {
		t.Fatalf("init: %d %s %s", code, out, stderr)
	}
	for _, file := range []string{"design.json", "tokens/tokens.css", "tokens/system.html", "screens/template.html"} {
		data, err := os.ReadFile(filepath.Join(repo, "design", file))
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: %v", file, err)
		}
	}
	var manifest struct {
		Name  string
		Scope []string
	}
	data, _ := os.ReadFile(filepath.Join(repo, "design/design.json"))
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Name == "" || manifest.Scope == nil || len(manifest.Scope) != 0 {
		t.Fatalf("manifest: %s %v", data, err)
	}
	for _, dir := range []string{"assets", "directions", "reviews", "screens"} {
		if info, err := os.Stat(filepath.Join(repo, "design", dir)); err != nil || !info.IsDir() {
			t.Fatalf("directory %s: %v", dir, err)
		}
	}
}

func TestB1061DesignInitPreservesFiles(t *testing.T) {
	_, repo := smallProject(t, "")
	writeHomeFile(t, repo, "design/tokens/tokens.css", "owner tokens")
	writeHomeFile(t, repo, "design/design.json", "owner manifest")
	for i := 0; i < 2; i++ {
		code, out, stderr := runCaptured(t, "design", "init")
		if code != 0 {
			t.Fatalf("init: %d %s %s", code, out, stderr)
		}
	}
	for file, want := range map[string]string{"tokens/tokens.css": "owner tokens", "design.json": "owner manifest"} {
		got, _ := os.ReadFile(filepath.Join(repo, "design", file))
		if string(got) != want {
			t.Fatalf("overwrote %s: %s", file, got)
		}
	}
}

func TestB1061DesignInitRejectsSymlinks(t *testing.T) {
	_, repo := smallProject(t, "")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(repo, "design")); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runCaptured(t, "design", "init")
	if code != 1 || !strings.Contains(stderr, "symlink") {
		t.Fatalf("symlink init: %d %s", code, stderr)
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatal("wrote outside the project")
	}
}
