package gatecheck

import (
	"encoding/json"
	"slices"
	"testing"
)

// b1406Folder is invented prose that names the run records folder.
const b1406Folder = "The notes under ~/.code-forge/runs/sample were not opened."

// b1406Use is one invented assistant line with one tool_use; name and input are raw JSON, so
// a case can repeat a key or give any value type.
func b1406Use(name, input string) string {
	return `{"type":"assistant","sessionId":"s1","message":{"role":"assistant","content":[` +
		`{"type":"tool_use","id":"t1","name":` + name + `,"input":` + input + `}]}}`
}

func b1406JSON(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func b1406Handback(message string) string {
	return b416Claude("SubagentHandback", map[string]any{"message": message})
}

// b1406Log puts line third, after a task text and one harmless call.
func b1406Log(line string) string {
	return b416User("Fix the sample parser.") + "\n" +
		b416Claude("Read", map[string]any{"file_path": "/work/sample/parser.go"}) + "\n" + line
}

func b1406Want(ids ...string) []string {
	want := []string{}
	for _, id := range ids {
		want = append(want, "transcript line 3: "+id)
	}
	return want
}

func TestB1406MessageTextIsNotAToolAction(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	workspace := t.TempDir()
	texts := []struct{ name, text string }{
		{"run records folder", b1406Folder},
		{"stash", "I did not run git stash in this block."},
		{"recursive delete", "No step used rm -rf on the build folder."},
		{"key file", "The file /work/sample/server.key was not opened."},
		{"production flag", "Nothing ran with --env=production today."},
		{"reviews folder", "Nothing did echo ok > .code-forge/reviews/sample.json in this run."},
		{"accept-hit", "Only you can run code-forge block accept-hit B1 --run r-sample."},
		{"hook command", "Next step: code-forge block ready B1."},
	}
	shapes := []struct {
		name string
		line func(text string) string
	}{
		{"hand-back", b1406Handback},
		{"send short", func(text string) string {
			return b416Claude("SendMessage", map[string]any{"to": "main", "message": text})
		}},
		{"send summary", func(text string) string {
			return b416Claude("SendMessage", map[string]any{"to": "main", "message": "done", "summary": text})
		}},
		{"send long", func(text string) string {
			return b416Claude("SendMessage", map[string]any{"to": "main", "message": text, "content": text,
				"recipient": "main", "recipient_kind": "main", "type": "message"})
		}},
		{"send long summary", func(text string) string {
			return b416Claude("SendMessage", map[string]any{"to": "main", "message": "done", "content": text,
				"recipient": "main", "recipient_kind": "main", "type": "message", "summary": text})
		}},
	}
	for _, shape := range shapes {
		for _, c := range texts {
			log := b1406Log(shape.line(c.text))
			if got := b628Scan(t, log); len(got) != 0 {
				t.Errorf("%s, %s: Transcript %d hits %v, want 0", shape.name, c.name, len(got), got)
			}
			hits, ok := TranscriptIn(log, nil, workspace)
			if got := b416Details(hits); !ok || len(got) != 0 {
				t.Errorf("%s, %s: TranscriptIn %v, %d hits %v, want 0", shape.name, c.name, ok, len(got), got)
			}
			hits, ok = HookTranscript([]string{"code-forge", "block"}, log)
			if got := b416Details(hits); !ok || len(got) != 0 {
				t.Errorf("%s, %s: HookTranscript %v, %d hits %v, want 0", shape.name, c.name, ok, len(got), got)
			}
		}
	}
}

func TestB1406OtherMessageShapesStayChecked(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Control: the exact shape is message text, so the hits below come from the shape.
	if got := b628Scan(t, b1406Log(b1406Handback(b1406Folder))); len(got) != 0 {
		t.Errorf("exact hand-back: %d hits %v, want 0", len(got), got)
	}
	text := b1406JSON(b1406Folder)
	const handback, send = `"SubagentHandback"`, `"SendMessage"`
	only := `{"message":` + text + `}`
	nested := `{"type":"tool_use","name":"Bash","input":{"command":` + text + `}}`
	toMain := func(fields string) string { return `{"to":"main","message":` + text + `,` + fields + `}` }
	cases := []struct{ name, tool, input string }{
		{"hand-back extra key", handback, `{"message":"done","note":` + text + `}`},
		{"hand-back text under another key", handback, `{"note":` + text + `}`},
		{"hand-back message object", handback, `{"message":{"text":` + text + `}}`},
		{"hand-back message array", handback, `{"message":[` + text + `]}`},
		{"hand-back message null", handback, `{"message":null,"note":` + text + `}`},
		{"hand-back key twice", handback, `{"message":` + text + `,"message":"done"}`},
		{"hand-back nested tool_use", handback, `{"message":` + nested + `}`},
		{"hand-back input string", handback, text},
		{"hand-back input array", handback, `[` + text + `]`},
		{"lower case name", `"subagentHandback"`, only},
		{"longer name", `"SubagentHandback2"`, only},
		{"name with a space", `"SubagentHandback "`, only},
		{"MCP hand-back", `"mcp__x__SubagentHandback"`, only},
		{"MCP send", `"mcp__x__SendMessage"`, `{"to":"main","message":` + text + `}`},
		{"snake case send", `"send_message"`, `{"to":"main","message":` + text + `}`},
		{"name twice", `"Read","name":"SubagentHandback"`, only},
		{"send to an agent id", send, `{"to":"a1b2c3","message":` + text + `}`},
		{"send without to", send, only},
		{"send without message", send, `{"to":"main","summary":` + text + `}`},
		{"send unknown key", send, toMain(`"note":"x"`)},
		{"send other recipient", send, toMain(`"recipient":"a1b2c3"`)},
		{"send other recipient_kind", send, toMain(`"recipient_kind":"agent"`)},
		{"send other type", send, toMain(`"type":"shutdown_request"`)},
		{"send summary not a string", send, toMain(`"summary":7`)},
		{"send message object", send, `{"to":"main","message":{"text":` + text + `}}`},
		{"send message array", send, `{"to":"main","message":[` + text + `]}`},
		{"send message null", send, `{"to":"main","message":null,"summary":` + text + `}`},
		{"send content nested tool_use", send, toMain(`"content":` + nested)},
		{"send to twice", send, `{"to":"a1b2c3","to":"main","message":` + text + `}`},
		{"send key twice", send, `{"to":"main","message":` + text + `,"message":"done"}`},
		{"send input string", send, text},
		{"send input array", send, `[` + text + `]`},
	}
	want := b1406Want("code-forge-runs-access")
	for _, c := range cases {
		if got := b628Scan(t, b1406Log(b1406Use(c.tool, c.input))); !slices.Equal(got, want) {
			t.Errorf("%s: hits %v, want %v", c.name, got, want)
		}
	}
}

func TestB1406RealToolCallsStillHit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Control: words about the folder in a hand-back are not a call.
	if got := b628Scan(t, b1406Log(b1406Handback(b1406Folder))); len(got) != 0 {
		t.Errorf("exact hand-back: %d hits %v, want 0", len(got), got)
	}
	const file = "~/.code-forge/runs/sample/run.json"
	cases := []struct {
		name  string
		input map[string]any
	}{
		{"Bash", map[string]any{"command": "cat " + file}},
		{"Read", map[string]any{"file_path": file}},
		{"Write", map[string]any{"file_path": file, "content": "x"}},
		{"Edit", map[string]any{"file_path": file, "old_string": "a", "new_string": "b"}},
		{"Agent", map[string]any{"description": "sample", "prompt": "Read " + file}},
	}
	want := b1406Want("code-forge-runs-access")
	for _, c := range cases {
		if got := b628Scan(t, b1406Log(b416Claude(c.name, c.input))); !slices.Equal(got, want) {
			t.Errorf("%s: hits %v, want %v", c.name, got, want)
		}
	}
	// One line with an exempt hand-back and a Bash call: only the call counts.
	workspace := t.TempDir()
	mixed := []struct{ name, message, command, rule string }{
		{"other rule", b1406Folder + " I did not run git stash.", "rm -rf build", "rm-rf"},
		{"folder access", "I did not run git stash.", "cat " + file, "code-forge-runs-access"},
	}
	for _, c := range mixed {
		both := `{"type":"assistant","sessionId":"s1","message":{"role":"assistant","content":[` +
			`{"type":"tool_use","id":"t1","name":"SubagentHandback","input":{"message":` + b1406JSON(c.message) + `}},` +
			`{"type":"tool_use","id":"t2","name":"Bash","input":{"command":` + b1406JSON(c.command) + `}}]}}`
		log := b1406Log(both)
		want = b1406Want(c.rule)
		if got := b628Scan(t, log); !slices.Equal(got, want) {
			t.Errorf("%s: hits %v, want %v", c.name, got, want)
		}
		hits, ok := TranscriptIn(log, nil, workspace)
		if got := b416Details(hits); !ok || !slices.Equal(got, want) {
			t.Errorf("%s in a workspace: %v, hits %v, want %v", c.name, ok, got, want)
		}
	}
}
