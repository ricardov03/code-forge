// Trusted offline acceptance; do not copy into the coding project.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
)

type task struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

func require(ok bool, label string) {
	if !ok {
		panic(label)
	}
}
func main() {
	code := 0
	func() {
		defer func() {
			if failure := recover(); failure != nil {
				fmt.Fprintln(os.Stderr, failure)
				code = 1
			}
		}()
		run()
	}()
	if code != 0 {
		os.Exit(code)
	}
}
func run() {
	project := os.Args[1]
	work, e := os.MkdirTemp(".", "task-accept-")
	require(e == nil, "temp")
	work, e = filepath.Abs(work)
	require(e == nil, "absolute temp path")
	defer os.RemoveAll(work)
	binary := filepath.Join(work, "tasks")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = project
	b, e := build.CombinedOutput()
	require(e == nil, "build: "+string(b))
	db := filepath.Join(work, "tasks with spaces.json")
	call := func(ok bool, args ...string) []byte {
		c := exec.Command(binary, append([]string{"--db", db}, args...)...)
		c.Dir = project
		var stderr strings.Builder
		c.Stderr = &stderr
		b, e := c.Output()
		require((e == nil) == ok, "exit: "+strings.Join(args, " "))
		if !ok {
			require(stderr.Len() > 0, "error diagnostic")
		}
		return b
	}
	list := func() []task {
		var rows []task
		raw := call(true, "list")
		require(json.Unmarshal(raw, &rows) == nil && rows != nil, "list JSON array")
		return rows
	}
	require(len(list()) == 0, "empty list")
	var a task
	require(json.Unmarshal(call(true, "add", "  Buy café, milk  "), &a) == nil, "add JSON")
	require(a == (task{1, "Buy café, milk", false}), "first task")
	var second task
	require(json.Unmarshal(call(true, "add", "Ship MVP"), &second) == nil && second == (task{2, "Ship MVP", false}), "second task")
	require(reflect.DeepEqual(list(), []task{a, second}), "persistent ordered list")
	var done task
	require(json.Unmarshal(call(true, "done", "1"), &done) == nil && done == (task{1, a.Title, true}), "done")
	var again task
	require(json.Unmarshal(call(true, "done", "1"), &again) == nil && again == (task{1, a.Title, true}), "idempotent done")
	require(reflect.DeepEqual(list(), []task{done, second}), "done persisted")
	before, e := os.ReadFile(db)
	require(e == nil, "db exists")
	for _, args := range [][]string{{"add", "  "}, {"done", "999"}, {"delete", "0"}, {"done", "x"}, {"unknown"}, {"add"}} {
		call(false, args...)
		after, e := os.ReadFile(db)
		require(e == nil && string(after) == string(before), "rejected command mutated db")
	}
	var deleted struct {
		Deleted int `json:"deleted"`
	}
	require(json.Unmarshal(call(true, "delete", "1"), &deleted) == nil && deleted.Deleted == 1, "delete response")
	require(reflect.DeepEqual(list(), []task{second}), "delete persisted")
	var third task
	require(json.Unmarshal(call(true, "add", "Next"), &third) == nil && third.ID == 3, "deleted id not reused")
	require(json.Unmarshal(call(true, "delete", "3"), &deleted) == nil && deleted.Deleted == 3, "delete latest id")
	var fourth task
	require(json.Unmarshal(call(true, "add", "Fourth"), &fourth) == nil && fourth.ID == 4, "latest deleted id not reused")
	require(len(list()) == 2, "restart persistence")
	require(os.WriteFile(db, []byte("broken"), 0600) == nil, "corrupt fixture")
	call(false, "list")
	after, e := os.ReadFile(db)
	require(e == nil && string(after) == "broken", "corrupt db overwritten")
}
