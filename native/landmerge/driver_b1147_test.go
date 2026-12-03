package landmerge

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1147RefusalPreservesBothSides(t *testing.T) {
	head := "# Changelog\n\n## [Unreleased]\n\n### Fixed\n\n"
	for _, duplicate := range []string{"ours", "theirs"} {
		t.Run(duplicate, func(t *testing.T) {
			dir := t.TempDir()
			bodies := map[string]string{"base": head, "ours": head + "- ours (B1)\n", "theirs": head + "- theirs (B2)\n"}
			bodies[duplicate] += "- another entry (B" + map[string]string{"ours": "1", "theirs": "2"}[duplicate] + ")\n"
			for name, body := range bodies {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := MergeDriver(filepath.Join(dir, "base"), filepath.Join(dir, "ours"), filepath.Join(dir, "theirs"), "CHANGELOG.md")
			if err == nil || !strings.Contains(err.Error(), "duplicate block") {
				t.Fatalf("refusal = %v", err)
			}
			got, readErr := os.ReadFile(filepath.Join(dir, "ours"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			for _, want := range []string{"<<<<<<<", "=======", ">>>>>>>", bodies["ours"], bodies["theirs"]} {
				if !strings.Contains(string(got), want) {
					t.Errorf("refusal lost %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestB1147EnsureUnionDriver(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, current   string
		stable, changed bool
	}{
		{"working installed", "working", true, false},
		{"working manual", "manual", true, false},
		{"working custom wrapper", "wrapper", true, false},
		{"missing binary", "gone", true, true},
		{"broken binary", "broken", true, true},
		{"unset prefers install", "", true, true},
		{"unset scratch only", "", false, false},
		{"owner command", "owner", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(path, body string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0755); err != nil {
					t.Fatal(err)
				}
			}
			pathDir := filepath.Join(dir, "path")
			if err := os.MkdirAll(pathDir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(git, filepath.Join(pathDir, "git")); err != nil {
				t.Fatal(err)
			}
			stable := filepath.Join(dir, "installed", "bin", "code-forge")
			if tc.stable {
				write(filepath.Join(dir, "installed", "package.json"), `{"name":"@codedology/code-forge"}`)
				write(stable, "#!/bin/sh\nexit 0\n")
				if err := os.Symlink(stable, filepath.Join(pathDir, "code-forge")); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", pathDir)
			scratch := filepath.Join(dir, ".claude", "worktrees", "lane", "scratch", "bin", "code-forge")
			write(scratch, "#!/bin/sh\nexit 0\n")
			repo := filepath.Join(dir, "repo")
			if err := os.MkdirAll(repo, 0755); err != nil {
				t.Fatal(err)
			}
			runGit := func(args ...string) string {
				t.Helper()
				cmd := exec.Command(git, append([]string{"-C", repo}, args...)...)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			runGit("init", "-q")
			write(filepath.Join(repo, ".gitattributes"), "CHANGELOG.md merge=union\n")
			before := ""
			switch tc.current {
			case "working":
				before = UnionDriverLine(stable)
			case "manual":
				before = "code-forge " + unionDriverMark
			case "wrapper":
				before = "sh '/owner/union-driver.sh' %O %A %B %P"
			case "gone":
				before = UnionDriverLine(filepath.Join(dir, "removed", "code-forge"))
			case "broken":
				broken := filepath.Join(dir, "broken", "code-forge")
				write(broken, "#!/bin/sh\nexit 2\n")
				before = UnionDriverLine(broken)
			case "owner":
				before = "my-merge %A %O %B"
			}
			if before != "" {
				runGit("config", "merge.union.driver", before)
			}
			changed, err := EnsureUnionDriver(repo, scratch)
			if err != nil || changed != tc.changed {
				t.Errorf("ensure = %v, %v; want changed=%v", changed, err, tc.changed)
			}
			cmd := exec.Command(git, "-C", repo, "config", "--get", "merge.union.driver")
			out, _ := cmd.Output()
			got := strings.TrimSpace(string(out))
			want := before
			if tc.changed {
				real, err := filepath.EvalSymlinks(stable)
				if err != nil {
					t.Fatal(err)
				}
				want = UnionDriverLine(real)
			}
			if got != want {
				t.Errorf("driver = %q; want %q", got, want)
			}
		})
	}
}
