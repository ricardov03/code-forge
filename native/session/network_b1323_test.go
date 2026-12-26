package session

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1323: a session that lost its connection is unavailable with the reason
// network. Fake CLIs only: no network, no model, no real wait.

// b1323Real is the result the claude CLI printed in two recorded sessions
// whose Mac was offline (exit 1, empty stderr), without its usage details.
const b1323Real = `{"duration_api_ms":0,"stop_reason":"stop_sequence","total_cost_usd":0,"usage":{"input_tokens":4,"output_tokens":262},"terminal_reason":"api_error","is_error":true,"num_turns":3,"subtype":"success","api_error_status":null,"api_error":"connection_failed","result":"API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)","type":"result","duration_ms":56692}`

type b1323CLI struct {
	name, stdout, stderr string
	exit                 int
}

// b1323Fake writes a fake CLI that logs its start, reads stdin, prints its
// texts and exits.
func b1323Fake(t *testing.T, dir string, c b1323CLI) string {
	t.Helper()
	bin := filepath.Join(dir, c.name)
	script := "#!/bin/sh\necho " + c.name + " >> '" + dir + "/calls'\ncat > /dev/null\ncat '" + bin + ".out'\ncat '" + bin + ".err' >&2\nexit " + strconv.Itoa(c.exit) + "\n"
	for path, text := range map[string]string{bin: script, bin + ".out": c.stdout, bin + ".err": c.stderr} {
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

type b1323Got struct {
	res   ledger.Object
	rows  []ledger.Object
	slept []float64
	calls string
}

// b1323Spawn runs one reviewer session whose ladder is the given CLIs in order.
func b1323Spawn(t *testing.T, clis ...b1323CLI) b1323Got {
	t.Helper()
	o, dir := testSetup(t)
	provider := map[string]string{"claude": "anthropic", "codex": "openai", "grok": "xai"}
	level := map[string]any{"provider": provider[clis[0].name], "model": "m-0"}
	fallback := []any{}
	bins := map[string]string{}
	for i, c := range clis {
		bins[c.name] = b1323Fake(t, dir, c)
		if i > 0 {
			fallback = append(fallback, map[string]any{"provider": provider[c.name], "model": "m-" + strconv.Itoa(i)})
		}
	}
	if len(fallback) > 0 {
		level["fallback"] = fallback
	}
	o.Cfg = map[string]any{"review": map[string]any{"allow_open_book_codex": true}, "levels": map[string]any{"L1": level}}
	if clis[0].name == "codex" {
		codexTestSchema(t)
		schema, err := LoadFindingSchema()
		if err != nil {
			t.Fatal(err)
		}
		o.Schema = schema
	}
	got := b1323Got{}
	res, err := Spawn(o, Deps{Stderr: &strings.Builder{}, Home: dir, Bins: bins, Environ: []string{"PATH=/usr/bin:/bin"},
		Sleep: func(ms float64) { got.slept = append(got.slept, ms) }, Random: func() float64 { return 0.5 },
		WriteRow: func(r ledger.Object) error { got.rows = append(got.rows, r); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	got.res = res
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	got.calls = strings.Join(strings.Fields(string(calls)), ",")
	return got
}

// b1323Want checks the result and its one row against a status and a reason.
func b1323Want(t *testing.T, got b1323Got, status string, reason any) {
	t.Helper()
	if got.res.Get("status") != status || got.res.Get("reason") != reason {
		t.Errorf("result = %v / %v, want %v / %v", got.res.Get("status"), got.res.Get("reason"), status, reason)
	}
	last := got.rows[len(got.rows)-1]
	if last.Get("event") != "session" || last.Get("status") != status || last.Get("reason") != reason {
		t.Errorf("row = %v / %v / %v, want session / %v / %v", last.Get("event"), last.Get("status"), last.Get("reason"), status, reason)
	}
}

func b1323Event(message string) string {
	return `{"type":"error","message":"` + message + `"}` + "\n"
}

func TestB1323ConnectionFailedIsUnavailable(t *testing.T) {
	cases := map[string]b1323CLI{
		"claude real record":     {"claude", b1323Real, "", 1},
		"claude stderr code":     {"claude", "", "starting\nAPI Error: request failed (ECONNREFUSED)\n", 1},
		"claude stderr name":     {"claude", "", "Error: connection_failed\n", 1},
		"codex request":          {"codex", b1323Event("error sending request for url (https://example.invalid/responses)"), "", 1},
		"codex connection":       {"codex", b1323Event("Connection failed: tcp connect error"), "", 1},
		"codex stream request":   {"codex", b1323Event("stream disconnected before completion: error sending request for url (https://example.invalid/responses)"), "", 1},
		"codex stream code":      {"codex", b1323Event("stream disconnected before completion: read ETIMEDOUT"), "", 1},
		"codex api error":        {"codex", b1323Event("API Error: getaddrinfo EAI_AGAIN"), "", 1},
		"codex turn.failed":      {"codex", `{"type":"turn.failed","error":{"message":"stream disconnected before completion: stream closed before response.completed"}}` + "\n", "", 1},
		"codex after reconnects": {"codex", b1323Event("Reconnecting... 5/5") + b1323Event("stream disconnected before completion: error sending request"), "", 1},
	}
	for _, code := range []string{"ECONNRESET", "ECONNREFUSED", "ETIMEDOUT", "ENOTFOUND", "EAI_AGAIN"} {
		cases["claude result "+code] = b1323CLI{"claude", `{"type":"result","is_error":true,"result":"API Error: Connection error (` + code + `)"}`, "", 1}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := b1323Spawn(t, c)
			b1323Want(t, got, "unavailable", "network")
			if len(got.rows) != 1 {
				t.Errorf("rows = %d, want 1", len(got.rows))
			}
		})
	}
}

func TestB1323NetworkErrorTakesFallback(t *testing.T) {
	lost := b1323CLI{"claude", b1323Real, "", 1}
	t.Run("next route", func(t *testing.T) {
		got := b1323Spawn(t, lost, b1323CLI{"grok", `{"text":"plain answer"}`, "", 0})
		if got.res.Get("status") != "ok" || got.res.Get("provider") != "xai" || got.res.Get("fallback_step") != 1.0 {
			t.Errorf("result = %v", got.res)
		}
		if got.calls != "claude,grok" || len(got.slept) != 0 {
			t.Errorf("calls = %q slept = %v, want each route once and no backoff", got.calls, got.slept)
		}
		if len(got.rows) != 2 || got.rows[0].Get("reason") != "network" || got.rows[1].Get("status") != "ok" {
			t.Errorf("rows = %v", got.rows)
		}
	})
	t.Run("one route", func(t *testing.T) {
		got := b1323Spawn(t, lost)
		b1323Want(t, got, "unavailable", "network")
		if got.calls != "claude" || len(got.slept) != 0 || len(got.rows) != 1 {
			t.Errorf("calls = %q slept = %v rows = %d, want one start, no wait, one row", got.calls, got.slept, len(got.rows))
		}
	})
}

func TestB1323ProseIsNotNetworkError(t *testing.T) {
	claudeError := func(extra, result string) string {
		return `{"type":"result","is_error":true,` + extra + `"result":"` + result + `"}`
	}
	for _, c := range []struct {
		name   string
		cli    b1323CLI
		status string
		reason any
	}{
		{"control: a real lost connection", b1323CLI{"claude", b1323Real, "", 1}, "unavailable", "network"},
		{"ok answer", b1323CLI{"claude", `{"type":"result","is_error":false,"result":"API Error: ENOTFOUND is what the test expects"}`, "API Error: ECONNRESET\n", 0}, "ok", nil},
		{"failed session prose", b1323CLI{"claude", claudeError("", "I could not fix the ECONNRESET test"), "", 1}, "failed", "exit 1"},
		{"part of a longer word", b1323CLI{"claude", claudeError("", "API Error: MY_ECONNRESET_TEST is not set"), "", 1}, "failed", "exit 1"},
		{"stderr prose", b1323CLI{"claude", "", "the test says Error: connect ECONNREFUSED 127.0.0.1\n", 1}, "failed", "exit 1"},
		{"http 400", b1323CLI{"claude", claudeError(`"api_error_status":400,`, "API Error: 400 the text ENOTFOUND is not valid"), "", 1}, "failed", "exit 1"},
		{"codex incomplete response", b1323CLI{"codex", b1323Event("stream disconnected before completion: Incomplete response returned, reason: max_output_tokens"), "", 1}, "failed", "exit 1"},
		{"codex reconnect notice", b1323CLI{"codex", b1323Event("Reconnecting... 2/5 (stream disconnected before completion: error sending request)"), "", 1}, "failed", "exit 1"},
		{"codex later failure", b1323CLI{"codex", b1323Event("stream disconnected before completion: error sending request") + `{"type":"turn.failed","error":{"message":"the model refused the task"}}` + "\n", "", 1}, "failed", "exit 1"},
		{"login wins", b1323CLI{"claude", claudeError(`"api_error":"connection_failed","api_error_status":401,`, "API Error: 401 ECONNRESET"), "", 1}, "unavailable", "login-expired"},
		{"later login line wins", b1323CLI{"claude", "", "API Error: read ECONNRESET\nError: not logged in\n", 1}, "unavailable", "login-expired"},
		{"rate limit wins", b1323CLI{"claude", claudeError(`"api_error":"connection_failed","api_error_status":429,`, "API Error: 429 ECONNRESET"), "", 1}, "unavailable", "rate-limited"},
		{"capacity wins", b1323CLI{"claude", claudeError(`"api_error":"connection_failed",`, "API Error: Overloaded (ECONNRESET)"), "", 1}, "unavailable", "at-capacity"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b1323Want(t, b1323Spawn(t, c.cli), c.status, c.reason)
		})
	}
	// A session stopped by its time limit did not end by the lost connection
	// its CLI had reported (and may have repaired) before.
	t.Run("time limit", func(t *testing.T) {
		o, _ := testSetup(t)
		o.Cfg = map[string]any{"levels": map[string]any{"L1": map[string]any{"provider": "anthropic", "model": "m-0"}}}
		res, err := Spawn(o, Deps{Stderr: &strings.Builder{}, WriteRow: func(ledger.Object) error { return nil },
			Exec: func(execOpts) execResult {
				return execResult{TimedOut: true, Stderr: "API Error: read ECONNRESET\n"}
			}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Get("status") != "timeout" || res.Get("reason") != "killed after 900000 ms" {
			t.Errorf("result = %v / %v, want the timeout", res.Get("status"), res.Get("reason"))
		}
	})
}

func TestB1323SleptTimeIsRecorded(t *testing.T) {
	const keys = "event,role,level,provider,model,effort,fallback_step,run,block,status,tokens_in,tokens_out,tokens_source,usd,cost_source,duration_ms"
	for _, c := range []struct {
		name string
		jump float64
		keys string
	}{
		{"slept 802 s", 802000, keys + ",slept_ms"},
		{"slept 30 s", 30000, keys},
		{"no sleep", 0, keys},
		{"clock set back", -802000, keys},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, dir := testSetup(t)
			o.Cfg = map[string]any{"levels": map[string]any{"L1": map[string]any{"provider": "anthropic", "model": "m-0"}}}
			bin := b1323Fake(t, dir, b1323CLI{"claude", `{"is_error":false,"result":"done"}`, "", 0})
			var rows []ledger.Object
			res, err := Spawn(o, Deps{Stderr: &strings.Builder{}, Home: dir, Bins: map[string]string{"claude": bin}, Environ: []string{"PATH=/usr/bin:/bin"},
				WriteRow: func(r ledger.Object) error { rows = append(rows, r); return nil },
				// the clock jumps once the CLI has started, as after a sleep
				NowMs: func() float64 {
					now := float64(time.Now().UnixMilli())
					if _, err := os.Stat(filepath.Join(dir, "calls")); err == nil {
						now += c.jump
					}
					return now
				}})
			if err != nil {
				t.Fatal(err)
			}
			if res.Get("status") != "ok" || len(rows) != 1 {
				t.Fatalf("status = %v rows = %d", res.Get("status"), len(rows))
			}
			var got []string
			for _, f := range rows[0] {
				got = append(got, f.Key)
			}
			if strings.Join(got, ",") != c.keys {
				t.Errorf("row keys = %s\nwant       %s", strings.Join(got, ","), c.keys)
			}
			const slack = 20000 // a loaded machine may start the CLI late
			if d, _ := rows[0].Get("duration_ms").(float64); d < c.jump || d > c.jump+slack {
				t.Errorf("duration_ms = %v, want about %v", d, c.jump)
			}
			if c.jump > 60000 {
				if s, _ := rows[0].Get("slept_ms").(float64); math.Abs(s-c.jump) > 5000 || s != math.Trunc(s) {
					t.Errorf("slept_ms = %v, want about %v in whole ms", rows[0].Get("slept_ms"), c.jump)
				}
			}
			if res.Get("slept_ms") != nil {
				t.Errorf("the result itself has slept_ms = %v, want it on the row only", res.Get("slept_ms"))
			}
		})
	}
}
