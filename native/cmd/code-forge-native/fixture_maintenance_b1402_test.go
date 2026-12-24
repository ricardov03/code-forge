package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/testexec"
)

// B1402: `git commit` starts `git maintenance run --auto --detach`, which holds
// .git/objects/maintenance.lock for a moment. A test that compares the ready
// fixture's files would read that lock as a change of the command under test.
func TestB1402ReadyFixtureStartsNoMaintenance(t *testing.T) {
	f := newReadyFixture(t)
	for _, c := range []struct{ name, dir string }{{"main checkout", f.repo}, {"linked worktree", f.tree}} {
		f.write(c.dir, "b1402.txt", c.name+"\n")
		f.git(c.dir, "add", "b1402.txt")
		trace := filepath.Join(t.TempDir(), "trace.json")
		// f.git strips GIT_* variables, so the traced commit is built here.
		cmd := testexec.Command(t, "git", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "traced")
		cmd.Dir = c.dir
		cmd.Env = append(gitx.ChildEnv(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TRACE2_EVENT="+trace)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: git commit: %v\n%s", c.name, err, out)
		}
		b1402CheckTrace(t, c.name, trace)
	}
}

// b1402CheckTrace reads a trace2 event file: it must record a commit, and no
// child process of it may be git's maintenance.
func b1402CheckTrace(t *testing.T, name, trace string) {
	t.Helper()
	file, err := os.Open(trace)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	defer file.Close()
	committed := false
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var event struct {
			Event string   `json:"event"`
			Name  string   `json:"name"`
			Argv  []string `json:"argv"`
		}
		if err := json.Unmarshal(lines.Bytes(), &event); err != nil {
			t.Fatalf("%s: trace line %q: %v", name, lines.Text(), err)
		}
		committed = committed || (event.Event == "cmd_name" && event.Name == "commit")
		if event.Event == "child_start" && slices.ContainsFunc(event.Argv, func(arg string) bool { return strings.Contains(arg, "maintenance") }) {
			t.Errorf("%s: git commit started a child process: %q", name, event.Argv)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !committed {
		t.Fatalf("%s: the trace records no commit", name)
	}
}
