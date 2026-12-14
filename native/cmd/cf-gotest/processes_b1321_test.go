package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/testexec"
)

func b1321Tool(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "b1321-cf-gotest")
	c := testexec.Command(t, "go", "build", "-o", bin, ".")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	return bin
}
func b1321Sample(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	script, err := filepath.Abs("../../../scripts/ci-shards.sh")
	if err != nil {
		t.Fatal(err)
	}
	// The driver is started in native/ as in CI; put the real splitter beside it.
	native := filepath.Join(root, "native")
	if err = os.MkdirAll(filepath.Join(native, "cmd/code-forge-native"), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(root, "scripts"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ci-shards.sh", "ci-shard-times.tsv"} {
		b, e := os.ReadFile(filepath.Join(filepath.Dir(script), n))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(root, "scripts", n), b, 0755); e != nil {
			t.Fatal(e)
		}
	}
	if err = os.WriteFile(filepath.Join(native, "go.mod"), []byte("module sample\n\ngo 1.22\n"), 0644); err != nil {
		t.Fatal(err)
	}
	source := "package main\nimport (\"testing\";\"os\";\"time\";\"fmt\";\"os/exec\";\"syscall\";\"strconv\")\nvar _ = syscall.Kill; var _ = strconv.Atoi; var _ = exec.Command; var _ = fmt.Println; var _ = time.Second; var _ = os.Exit\n" + body
	if err = os.WriteFile(filepath.Join(native, "cmd/code-forge-native/main_test.go"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	return native
}
func b1321Exec(t *testing.T, bin, dir, re string, extra ...string) (string, error) {
	t.Helper()
	args := []string{"--shards", "3", "--run", re, "--json", "--timeout", "30m"}
	args = append(args, extra...)
	c := testexec.Command(t, bin, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "TEST_LANE=macos", "CODE_FORGE_TEST_RUN=", "B1321_HOME="+os.Getenv("HOME"))
	out, err := c.CombinedOutput()
	return string(out), err
}
func TestB1321SelectedNamesRunOnceInProcesses(t *testing.T) {
	bin := b1321Tool(t)
	dir := b1321Sample(t, `func meet(t *testing.T, me string) { if os.Getenv("HOME")!=os.Getenv("B1321_HOME") {t.Fatal("HOME changed")}; if os.Getenv("GOROOT")=="" {t.Fatal("missing GOROOT")}; exe,_:=os.Executable();fmt.Printf("B1321_BINARY %s %d\n",exe,os.Getpid()); if err:=os.WriteFile(me,[]byte("ready"),0600);err!=nil{t.Fatal(err)}; end:=time.Now().Add(15*time.Second);for _,peer:=range []string{"a","b","c"} {for {if _,err:=os.Stat(peer);err==nil{break};if time.Now().After(end){t.Fatal("peer process never started")};time.Sleep(10*time.Millisecond)}} }
func TestA(t *testing.T){meet(t,"a")}
func TestB(t *testing.T){meet(t,"b")}
func TestC(t *testing.T){meet(t,"c");t.Skip("sample")}
func TestExcluded(t *testing.T){t.Fatal("excluded")}
`)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := t.TempDir()
	log := filepath.Join(wrapper, "b1321-builds.txt")
	if err = os.WriteFile(filepath.Join(wrapper, "go"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> '"+log+"'\nexec '"+goBin+"' \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := b1321Exec(t, bin, dir, "^Test[ABC]$")
	if err != nil {
		t.Fatalf("selected processes failed: %v\n%s", err, out)
	}
	runs, ends := map[string]int{}, map[string]int{}
	binaries, pids := map[string]bool{}, map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		var e struct{ Action, Test, Output string }
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		if strings.HasPrefix(e.Output, "B1321_BINARY ") {
			fields := strings.Fields(e.Output)
			if len(fields) != 3 {
				t.Fatal(e.Output)
			}
			binaries[fields[1]] = true
			pids[fields[2]] = true
		}
		if e.Action == "run" {
			runs[e.Test]++
		}
		if e.Test != "" && (e.Action == "pass" || e.Action == "skip") {
			ends[e.Test]++
		}
	}
	for _, n := range []string{"TestA", "TestB", "TestC"} {
		if runs[n] != 1 || ends[n] != 1 {
			t.Fatalf("%s runs=%d ends=%d\n%s", n, runs[n], ends[n], out)
		}
	}
	builds, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, line := range strings.Split(string(builds), "\n") {
		if strings.HasPrefix(line, "test -c ") {
			count++
		}
	}
	if count != 1 || len(binaries) != 1 || len(pids) != 3 {
		t.Fatalf("builds=%d binaries=%v pids=%v", count, binaries, pids)
	}
	if len(runs) != 3 {
		t.Fatalf("runs=%v", runs)
	}
	t.Run("lane split", func(t *testing.T) {
		times := b1319File(t, strings.ReplaceAll(b1319Small, "\t-\n", "\tyes\n"))
		want := []string{"TestA", "TestB TestD", "TestC TestUnknown"}
		for i := 0; i < 3; i++ {
			c := testexec.Command(t, "sh", b1319Script(t), "processes", strconv.Itoa(i), "3")
			c.Stdin = strings.NewReader("TestD\nTestC\nTestB\nTestA\nTestUnknown\n")
			c.Env = append(os.Environ(), "CI_SHARD_TIMES="+times, "TEST_LANE=macos", "RACE=")
			out, err := c.CombinedOutput()
			got := strings.Join(strings.Fields(string(out)), " ")
			if err != nil || got != want[i] {
				t.Fatalf("process %d got %q want %q: %v", i, got, want[i], err)
			}
		}
	})
}
func TestB1321RedProcessIsNamed(t *testing.T) {
	bin := b1321Tool(t)
	for _, body := range []string{`t.Fatal("failed sample")`, `fmt.Println("exit sample");os.Exit(7)`, `go func(){panic("goroutine sample")}();time.Sleep(time.Second)`, `time.Sleep(time.Hour)`} {
		t.Run(fmt.Sprint(len(body)), func(t *testing.T) {
			peer := `fmt.Println("peer finished")`
			prefix := ""
			if strings.Contains(body, "failed sample") || strings.Contains(body, "exit sample") {
				prefix = `end:=time.Now().Add(15*time.Second);for {if _,e:=os.Stat("b-ready");e==nil{break};if time.Now().After(end){t.Fatal("peer not ready")};time.Sleep(10*time.Millisecond)};if e:=os.WriteFile("a.pid",[]byte(fmt.Sprint(os.Getpid())),0600);e!=nil{t.Fatal(e)};`
				peer = `if e:=os.WriteFile("b-ready",[]byte("ready"),0600);e!=nil{t.Fatal(e)};end:=time.Now().Add(15*time.Second);for {b,e:=os.ReadFile("a.pid");if e==nil{pid,_:=strconv.Atoi(string(b));if pid>0&&syscall.Kill(pid,0)!=nil{break}};if time.Now().After(end){t.Fatal("red process never exited")};time.Sleep(10*time.Millisecond)};fmt.Println("peer finished")`
			}
			dir := b1321Sample(t, "func TestA(t *testing.T){"+prefix+body+"}\nfunc TestB(t *testing.T){"+peer+"}\n")
			args := []string{}
			if strings.Contains(body, "Hour") {
				args = []string{"--timeout", "100ms"}
			}
			out, err := b1321Exec(t, bin, dir, "^Test[AB]$", args...)
			if err == nil || !strings.Contains(out, "process 1/2") || !strings.Contains(out, "exit") || !strings.Contains(out, "peer finished") {
				t.Fatalf("missing red process/peer: %v\n%s", err, out)
			}
			passes := 0
			for _, line := range strings.Split(out, "\n") {
				var e struct{ Action, Test string }
				if json.Unmarshal([]byte(line), &e) == nil && e.Test == "TestB" && e.Action == "pass" {
					passes++
				}
			}
			if passes != 1 {
				t.Fatalf("peer pass count=%d: %s", passes, out)
			}
			if strings.Contains(body, "sample") && !strings.Contains(out, strings.Split(strings.Split(body, "\"")[1], "\"")[0]) {
				t.Fatalf("lost crash output: %s", out)
			}
		})
	}
	t.Run("outside test", func(t *testing.T) {
		dir := b1321Sample(t, `func TestA(t *testing.T){}
func TestB(t *testing.T){fmt.Println("peer finished")}
func TestMain(m *testing.M){code:=m.Run();for _,a:=range os.Args{if a=="-test.run=^(TestA)$"{go func(){panic("outside test sample")}();time.Sleep(time.Second)}};os.Exit(code)}
`)
		out, err := b1321Exec(t, bin, dir, "^Test[AB]$")
		if err == nil || !strings.Contains(out, "process 1/2") || !strings.Contains(out, "outside test sample") || !strings.Contains(out, "peer finished") {
			t.Fatalf("outside-test crash: %v %s", err, out)
		}
	})
	t.Run("inherited stdout", func(t *testing.T) {
		dir := b1321Sample(t, `func TestA(t *testing.T){c:=exec.Command(os.Args[0],"-test.run=^TestChild$");c.Stdout=os.Stdout;c.Stderr=os.Stderr;if err:=c.Start();err!=nil{t.Fatal(err)};_ = os.WriteFile("b1321-child.pid",[]byte(fmt.Sprint(c.Process.Pid)),0600)}
func TestB(t *testing.T){fmt.Println("peer finished")}
func TestChild(t *testing.T){time.Sleep(30*time.Second)}
`)
		defer func() {
			b, _ := os.ReadFile(filepath.Join(dir, "cmd/code-forge-native/b1321-child.pid"))
			pid, _ := strconv.Atoi(string(b))
			if pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}()
		out, err := b1321Exec(t, bin, dir, "^Test[AB]$")
		if err == nil || !strings.Contains(out, "process 1/2") || !strings.Contains(out, "peer finished") || !strings.Contains(out, "WaitDelay") {
			t.Fatalf("inherited stdout crash: %v %s", err, out)
		}
	})
	t.Run("cancel", func(t *testing.T) { b1321Cancel(t, bin) })
	dir := b1321Sample(t, "func TestA(t *testing.T){}")
	out, err := b1321Exec(t, bin, dir, "^Missing$")
	if err == nil || !strings.Contains(out, "empty selection") {
		t.Fatalf("empty selection: %v %s", err, out)
	}
}
func b1321AssertCalls(t *testing.T, h *b1320Harness, processes string, start, want int) {
	t.Helper()
	count := 0
	for _, c := range h.calls(t)[start:] {
		a := strings.Join(c.Args, " ")
		if !strings.Contains(a, "-b1321-simulated") && strings.HasPrefix(a, "test ") && strings.Contains(a, "-run ") {
			t.Fatalf("native test bypassed processes: %s", a)
		}
		if strings.HasPrefix(a, "run ./cmd/cf-gotest ") {
			count++
			for _, s := range []string{"--shards " + processes, "--json", "--count=1", "--timeout 30m", "--run ^("} {
				if !strings.Contains(a, s) {
					t.Fatalf("missing %q: %s", s, a)
				}
			}
		}
	}
	if count != want {
		t.Fatalf("cf-gotest ran %d commands, want %d", count, want)
	}
}
func TestB1321WorkflowRunsProcesses(t *testing.T) {
	for _, full := range []bool{true, false} {
		h := b1320HarnessNew(t)
		n := 5
		if !full {
			n = 2
		}
		for i := 1; i <= n; i++ {
			start := 0
			if i > 1 {
				start = len(h.calls(t))
			}
			if err := h.workflow(t, i, full, ""); err != nil {
				t.Fatal(err)
			}
			want := 1
			if full && i <= 2 {
				want = 2
			}
			b1321AssertCalls(t, h, "2", start, want)
		}
	}
	h := b1320HarnessNew(t)
	j := h.jobs["go-native"]
	for _, lane := range []string{"linux-race", "linux-go1.22"} {
		for _, s := range j.Steps {
			if !strings.Contains(s.Run, "cf-testtimes record") {
				continue
			}
			race := ""
			if lane == "linux-race" {
				race = "-race"
			}
			env := []string{"TEST_LANE=" + lane, "RACE=" + race, "SHARD=1", "NATIVE_SHARDS=6", "JOBS=12", "TEST_PROCESSES=" + j.Env["TEST_PROCESSES"]}
			for key, value := range s.Env {
				switch value {
				case "${{ matrix.shard }}":
					value = "1"
				case "${{ strategy.job-total }}":
					value = "12"
				}
				env = append(env, key+"="+value)
			}
			start := 0
			if lane != "linux-race" {
				start = len(h.calls(t))
			}
			if err := h.shell(t, s.Run, 1, true, env...); err != nil {
				t.Fatal(err)
			}
			if lane == "linux-race" {
				b1321AssertCalls(t, h, "3", start, 1)
			}
		}
	}
	got, plain := 0, 0
	for _, c := range h.calls(t) {
		s := strings.Join(c.Args, " ")
		if strings.HasPrefix(s, "run ./cmd/cf-gotest ") && c.Lane == "linux-race" {
			got++
		}
		if strings.HasPrefix(s, "test -json ") && c.Lane == "linux-go1.22" {
			if strings.Contains(s, "-race") || !strings.Contains(s, "-count=1 -timeout 30m -run ^(") {
				t.Fatalf("plain Linux command changed: %s", s)
			}
			plain++
		}
	}
	if got != 1 || plain != 1 {
		t.Fatalf("linux processes=%d plain=%d", got, plain)
	}
}
func TestB1321LocalShardsRunProcesses(t *testing.T) {
	for _, records := range []bool{false, true} {
		h := b1320HarnessNew(t)
		extra := []string{"TEST_PROCESSES="}
		if records {
			extra = append(extra, "CI_LOCAL_RECORDS="+filepath.Join(h.root, "b1321-records"))
		}
		for i := 1; i <= 5; i++ {
			start := 0
			if i > 1 {
				start = len(h.calls(t))
			}
			if err := h.shell(t, fmt.Sprintf("sh ../scripts/ci-local.sh shard %d", i), i, true, extra...); err != nil {
				t.Fatal(err)
			}
			want := 1
			if i <= 2 {
				want = 2
			}
			b1321AssertCalls(t, h, "2", start, want)
		}
	}
	h := b1320HarnessNew(t)
	if err := h.shell(t, "sh ../scripts/ci-local.sh shard 2", 2, true, "TEST_PROCESSES=1"); err != nil {
		t.Fatal(err)
	}
	b1321AssertCalls(t, h, "1", 0, 2)
}

// Read the event while the tests are blocked, then cancel the driver itself.
// No wall-time speed claim: all three child PIDs must disappear on both signals.
func b1321Cancel(t *testing.T, bin string) {
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			dir := b1321Sample(t, `func wait(t *testing.T){fmt.Printf("B1321_READY %d\n",os.Getpid());time.Sleep(20*time.Second)}
func TestA(t *testing.T){wait(t)}
func TestB(t *testing.T){wait(t)}
func TestC(t *testing.T){wait(t)}
`)
			c := testexec.Command(t, bin, "--shards", "3", "--run", "^Test", "--json")
			c.Dir = dir
			c.Env = append(os.Environ(), "TEST_LANE=macos", "CODE_FORGE_TEST_RUN=")
			pipe, err := c.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = c.Start(); err != nil {
				t.Fatal(err)
			}
			pids := []int{}
			finished := false
			cleanup := func() {
				if !finished {
					_ = c.Process.Kill()
					_ = c.Wait()
					finished = true
				}
				for _, pid := range pids {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
			defer cleanup()
			t.Cleanup(cleanup)
			ready := make(chan int, 3)
			drained := make(chan struct{})
			go func() {
				defer close(drained)
				scanner := bufio.NewScanner(pipe)
				for scanner.Scan() {
					var e struct{ Output string }
					if json.Unmarshal(scanner.Bytes(), &e) == nil && strings.HasPrefix(e.Output, "B1321_READY ") {
						pid, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(e.Output, "B1321_READY ")))
						ready <- pid
					}
				}
			}()
			deadline := time.NewTimer(30 * time.Second)
			defer deadline.Stop()
			for len(pids) < 3 {
				select {
				case pid := <-ready:
					if pid <= 0 {
						t.Fatal("bad PID")
					}
					pids = append(pids, pid)
				case <-drained:
					t.Fatal("events ended before three ready children")
				case <-deadline.C:
					t.Fatal("live events never arrived")
				}
			}
			if err = c.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-drained:
			case <-time.After(10 * time.Second):
				t.Fatal("signal did not stop live tests within 10s")
			}
			if err = c.Wait(); err == nil {
				t.Fatal("cancelled command passed")
			}
			finished = true
			end := time.Now().Add(5 * time.Second)
			for _, pid := range pids {
				for syscall.Kill(pid, 0) == nil {
					if time.Now().After(end) {
						t.Fatalf("child %d survived %s", pid, sig)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			pids = nil
		})
	}
}
