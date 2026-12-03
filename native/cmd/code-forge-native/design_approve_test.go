package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/sign"
)

func b1066Project(t *testing.T) (home, repo string) {
	t.Helper()
	home, repo = smallProject(t, "project:\n  slug: repo\n")
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for file, data := range map[string]string{
		"design/design.json":                  `{"name":"Fixture","scope":["login","settings"]}`,
		"design/screens/login/screen.json":    `{"title":"Login","versions":[{"file":"v1.html","tradeoff":"One"},{"file":"v2.html","tradeoff":"Two"}]}`,
		"design/screens/login/v1.html":        `<link href="../../tokens/tokens.css" rel="stylesheet"><h1>Login one</h1>`,
		"design/screens/login/v2.html":        `<link href="../../tokens/tokens.css" rel="stylesheet"><h1>Login two</h1>`,
		"design/screens/settings/screen.json": `{"title":"Settings","versions":[{"file":"v1.html","tradeoff":"Simple"}]}`,
		"design/screens/settings/v1.html":     `<link href="../../tokens/tokens.css" rel="stylesheet"><h1>Settings</h1>`,
		"design/tokens/tokens.css":            `@import "extra.css"; [data-theme=dark]{color:white} body{background:url('../assets/bg.svg')}`,
		"design/tokens/extra.css":             `:root {color-scheme:light dark}`,
		"design/assets/bg.svg":                `<svg/>`,
	} {
		writeHomeFile(t, repo, file, data)
	}
	record, _ := json.Marshal(map[string]any{"run_id": "r-design", "project": "repo", "workspace": repo, "status": "active", "blocks": map[string]any{}})
	writeHomeFile(t, home, ".code-forge/runs/r-design.json", string(record))
	writeHomeFile(t, home, ".code-forge/runs/r-design.key", strings.Repeat("k", 32))
	if err := os.Chmod(filepath.Join(home, ".code-forge/runs/r-design.key"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, home, ".code-forge/ledger/repo.jsonl", `{"run":"r-design","event":"run.start"}`+"\n")
	return
}
func b1066Terminal(t *testing.T, tty bool, ask func(string) (humanask.Result, error)) {
	t.Helper()
	oldTTY, oldAsk := autopilotIsTTY, autopilotConfirmPiped
	autopilotIsTTY = func() bool { return tty }
	autopilotConfirmPiped = ask
	t.Cleanup(func() { autopilotIsTTY = oldTTY; autopilotConfirmPiped = oldAsk })
}
func b1066Grant(t *testing.T, home string) {
	t.Helper()
	file := filepath.Join(home, ".code-forge/runs/r-design.json")
	data, _ := os.ReadFile(file)
	var record map[string]any
	_ = json.Unmarshal(data, &record)
	record["autopilot"] = map[string]any{"grant_id": "g1", "status": "active", "until_done": true, "planned_blocks": []string{"B1"}, "until": nil, "started_at": "2026-12-02T00:00:00.000Z", "scopes": []string{}, "deny": []string{}, "delegate": "L2", "caps": map[string]any{}, "stop_at": 0.8}
	data, _ = json.Marshal(record)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
func b1066Unwritten(t *testing.T, home, repo string, before []byte) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(repo, "design/outcome.json")); !os.IsNotExist(err) {
		t.Fatalf("outcome written: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
	if string(data) != string(before) {
		t.Fatalf("ledger changed: %s", data)
	}
	entries, _ := os.ReadDir(filepath.Join(repo, "design"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".outcome-") || e.Name() == ".approve.lock" {
			t.Fatalf("temporary approval file left: %s", e.Name())
		}
	}
}
func b1066Outcome(t *testing.T, repo string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "design/outcome.json"))
	if err != nil {
		t.Fatal(err)
	}
	var outcome map[string]any
	if err := json.Unmarshal(data, &outcome); err != nil {
		t.Fatal(err)
	}
	return outcome
}
func TestB1066ApproveBoundaries(t *testing.T) {
	for _, mode := range []string{"no TTY", "yes", "grant"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b1066Project(t)
			asked := 0
			b1066Terminal(t, mode != "no TTY", func(string) (humanask.Result, error) { asked++; return humanask.Confirmed, nil })
			if mode == "grant" {
				b1066Grant(t, home)
			}
			before, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
			args := []string{"design", "approve", "login@v1"}
			wantCode, wantText := 2, "terminal"
			if mode == "yes" {
				args = append(args, "--yes")
				wantText = "--yes"
			}
			if mode == "grant" {
				wantCode, wantText = 1, "design:approve"
			}
			code, out, stderr := runCaptured(t, args...)
			if code != wantCode || !strings.Contains(stderr, wantText) || out != "" || asked != 0 {
				t.Fatalf("%s: code=%d out=%s stderr=%s asked=%d", mode, code, out, stderr, asked)
			}
			b1066Unwritten(t, home, repo, before)
		})
	}
}
func TestB1066ApproveBatchSigned(t *testing.T) {
	home, repo := b1066Project(t)
	asked := 0
	b1066Terminal(t, true, func(string) (humanask.Result, error) { asked++; return humanask.Confirmed, nil })
	code, out, stderr := runCaptured(t, "design", "approve", "settings@v1", "login@v1", "--note", "Use these exact screens")
	if code != 0 || asked != 1 || stderr != "" {
		t.Fatalf("approve: %d %s %s asks=%d", code, out, stderr, asked)
	}
	outcome := b1066Outcome(t, repo)
	if outcome["status"] != "approved" || outcome["approved_by"] != "owner" || !strings.Contains(fmt.Sprint(outcome["decisions"]), "Use these exact screens") {
		t.Fatal(outcome)
	}
	files := outcome["files"].([]any)
	if len(files) != 5 {
		t.Fatalf("transitive files: %v", files)
	}
	for _, entry := range files {
		file := entry.(map[string]any)
		data, err := os.ReadFile(filepath.Join(repo, file["path"].(string)))
		if err != nil {
			t.Fatal(err)
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		if file["sha256"] != sum || !strings.Contains(out, file["path"].(string)) || !strings.Contains(out, sum) {
			t.Fatalf("unlisted or unsealed hash: %v %s", entry, out)
		}
	}
	data, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("ledger: %s", data)
	}
	var row map[string]any
	_ = json.Unmarshal([]byte(lines[1]), &row)
	if row["event"] != "outcome.recorded" || row["step"] != "design" || row["run"] != "r-design" {
		t.Fatal(row)
	}
	if verified, err := sign.VerifyRow(row, []byte(strings.Repeat("k", 32))); err != nil || !verified.OK {
		t.Fatalf("unsigned row: %v %v", verified, err)
	}
	sealed, _ := os.ReadFile(filepath.Join(repo, "design/outcome.json"))
	if row["sha256"] != fmt.Sprintf("%x", sha256.Sum256(sealed)) {
		t.Fatal("row does not lock published outcome")
	}
}
func TestB1066ApproveFromReview(t *testing.T) {
	home, repo := b1066Project(t)
	asked := 0
	b1066Terminal(t, true, func(string) (humanask.Result, error) { asked++; return humanask.Confirmed, nil })
	review := `{"kind":"code-forge.design-review","version":1,"who":"Owner","created":"2026-12-02T12:00:00Z","items":[{"ref":"login@v1","file":"screens/login/v1.html","verdict":"approve","comments":[]},{"ref":"settings@v1","file":"screens/settings/v1.html","verdict":"reject","reason":"Try again","comments":[]}]}`
	writeHomeFile(t, repo, "export.json", review)
	code, out, stderr := runCaptured(t, "design", "approve", "--from", "export.json")
	if code != 0 || asked != 1 {
		t.Fatalf("from: %d %s %s asks=%d", code, out, stderr, asked)
	}
	outcome := b1066Outcome(t, repo)
	if outcome["status"] != "approved" || !strings.Contains(fmt.Sprint(outcome["files"]), "screens/login/v1.html") || strings.Contains(fmt.Sprint(outcome["files"]), "settings/v1") {
		t.Fatalf("wrong intent selection: %v", outcome)
	}
	beforeOutcome, _ := os.ReadFile(filepath.Join(repo, "design/outcome.json"))
	beforeLedger, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
	writeHomeFile(t, repo, "export.json", strings.Replace(review, `"who":"Owner"`, `"who":"Owner","unknown":true`, 1))
	code, _, stderr = runCaptured(t, "design", "approve", "--from", "export.json")
	if code != 1 || !strings.Contains(stderr, "unknown") || asked != 1 {
		t.Fatalf("unknown key: %d %s asks=%d", code, stderr, asked)
	}
	afterOutcome, _ := os.ReadFile(filepath.Join(repo, "design/outcome.json"))
	afterLedger, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
	if string(beforeOutcome) != string(afterOutcome) || string(beforeLedger) != string(afterLedger) {
		t.Fatal("rejected review changed the outcome or ledger")
	}
}
func TestB1066ApproveRechecks(t *testing.T) {
	for _, mode := range []string{"file", "grant"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b1066Project(t)
			before, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
			b1066Terminal(t, true, func(string) (humanask.Result, error) {
				if mode == "grant" {
					b1066Grant(t, home)
				} else {
					writeHomeFile(t, repo, "design/tokens/extra.css", "body{color:red}")
				}
				return humanask.Confirmed, nil
			})
			code, _, stderr := runCaptured(t, "design", "approve", "login@v1")
			want := "changed"
			if mode == "grant" {
				want = "design:approve"
			}
			if code != 1 || !strings.Contains(stderr, want) {
				t.Fatalf("recheck %s: %d %s", mode, code, stderr)
			}
			b1066Unwritten(t, home, repo, before)
		})
	}
}
func TestB1066ApproveReplacesAndClearsStale(t *testing.T) {
	_, repo := b1066Project(t)
	b1066Terminal(t, true, func(string) (humanask.Result, error) { return humanask.Confirmed, nil })
	for _, args := range [][]string{{"design", "approve", "login@v1", "settings@v1"}, {"design", "approve", "login@v2"}} {
		code, out, stderr := runCaptured(t, args...)
		if code != 0 {
			t.Fatalf("approve: %d %s %s", code, out, stderr)
		}
	}
	files := fmt.Sprint(b1066Outcome(t, repo)["files"])
	if strings.Contains(files, "login/v1") || !strings.Contains(files, "login/v2") || !strings.Contains(files, "settings/v1") {
		t.Fatal(files)
	}
	writeHomeFile(t, repo, "design/tokens/extra.css", ":root{color-scheme:light dark;color:red}")
	code, out, stderr := runCaptured(t, "design", "approve", "login@v2")
	if code != 0 {
		t.Fatalf("reapprove: %d %s %s", code, out, stderr)
	}
	files = fmt.Sprint(b1066Outcome(t, repo)["files"])
	if strings.Contains(files, "settings/v1") {
		t.Fatal("shared token approval silently revived another screen")
	}
}
func TestB1066ApproveCancellationAndSigner(t *testing.T) {
	for _, mode := range []string{"cancel", "signer"} {
		t.Run(mode, func(t *testing.T) {
			home, repo := b1066Project(t)
			b1066Terminal(t, true, func(string) (humanask.Result, error) { return humanask.Cancelled, nil })
			before, _ := os.ReadFile(filepath.Join(home, ".code-forge/ledger/repo.jsonl"))
			want := "cancelled"
			if mode == "signer" {
				if err := os.Chmod(filepath.Join(home, ".code-forge/runs/r-design.key"), 0o644); err != nil {
					t.Fatal(err)
				}
				want = "signer key"
			}
			code, _, stderr := runCaptured(t, "design", "approve", "login@v1")
			if code != 1 || !strings.Contains(stderr, want) {
				t.Fatalf("%s: %d %s", mode, code, stderr)
			}
			b1066Unwritten(t, home, repo, before)
		})
	}
}
