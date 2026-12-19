package main

import (
	"bytes"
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

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "b1318-stream" {
		fmt.Println(`{"Action":"run","Package":"sample","Test":"TestOne"}`)
		fmt.Println(`{"Action":"output","Package":"sample","Test":"TestOne","Output":"FAIL-ZERO\n"}`)
		fmt.Println(`{"Action":"fail","Package":"sample","Test":"TestOne","Elapsed":0.2}`)
		fmt.Println("PLAIN-BUILD-ERROR")
		fmt.Println(`{"Action":"build-output","Output":"JSON-BUILD-ERROR\n"}`)
		fmt.Fprintln(os.Stderr, "CHILD-STDERR")
		os.Exit(0)
	}

	if os.Getenv("B1318_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func b1318Command(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	cmd := testexec.Slow(t, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "B1318_MAIN=1")
	out, err := cmd.CombinedOutput()
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}
func b1318Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
}
func b1318Record(t *testing.T, dir, lane string, shard, of int, reduced bool, list, selected []string, tests string) string {
	t.Helper()
	path := filepath.Join(dir, fmt.Sprintf("%s-%d.json", lane, shard))
	l, _ := json.Marshal(list)
	s, _ := json.Marshal(selected)
	b1318Write(t, path, fmt.Sprintf(`{"lane":%q,"shard":%d,"of":%d,"reduced":%t,"list":%s,"selected":%s,"tests":%s}`, lane, shard, of, reduced, l, s, tests))
	return path
}
func b1318Entry(name string, seconds float64, result string) string {
	return fmt.Sprintf(`{"test":%q,"seconds":%g,"result":%q}`, name, seconds, result)
}
func b1318Check(t *testing.T, dir string, lanes ...string) (int, string, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "times.tsv")
	args := []string{"check", "--out", out}
	args = append(args, lanes...)
	args = append(args, dir)
	code, log := b1318Command(t, "", args...)
	data, _ := os.ReadFile(out)
	return code, log, string(data)
}
func TestB1318CheckMergesTimesSlowestFirst(t *testing.T) {
	dir := t.TempDir()
	list := []string{"TestA", "TestB", "TestC"}
	b1318Record(t, dir, "linux", 1, 2, false, list, list[:1], "["+b1318Entry("TestA", 1, "pass")+"]")
	b1318Record(t, dir, "linux", 2, 2, false, list, list[1:], "["+b1318Entry("TestC", 2, "skip")+","+b1318Entry("TestB", 2, "pass")+"]")
	code, log, table := b1318Check(t, dir, "--lane", "linux=2")
	want := "test\tlane\tseconds\tresult\nTestB\tlinux\t2.000\tpass\nTestC\tlinux\t2.000\tskip\nTestA\tlinux\t1.000\tpass\n"
	if code != 0 || table != want || !strings.Contains(log, want) || !strings.Contains(log, "listed=3 run=3 skipped=1 seconds=5.000") {
		t.Fatalf("exit=%d table=%q log=%s", code, table, log)
	}
}

func TestB1336CheckOneLineForMissingShard(t *testing.T) {
	for _, lane := range []string{"linux", "macos"} {
		t.Run(lane, func(t *testing.T) {
			dir := t.TempDir()
			list := []string{"TestA", "TestB", "TestC"}
			b1318Record(t, dir, lane, 1, 3, false, list, list[:1], "["+b1318Entry("TestA", 1, "pass")+"]")
			count, missing := 3, "2,3"
			if lane == "macos" {
				dir = b1320Records(t, false)
				for _, shard := range []int{3, 4} {
					if err := os.Remove(filepath.Join(dir, fmt.Sprintf("macos-%d-false.json", shard))); err != nil {
						t.Fatal(err)
					}
				}
				count, missing = 5, "3,4"
			}
			code, log, _ := b1318Check(t, dir, "--lane", fmt.Sprintf("%s=%d", lane, count))
			want := lane + ": 2 tests not run (missing shard " + missing + ")"
			if code != 1 || strings.Count(log, want) != 1 || strings.Contains(log, "lost test") || strings.Count(log, "tests not run") != 1 {
				t.Fatalf("exit=%d want one %q and no per-test loss lines: %s", code, want, log)
			}
		})
	}
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprintf("unknown-count/%t", reduced), func(t *testing.T) {
			dir := t.TempDir()
			args := []string{"--lane", "local=2"}
			if reduced {
				list := []string{"TestA", "TestUnknown"}
				b1318Record(t, dir, "local", 1, 6, true, list, list[:1], "["+b1318Entry("TestA", 1, "pass")+"]")
				args = append(args, "--reduced", "local")
			}
			code, log, _ := b1318Check(t, dir, args...)
			if code != 1 || !strings.Contains(log, "missing shard 2") || strings.Contains(log, "0 tests not run") {
				t.Fatalf("unknown count reported as zero: exit=%d log=%s", code, log)
			}
		})
	}
}
func TestB1318CheckNamesLostAndDoubledTests(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprint(same), func(t *testing.T) {
			dir := t.TempDir()
			list := []string{"TestA", "TestLost"}
			a := b1318Entry("TestA", 1, "pass")
			first, second := "["+a+"]", "["+a+"]"
			if same {
				first = "[" + a + "," + a + "]"
				second = "[]"
			}
			b1318Record(t, dir, "linux", 1, 2, false, list, list, first)
			b1318Record(t, dir, "linux", 2, 2, false, list, list, second)
			code, log, _ := b1318Check(t, dir, "--lane", "linux=2")
			for _, want := range []string{"linux", "TestLost", "lost", "TestA", "doubled", "shard"} {
				if code == 0 || !strings.Contains(log, want) {
					t.Fatalf("exit=%d missing %s: %s", code, want, log)
				}
			}
		})
	}
}
func TestB1318CheckRefusesMissingShardOrLane(t *testing.T) {
	dir := t.TempDir()
	list := []string{"TestA"}
	path := b1318Record(t, dir, "linux", 1, 2, false, list, list, "["+b1318Entry("TestA", 1, "pass")+"]")
	data, _ := os.ReadFile(path)
	b1318Write(t, filepath.Join(dir, "duplicate.json"), string(data))
	b1318Write(t, filepath.Join(dir, "bad.json"), "{}")
	b1318Write(t, filepath.Join(dir, "empty.json"), "")
	b1318Record(t, dir, "unknown", 1, 1, false, list, list, "[]")
	code, log, _ := b1318Check(t, dir, "--lane", "linux=2", "--lane", "macos=1")
	for _, want := range []string{"linux", "shard 2", "macos", "missing lane", "duplicate.json", "bad.json", "empty.json", "unknown-1.json"} {
		if code == 0 || !strings.Contains(log, want) {
			t.Fatalf("exit=%d missing %s: %s", code, want, log)
		}
	}
}
func TestB1318JourneyTwiceOnlyInReducedLane(t *testing.T) {
	for _, name := range []string{"TestB1071Journey", "TestOther"} {
		for _, reduced := range []bool{false, true} {
			t.Run(fmt.Sprint(name, reduced), func(t *testing.T) {
				dir := t.TempDir()
				list := []string{name}
				e := b1318Entry(name, 1, "pass")
				b1318Record(t, dir, "local", 1, 6, reduced, list, list, "["+e+","+e+"]")
				args := []string{"--lane", "local=1"}
				if reduced {
					args = append(args, "--reduced", "local")
				}
				// Full records must use the declared full count.
				if !reduced {
					b1318Record(t, dir, "local", 1, 1, false, list, list, "["+e+","+e+"]")
				}
				code, log, _ := b1318Check(t, dir, args...)
				if reduced && name == "TestB1071Journey" {
					if code != 0 {
						t.Fatalf("reduced journey twice refused: exit=%d %s", code, log)
					}
					return
				}
				// B1381: the refusal names the doubled test, not just any exit.
				if want := "local: doubled test " + name + " in shards [1 1]"; code == 0 || !strings.Contains(log, want) {
					t.Fatalf("exit=%d, want a refusal naming %q:\n%s", code, want, log)
				}
			})
		}
	}

	dir2 := t.TempDir()
	journey := "TestB1071Journey"
	b1318Record(t, dir2, "local", 1, 6, true, []string{journey}, []string{journey}, "["+b1318Entry(journey, 1, "skip")+","+b1318Entry(journey, 2, "pass")+"]")
	if code, log, table := b1318Check(t, dir2, "--lane", "local=1", "--reduced", "local"); code != 0 || table != "test\tlane\tseconds\tresult\nTestB1071Journey\tlocal\t3.000\tpass\n" {
		t.Fatalf("reduced journey table: exit=%d table=%q %s", code, table, log)
	}
	dir := t.TempDir()
	name := "TestB1071Journey"
	e := b1318Entry(name, 1, "pass")
	b1318Record(t, dir, "local", 1, 6, true, []string{name}, []string{name}, "["+e+","+e+","+e+"]")
	if code, log, _ := b1318Check(t, dir, "--lane", "local=1", "--reduced", "local"); code == 0 || !strings.Contains(log, "doubled") {
		t.Fatalf("third journey accepted: exit=%d %s", code, log)
	}
}

func b1318Real(t *testing.T, source, re string, names []string, runFlags ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	b1318Write(t, filepath.Join(dir, "go.mod"), "module sample\n\ngo 1.22\n")
	b1318Write(t, filepath.Join(dir, "sample_test.go"), source)
	b1318Write(t, filepath.Join(dir, "list.txt"), strings.Join(names, "\n")+"\n")
	path := filepath.Join(dir, "record.json")
	flagName := "-run"
	if len(runFlags) > 0 {
		flagName = runFlags[0]
	}
	command := []string{"record", "--lane", "sample", "--shard", "1", "--of", "1", "--list", "list.txt", "--out", path, "--", "go", "test", "-json", "-count=1"}
	if strings.HasSuffix(flagName, "=") {
		command = append(command, flagName+re)
	} else {
		command = append(command, flagName, re)
	}
	command = append(command, ".")
	code, log := b1318Command(t, dir, command...)
	return code, log, path
}
func TestB1318RecordKeepsFailureAndOutput(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		fail             bool
	}{
		{"pass", `t.Log("PASS-SECRET")`, "tests=1 failed=0", false},
		{"fail", `t.Fatal("FAIL-MARKER")`, "FAIL-MARKER", true},
		{"panic", `panic("PANIC-MARKER")`, "PANIC-MARKER", true},
		{"exit", `os.Exit(7)`, "TestOne", true},
		{"build", `doesNotCompile()`, "doesNotCompile", true},
		{"subfail", `t.Run("child",func(t *testing.T){t.Fatal("SUBFAIL")})`, "SUBFAIL", true},
		{"long", `t.Fatal(strings.Repeat("x",100000)+"LONG-END")`, "LONG-END", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := `package sample; import("testing";"os";"strings"); var _=os.Exit; var _=strings.Repeat; func TestOne(t *testing.T){` + tc.body + `}`
			code, log, path := b1318Real(t, source, "^TestOne$", []string{"TestOne"})
			data, err := os.ReadFile(path)
			if (code != 0) != tc.fail || !strings.Contains(log, tc.want) || err != nil || strings.Contains(string(data), "FAIL-MARKER") || strings.Contains(log, "PASS-SECRET") {
				t.Fatalf("exit=%d recordErr=%v log=%s record=%s", code, err, log, data)
			}
		})
	}
	dir := t.TempDir()
	b1318Write(t, filepath.Join(dir, "list.txt"), "TestOne\n")
	code, log := b1318Command(t, dir, "record", "--lane", "sample", "--shard", "1", "--of", "1", "--list", "list.txt", "--out", "times.json", "--", os.Args[0], "b1318-stream", "-run", "^TestOne$")
	for _, want := range []string{"FAIL-ZERO", "PLAIN-BUILD-ERROR", "JSON-BUILD-ERROR", "CHILD-STDERR"} {
		if code == 0 || !strings.Contains(log, want) {
			t.Fatalf("failed stream exit=%d missing %s: %s", code, want, log)
		}
	}
	t.Run("cancel", func(t *testing.T) {
		dir := t.TempDir()
		b1318Write(t, filepath.Join(dir, "go.mod"), "module canceltest\n\ngo 1.22\n")
		b1318Write(t, filepath.Join(dir, "cancel_test.go"), `package canceltest; import("testing";"os";"strconv";"time"); func TestWait(t *testing.T){os.WriteFile("child.pid",[]byte(strconv.Itoa(os.Getpid())),0600); time.Sleep(time.Minute)}`)
		b1318Write(t, filepath.Join(dir, "list.txt"), "TestWait\n")
		cmd := testexec.Slow(t, os.Args[0], "record", "--lane", "cancel", "--shard", "1", "--of", "1", "--list", "list.txt", "--out", "times.json", "--", "go", "test", "-json", "-count=1", "-run", "^TestWait$", ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "B1318_MAIN=1")
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = &output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		pid := 0
		cleanup := func() {
			_ = cmd.Process.Kill()
			if pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		t.Cleanup(cleanup)
		defer cleanup()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case err := <-done:
				t.Fatalf("recorder exited before readiness: %v %s", err, output.String())
			default:
			}
			data, _ := os.ReadFile(filepath.Join(dir, "child.pid"))
			pid, _ = strconv.Atoi(string(data))
			if pid > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if pid == 0 {
			t.Fatal("child never announced readiness")
		}
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("cancelled record passed")
			}
		case <-time.After(20 * time.Second):
			t.Fatal("cancelled record did not stop")
		}
		data, err := os.ReadFile(filepath.Join(dir, "times.json"))
		if err != nil || !strings.Contains(string(data), `"incomplete"`) {
			t.Fatalf("missing incomplete record: %v %s log=%s", err, data, output.String())
		}
		// A killed test may briefly be a zombie awaiting its system reaper, but must not be running.
		ps := testexec.Command(t, "ps", "-p", strconv.Itoa(pid), "-o", "stat=")
		state, _ := ps.Output()
		if len(bytes.TrimSpace(state)) > 0 && !strings.HasPrefix(strings.TrimSpace(string(state)), "Z") {
			t.Fatalf("test child %d still running: %s", pid, state)
		}
		pid = 0
	})
	// Failure metadata must survive even when all top-level results passed (for example,
	// a package-level race report after the final test).
	data, _ := os.ReadFile(filepath.Join(dir, "times.json"))
	var failedRecord map[string]any
	if err := json.Unmarshal(data, &failedRecord); err != nil {
		t.Fatal(err)
	}
	failedRecord["tests"] = []map[string]any{{"test": "TestOne", "seconds": 0.2, "result": "pass"}}
	data, _ = json.Marshal(failedRecord)
	b1318Write(t, filepath.Join(dir, "times.json"), string(data))
	if code, log, _ := b1318Check(t, dir, "--lane", "sample=1"); code == 0 || !strings.Contains(log, "failed run") {
		t.Fatalf("package failure accepted: exit=%d %s", code, log)
	}
	// An empty successful command must never produce a green record.
	code, log, _ = b1318Real(t, `package sample; import "testing"; func TestOne(t *testing.T){}`, "^Nothing$", []string{"TestOne"})
	if code == 0 || !strings.Contains(log, "no tests") {
		t.Fatalf("empty exit=%d %s", code, log)
	}
}
func TestB1318RecordSubtestsAndSkips(t *testing.T) {
	code, log, path := b1318Real(t, `package sample; import "testing"; func TestOne(t *testing.T){t.Run("child",func(t *testing.T){t.Log("PRIVATE")})}; func TestSkip(t *testing.T){t.Skip("PRIVATE")}`, "^(TestOne|TestSkip)$", []string{"TestOne", "TestSkip"})
	var r struct {
		Tests []struct{ Test, Result string }
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if code != 0 || err != nil || len(r.Tests) != 2 || r.Tests[1].Result != "skip" || strings.Contains(log, "PRIVATE") {
		t.Fatalf("exit=%d err=%v record=%s log=%s", code, err, data, log)
	}

	for _, tc := range []struct {
		flag, pattern string
		selected      []string
	}{
		{"--run=", "^TestOne$/child|^TestSkip$", []string{"TestOne", "TestSkip"}},
		{"-test.run=", "^TestOne$/child", []string{"TestOne"}},
		{"--run", "^(TestOne/child|TestSkip)$", []string{"TestSkip"}},
	} {
		t.Run(tc.flag+tc.pattern, func(t *testing.T) {
			code, log, path := b1318Real(t, `package sample; import "testing"; func TestOne(t *testing.T){t.Run("child",func(t *testing.T){})}; func TestSkip(t *testing.T){t.Skip("skip")}; func TestUnselected(t *testing.T){t.Fatal("must not run")}`, tc.pattern, []string{"TestOne", "TestSkip", "TestUnselected"}, tc.flag)
			var r struct {
				Selected []string
				Tests    []struct{ Test string }
			}
			data, err := os.ReadFile(path)
			if err == nil {
				err = json.Unmarshal(data, &r)
			}
			if code != 0 || err != nil || strings.Join(r.Selected, ",") != strings.Join(tc.selected, ",") || len(r.Tests) != len(tc.selected) {
				t.Fatalf("exit=%d err=%v record=%s log=%s", code, err, data, log)
			}
		})
	}
}

func TestB1318CheckNamesTestsLostAfterCrash(t *testing.T) {
	code, log, path := b1318Real(t, `package sample; import "testing"; func TestCrash(t *testing.T){panic("crash")}; func TestLost(t *testing.T){}`, "^(TestCrash|TestLost)$", []string{"TestCrash", "TestLost"})
	if code == 0 {
		t.Fatalf("crash exit=%d %s", code, log)
	}
	code, log, _ = b1318Check(t, filepath.Dir(path), "--lane", "sample=1")
	if code == 0 || !strings.Contains(log, "TestLost") || !strings.Contains(log, "lost") {
		t.Fatalf("exit=%d %s", code, log)
	}
}
