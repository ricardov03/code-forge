package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/reviewq"
	"gopkg.in/yaml.v3"
)

func TestB1359GoldenReviewExclude(t *testing.T) {
	data, err := os.ReadFile("../../../.code-forge.yml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	path := "native/review/testdata/x_golden.json"
	rule, known := reviewq.Exclusion(cfg, path)
	if !known || rule != "native/*/testdata/*_golden.json" {
		t.Fatalf("golden must be excluded by committed config: rule=%q known=%v", rule, known)
	}
	for _, other := range []string{"native/review/testdata/x_fixture.json", "native/review/x_golden.json"} {
		if rule, _ := reviewq.Exclusion(cfg, other); rule != "" {
			t.Fatalf("source %s wrongly excluded by %s", other, rule)
		}
	}
	for _, mode := range []string{"review", "pre-commit", "pre-push"} {
		t.Run(mode, func(t *testing.T) {
			f, remote := b1237Setup(t)
			// Keep the fixture's local fake providers and use the real exclusion list.
			var values []string
			for _, v := range cfg["review"].(map[string]any)["exclude"].([]any) {
				values = append(values, `"`+v.(string)+`"`)
			}
			text := strings.Replace(b553Config, "review:\n", "review:\n  exclude: ["+strings.Join(values, ",")+"]\n", 1)
			f.stage(t, ".code-forge.yml", text)
			f.mustGit(t, f.repo, "commit", "-qm", "configure exclusions")
			f.mustGit(t, f.repo, "push", "-q", "origin", "main")
			if mode == "pre-commit" {
				f.cf(t, "hook", "install", "--max", "300")
			}
			if mode == "pre-push" {
				f.cf(t, "hook", "install", "--pre-push", "--max", "300")
			}
			f.stage(t, path, "{\"output\":\"generated\"}\n")
			wantCalls := 0
			if mode != "review" {
				f.stage(t, "src/a.txt", "hello\nB1359 normal file\nthree\n")
				wantCalls = 1
			}
			if mode == "review" {
				code, output := f.call(t, f.repo, "review", "--staged", "--json", "--max", "300")
				if code != 0 || !strings.Contains(output, "review.exclude native/*/testdata/*_golden.json") {
					t.Fatalf("staged review: %d: %s", code, output)
				}
			} else {
				if code, output := f.git(t, f.repo, "commit", "-qm", "golden"); code != 0 {
					t.Fatalf("commit: %d: %s", code, output)
				}
				if mode == "pre-push" {
					if code, output := f.git(t, f.repo, "push", "origin", "main"); code != 0 {
						t.Fatalf("push: %d: %s", code, output)
					}
					if got, want := f.remoteMain(t, remote), f.mustGit(t, f.repo, "rev-parse", "HEAD"); got != want {
						t.Fatalf("remote=%s want=%s", got, want)
					}
				}
			}
			calls := f.callPackets(t)
			if len(calls) != wantCalls {
				t.Fatalf("model reviews=%d, want %d normal-file reviews", len(calls), wantCalls)
			}
			for _, packet := range calls {
				if !strings.Contains(packet, "\nfile: src/a.txt\n") || strings.Contains(packet, "\nfile: "+path+"\n") {
					t.Fatalf("hook must review only normal file: %s", packet)
				}
			}
			if _, err := os.Stat(filepath.Join(f.repo, path)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
