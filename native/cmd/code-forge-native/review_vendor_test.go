package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/reviewq"
)

func TestB1128ReviewVendorQueuesNothing(t *testing.T) {
	repo, home := b452EnqueueFixture(t, nil)
	for _, file := range []string{"vendor/modules.txt", "vendor/example/a.go", "native/vendor/modules.txt", "native/vendor/example/a.go"} {
		full := filepath.Join(repo, file)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("// generated\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"vendor/modules.txt", "vendor/example/a.go", "native/vendor/example/a.go"} {
		got := reviewFileExec(t, repo, home, false, file, "--block", "B1")
		if got.code != 0 || !strings.Contains(got.stdout, "not reviewed (review.exclude ") || !strings.Contains(got.stdout, file) {
			t.Fatalf("review-file %s = %+v; want excluded", file, got)
		}
	}
	entries, err := os.ReadDir(filepath.Join(repo, ".code-forge", "queue"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("vendor review queued %d entries", len(entries))
	}
}

func TestB1128VendorExclusion(t *testing.T) {
	repo := t.TempDir()
	// A directory named vendor alone is still hand-written source.
	rule, ok := reviewEnqueueExclusion("", repo, "", "native/vendor/example/a.go")
	if !ok || rule != "" {
		t.Fatalf("unmarked vendor = %q, %v", rule, ok)
	}
	marker := filepath.Join(repo, "native", "vendor", "modules.txt")
	if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("# example v1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"native/vendor/modules.txt", "native/vendor/example/a.go", "native/vendor/deleted.go"} {
		rule, ok = reviewEnqueueExclusion("", repo, "", file)
		if !ok || rule != "native/vendor/**" {
			t.Fatalf("%s = %q, %v", file, rule, ok)
		}
	}
	for _, tc := range []struct {
		rules []any
		want  string
	}{
		{[]any{}, ""}, {[]any{"native/vendor/**"}, "native/vendor/**"},
	} {
		cfg := map[string]any{"review": map[string]any{"exclude": tc.rules}}
		rule, ok := reviewq.Exclusion(cfg, "native/vendor/example/a.go")
		if !ok || rule != tc.want {
			t.Fatalf("explicit rules %v = %q, %v", tc.rules, rule, ok)
		}
	}
	for _, file := range []string{"native/vendors/a.go", "vendor/a.go", "native/a.go"} {
		rule, ok = reviewEnqueueExclusion("", repo, "", file)
		if !ok || rule != "" {
			t.Fatalf("source %s = %q, %v", file, rule, ok)
		}
	}
}
