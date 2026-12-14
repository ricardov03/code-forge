package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1321RecordProvesProcesses(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "b1321-cf-gotest")
	c := testexec.Command(t, "go", "build", "-o", bin, "../cf-gotest")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build %v %s", err, out)
	}
	native := filepath.Join(dir, "native")
	if err := os.MkdirAll(filepath.Join(native, "cmd/code-forge-native"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ci-shards.sh", "ci-shard-times.tsv"} {
		b, err := os.ReadFile("../../../scripts/" + n)
		if err != nil {
			t.Fatal(err)
		}
		b1318Write(t, filepath.Join(dir, "scripts", n), string(b))
	}
	b1318Write(t, filepath.Join(native, "go.mod"), "module sample\n\ngo 1.22\n")
	b1318Write(t, filepath.Join(native, "cmd/code-forge-native/main_test.go"), `package main
import "testing"
func TestOne(t *testing.T){t.Log("one")}
func TestTwo(t *testing.T){t.Skip("two")}
func TestThree(t *testing.T){}
`)
	list := filepath.Join(dir, "b1321-list.txt")
	b1318Write(t, list, "TestOne\nTestThree\nTestTwo\n")
	records := filepath.Join(dir, "b1321-records")
	if err := os.Mkdir(records, 0755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(records, "b1321.json")
	code, out := b1318Command(t, native, "record", "--lane", "linux-race", "--shard", "1", "--of", "1", "--list", list, "--out", outFile, "--", bin, "--shards", "3", "--run", "^Test", "--json", "-race", "--count=1", "--timeout", "30m")
	if code != 0 {
		t.Fatalf("record of processes exit=%d: %s", code, out)
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	var r record
	if err = json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if !r.Race || len(r.Selected) != 3 || len(r.Tests) != 3 {
		t.Fatalf("record: %s", b)
	}
	seen := map[string]int{}
	for _, entry := range r.Tests {
		seen[entry.Test]++
		want := "pass"
		if entry.Test == "TestTwo" {
			want = "skip"
		}
		if entry.Result != want || entry.Seconds < 0 {
			t.Fatalf("entry=%+v", entry)
		}
	}
	for _, n := range r.Selected {
		if seen[n] != 1 {
			t.Fatalf("%s ran %d times", n, seen[n])
		}
	}
	if code, out, _ = b1318Check(t, records, "--lane", "linux-race=1"); code != 0 {
		t.Fatalf("check: %d %s", code, out)
	}
	// A record from a process that never started its selected test must be refused.
	lost := r.Tests[0].Test
	r.Tests = r.Tests[1:]
	b, _ = json.Marshal(r)
	b1318Write(t, outFile, string(b))
	if code, out, _ = b1318Check(t, records, "--lane", "linux-race=1"); code == 0 || !strings.Contains(out, "lost test "+lost) {
		t.Fatalf("lost %s accepted: %d %s", lost, code, out)
	}
}
