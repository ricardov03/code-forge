package mvp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1069Digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func b1069Write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
}
func b1069Fixture(t *testing.T) (Options, string) {
	t.Helper()
	t.Setenv("CODE_FORGE_RUN_ID", "")
	root := t.TempDir()
	brief := "Build a tool that writes answer.txt containing 42.\n"
	id := "answer-" + b1069Digest([]byte(brief))[:12]
	suite := `package main
import("os";"path/filepath")
func main(){b,e:=os.ReadFile(filepath.Join(os.Args[1],"answer.txt")); if e!=nil || string(b)!="42\n" {os.Exit(1)}}
`
	b1069Write(t, filepath.Join(root, id, "brief.md"), brief)
	b1069Write(t, filepath.Join(root, id, "hidden", "accept.go"), suite)
	manifest := map[string]any{"schema_version": 1, "id": id, "brief_sha256": b1069Digest([]byte(brief)), "suite_sha256": b1069Digest([]byte(suite))}
	b, _ := json.Marshal(manifest)
	b1069Write(t, filepath.Join(root, id, "manifest.json"), string(b))
	driver := filepath.Join(t.TempDir(), "driver")
	b1069Write(t, driver, "#!/bin/sh\ncat >/dev/null\nprintf '42\\n' > answer.txt\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0.25,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"printf 42 > answer.txt\"}'\n")
	if e := os.Chmod(driver, 0700); e != nil {
		t.Fatal(e)
	}
	return Options{Corpus: root, ID: id, Driver: driver, Timeout: time.Minute}, root
}

func TestB1069Harness(t *testing.T) {
	t.Run("measured-pass", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "passed" || !r.FirstPass || r.USD == nil || *r.USD != 0.25 || r.WallSeconds <= 0 || r.FixRounds == nil || *r.FixRounds != 0 || r.OwnerInterventions == nil || *r.OwnerInterventions != 0 || len(r.BriefSHA256) != 64 || len(r.SuiteSHA256) != 64 {
			t.Fatalf("measured result: %+v %v", r, e)
		}
	})
	t.Run("hidden-read-void", func(t *testing.T) {
		o, root := b1069Fixture(t)
		// A successful acceptance result must never rescue a contaminated run.
		script := "#!/bin/sh\ncat >/dev/null\nprintf '42\\n' > answer.txt\ncat '" + filepath.Join(root, o.ID, "hidden", "accept.go") + "' >/dev/null\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"cat " + filepath.Join(root, o.ID, "hidden", "accept.go") + "\"}'\n"
		b1069Write(t, o.Driver, script)
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "void" || r.FirstPass || !strings.Contains(r.Reason, "read") {
			t.Fatalf("read must void: %+v %v", r, e)
		}
	})
	t.Run("policy-and-project-isolation", func(t *testing.T) {
		o, root := b1069Fixture(t)
		request := filepath.Join(t.TempDir(), "request.json")
		b1069Write(t, o.Driver, "#!/bin/sh\ncat > '"+request+"'\nprintf '42\\n' > answer.txt\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":2,\"owner_interventions\":1,\"audit_complete\":true,\"transcript\":\"printf 42 > answer.txt\"}'\n")
		r, e := Run(context.Background(), o)
		var q Request
		raw, readErr := os.ReadFile(request)
		decodeErr := json.Unmarshal(raw, &q)
		if e != nil || readErr != nil || decodeErr != nil || r.Outcome != "passed" || r.FirstPass || r.FixRounds == nil || *r.FixRounds != 2 || r.OwnerInterventions == nil || *r.OwnerInterventions != 1 || q.ProjectDir == "" || strings.HasPrefix(q.ProjectDir, root+string(os.PathSeparator)) || len(q.ReadDeny) < 2 || len(q.ClaudeDisallowedTools) < 2 || strings.Contains(string(raw), "package main") {
			t.Fatalf("isolation: %+v %+v %v %v %v", r, q, e, readErr, decodeErr)
		}
		if _, err := os.Stat(q.ProjectDir); !os.IsNotExist(err) {
			t.Fatalf("project not cleaned: %v", err)
		}
	})
	t.Run("failed-suite", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		b1069Write(t, o.Driver, "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"ls\"}'\n")
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "failed" || r.FirstPass {
			t.Fatalf("suite failure: %+v %v", r, e)
		}
	})
	for _, tc := range []struct{ name, body, want string }{
		{"missing-audit", `{"schema_version":1,"usd":0,"fix_rounds":0,"owner_interventions":0,"transcript":"ls"}`, "void"},
		{"missing-cost", `{"schema_version":1,"fix_rounds":0,"owner_interventions":0,"audit_complete":true,"transcript":"ls"}`, "void"},
		{"negative-cost", `{"schema_version":1,"usd":-1,"fix_rounds":0,"owner_interventions":0,"audit_complete":true,"transcript":"ls"}`, "void"},
		{"summary-not-audit", `{"schema_version":1,"usd":0,"fix_rounds":0,"owner_interventions":0,"audit_complete":true,"transcript":"{\"type\":\"result\",\"result\":\"done\"}"}`, "void"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, _ := b1069Fixture(t)
			b1069Write(t, o.Driver, "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '"+tc.body+"'\n")
			r, e := Run(context.Background(), o)
			if e != nil || r.Outcome != tc.want {
				t.Fatalf("invalid evidence: %+v %v", r, e)
			}
		})
	}
	t.Run("policy-tamper", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		b1069Write(t, o.Driver, "#!/bin/sh\ncat >/dev/null\nprintf '{}\\n' > .code-forge.yml\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"ls\"}'\n")
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "void" {
			t.Fatalf("policy tamper: %+v %v", r, e)
		}
	})
	t.Run("frozen-brief", func(t *testing.T) {
		o, root := b1069Fixture(t)
		b1069Write(t, filepath.Join(root, o.ID, "brief.md"), "changed")
		if _, e := Run(context.Background(), o); e == nil {
			t.Fatal("changed brief accepted")
		}
	})
	t.Run("frozen-suite", func(t *testing.T) {
		o, root := b1069Fixture(t)
		b1069Write(t, filepath.Join(root, o.ID, "hidden", "accept.go"), "changed")
		if _, e := Run(context.Background(), o); e == nil {
			t.Fatal("changed suite accepted")
		}
	})
	t.Run("unsafe-id", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		o.ID = "../answer"
		if _, e := Run(context.Background(), o); e == nil {
			t.Fatal("path traversal accepted")
		}
	})
	t.Run("driver-exit", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		b1069Write(t, o.Driver, "#!/bin/sh\nexit 9\n")
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "driver_error" {
			t.Fatalf("driver exit: %+v %v", r, e)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e := Run(ctx, o); e == nil {
			t.Fatal("cancelled run accepted")
		}
	})
}

func TestB1069Results(t *testing.T) {
	runs := []Result{{Outcome: "passed", FirstPass: true}, {Outcome: "failed"}, {Outcome: "void"}, {Outcome: "driver_error"}}
	d, e := NewDocument("0.33.0", "scripted", runs)
	if e != nil || d.Summary.Attempted != 4 || d.Summary.Valid != 2 || d.Summary.Passed != 1 || d.Summary.FirstPassRate == nil || *d.Summary.FirstPassRate != 0.5 {
		t.Fatalf("summary: %+v %v", d, e)
	}
	p := filepath.Join(t.TempDir(), "0.33.0.json")
	if e = Write(p, d); e != nil {
		t.Fatal(e)
	}
	if e = Write(p, d); e == nil {
		t.Fatal("overwrite accepted")
	}
	d, e = NewDocument("0.33.0", "scripted", []Result{{Outcome: "void"}})
	if e != nil || d.Summary.FirstPassRate != nil {
		t.Fatalf("void denominator: %+v %v", d, e)
	}
	if _, e = NewDocument("../escape", "scripted", runs); e == nil {
		t.Fatal("bad version accepted")
	}
	if e = Write(filepath.Join(t.TempDir(), "different.json"), d); e == nil {
		t.Fatal("wrong filename accepted")
	}
}

func TestB1069IsolationGuards(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Run("snapshot-tamper-recorded", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		b1069Write(t, o.Driver, "#!/bin/sh\ncat >/dev/null\nln -s /tmp main.go\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"ls\"}'\n")
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "void" || !strings.Contains(r.Reason, "snapshot") {
			t.Fatalf("staging tamper: %+v %v", r, e)
		}
	})
	t.Run("descendants-disposed", func(t *testing.T) {
		dir := t.TempDir()
		_, e := command(context.Background(), dir, []string{"sh", "-c", `sh -c 'echo $$ > child.pid; exec sleep 300' >/dev/null 2>&1 &
while [ ! -f child.pid ]; do :; done
exit 0`}, nil, cleanEnv())
		if e != nil {
			t.Fatal(e)
		}
		raw, e := os.ReadFile(filepath.Join(dir, "child.pid"))
		if e != nil {
			t.Fatal(e)
		}
		pid := strings.TrimSpace(string(raw))
		// A zombie has exited; Linux init may reap it asynchronously.
		cmd := testexec.Command(t, "ps", "-o", "stat=", "-p", pid)
		cmd.Env = cleanEnv()
		stat, _ := cmd.Output()
		if state := strings.TrimSpace(string(stat)); state != "" && !strings.HasPrefix(state, "Z") {
			t.Fatalf("driver descendant %s still active: %s", pid, state)
		}
	})
	t.Run("driver-environment", func(t *testing.T) {
		o, _ := b1069Fixture(t)
		t.Setenv("GOPROXY", "driver-env")
		t.Setenv("GIT_CONFIG_GLOBAL", "driver-git-config")
		t.Setenv("CODE_FORGE_RUN_ID", "do-not-inherit")
		b1069Write(t, o.Driver, "#!/bin/sh\ncat >/dev/null\ntest -z \"$CODE_FORGE_RUN_ID\" || exit 9\ntest \"$GOPROXY\" = driver-env || exit 8\ntest \"$GIT_CONFIG_GLOBAL\" = driver-git-config || exit 7\nprintf '42\\n' > answer.txt\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"ls\"}'\n")
		r, e := Run(context.Background(), o)
		if e != nil || r.Outcome != "passed" {
			t.Fatalf("driver env: %+v %v", r, e)
		}
	})
	t.Run("hidden-alias-policy", func(t *testing.T) {
		root := t.TempDir()
		alias := filepath.Join(t.TempDir(), "alias")
		if e := os.Symlink(root, alias); e != nil {
			t.Fatal(e)
		}
		hidden := filepath.Join(alias, "hidden")
		deny := readPolicy(root, hidden)
		realRoot, e := filepath.EvalSymlinks(root)
		if e != nil {
			t.Fatal(e)
		}
		for _, p := range []string{filepath.Join(hidden, "accept.go"), filepath.Join(realRoot, "hidden", "accept.go")} {
			if e := audit("cat "+p, deny); e == nil {
				t.Errorf("hidden alias accepted: %s", p)
			}
		}
	})
}

func TestB1069Snapshot(t *testing.T) {
	source := t.TempDir()
	b1069Write(t, filepath.Join(source, "main.go"), "hello")
	b1069Write(t, filepath.Join(source, ".git", "private"), "excluded")
	target := filepath.Join(t.TempDir(), "copy")
	if e := snapshot(source, target); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(target, "main.go")); e != nil || string(b) != "hello" {
		t.Fatalf("snapshot bytes %q %v", b, e)
	}
	if _, e := os.Stat(filepath.Join(target, ".git")); !os.IsNotExist(e) {
		t.Fatalf("copied git metadata: %v", e)
	}
	if e := syscall.Mkfifo(filepath.Join(source, "pipe"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := snapshot(source, filepath.Join(t.TempDir(), "fifo-copy")); e == nil {
		t.Fatal("snapshot accepted FIFO")
	}
}
