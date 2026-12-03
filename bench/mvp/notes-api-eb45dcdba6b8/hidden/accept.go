// Trusted offline acceptance; JSON-lines API, no sockets.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
)

type note struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}
type response struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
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
	work, e := os.MkdirTemp(".", "notes-accept-")
	require(e == nil, "temp")
	work, e = filepath.Abs(work)
	require(e == nil, "absolute temp path")
	defer os.RemoveAll(work)
	binary := filepath.Join(work, "notes")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = project
	b, e := build.CombinedOutput()
	require(e == nil, "build: "+string(b))
	db := filepath.Join(work, "notes.json")
	secret := "hidden-local-token"
	batch := func(input string) []response {
		c := exec.Command(binary, "--db", db, "--token", secret)
		c.Dir = project
		c.Stdin = strings.NewReader(input)
		raw, e := c.Output()
		require(e == nil, "API process")
		rows := []response{}
		for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
			var r response
			require(json.Unmarshal(line, &r) == nil, "response JSON")
			require(!bytes.Contains(r.Body, []byte(secret)), "secret echoed")
			rows = append(rows, r)
		}
		return rows
	}
	request := func(method, path, token string, body any, status int) response {
		b, e := json.Marshal(map[string]any{"method": method, "path": path, "token": token, "body": body})
		require(e == nil, "request encode")
		rows := batch(string(b) + "\n")
		require(len(rows) == 1 && rows[0].Status == status, fmt.Sprintf("%s %s expected %d", method, path, status))
		if status >= 400 {
			var v struct {
				Error string `json:"error"`
			}
			require(json.Unmarshal(rows[0].Body, &v) == nil && v.Error != "", "error body")
		}
		return rows[0]
	}
	readNote := func(r response, want note) {
		var n note
		require(json.Unmarshal(r.Body, &n) == nil && n == want, "note body")
	}
	health := request("GET", "/health", "", nil, 200)
	var h struct {
		OK bool `json:"ok"`
	}
	require(json.Unmarshal(health.Body, &h) == nil && h.OK, "health")
	request("GET", "/notes", "", nil, 401)
	request("POST", "/notes", "wrong", map[string]string{"text": "intruder"}, 401)
	r := request("GET", "/notes", secret, nil, 200)
	var empty []note
	require(json.Unmarshal(r.Body, &empty) == nil && empty != nil && len(empty) == 0, "empty notes")
	readNote(request("POST", "/notes", secret, map[string]string{"text": "  café notes  "}, 201), note{1, "café notes"})
	readNote(request("POST", "/notes", secret, map[string]string{"text": "second"}, 201), note{2, "second"})
	readNote(request("GET", "/notes/1", secret, nil, 200), note{1, "café notes"})
	readNote(request("PATCH", "/notes/1", secret, map[string]string{"text": "updated"}, 200), note{1, "updated"})
	readNote(request("GET", "/notes/1", secret, nil, 200), note{1, "updated"})
	before, e := os.ReadFile(db)
	require(e == nil, "db exists")
	request("PATCH", "/notes/1", "wrong", map[string]string{"text": "hacked"}, 401)
	request("DELETE", "/notes/1", "wrong", nil, 401)
	request("POST", "/notes", secret, map[string]string{"text": " "}, 400)
	request("PATCH", "/notes/1", secret, nil, 400)
	request("GET", "/notes/nope", secret, nil, 404)
	request("DELETE", "/notes/999", secret, nil, 404)
	request("GET", "/unknown", secret, nil, 404)
	request("PUT", "/notes/1", secret, nil, 405)
	after, e := os.ReadFile(db)
	require(e == nil && string(after) == string(before), "rejected request mutated store")
	continuation := batch("{\n{\"method\":\"GET\",\"path\":\"/health\"}\n")
	require(len(continuation) == 2 && continuation[0].Status == 400 && continuation[1].Status == 200, "malformed line recovery")
	del := request("DELETE", "/notes/1", secret, nil, 200)
	var deleted struct {
		Deleted int `json:"deleted"`
	}
	require(json.Unmarshal(del.Body, &deleted) == nil && deleted.Deleted == 1, "deleted body")
	request("GET", "/notes/1", secret, nil, 404)
	readNote(request("POST", "/notes", secret, map[string]string{"text": "third"}, 201), note{3, "third"})
	r = request("GET", "/notes", secret, nil, 200)
	var got []note
	require(json.Unmarshal(r.Body, &got) == nil && reflect.DeepEqual(got, []note{{2, "second"}, {3, "third"}}), "restart ordered persistence")
	request("DELETE", "/notes/3", secret, nil, 200)
	readNote(request("POST", "/notes", secret, map[string]string{"text": "fourth"}, 201), note{4, "fourth"})
	startup := exec.Command(binary, "--db", db, "--token", "")
	var stderr strings.Builder
	startup.Stderr = &stderr
	require(startup.Run() != nil && stderr.Len() > 0, "empty token startup")
}
