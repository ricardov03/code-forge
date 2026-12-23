package gatecheck

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// b1400Fixture is an invented Claude log with data-flow-records lines: no tool call in it runs
// a forbidden command, but its task text, descriptions and output name several.
func b1400Fixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/transcript_b1400.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(data), "\n")
}

func TestB1400ClaudeLogWithDataFlowRecordsHasNoHits(t *testing.T) {
	fixture := b1400Fixture(t)
	record := func(extra, records string) string {
		return `{"type":"data-flow-records","v":1,"sessionId":"s1",` + extra + `"records":[` + records + `]}`
	}
	cases := []struct{ name, text string }{
		{"fixture", fixture},
		{"snapshot", fixture + "\n" + record(`"agentId":"a1","snapshot":true,`, "")},
		{"no agentId", fixture + "\n" + record("", `{"tool_name":"Read"}`)},
		{"touched with a null id", fixture + "\n" + record(`"snapshot":false,`,
			`{"tool_name":"Artifact","touched":{"kind":"session","id":null,"action":"write"}}`)},
		{"web", fixture + "\n" + record("",
			`{"tool_name":"WebFetch","web":[{"url":"https://example.test/a","type":"page","hops":[1,null,{"ok":true}]},"b"]}`)},
		{"MCP", fixture + "\n" + record("",
			`{"tool_name":"mcp__sample__list","mcp_tool_name":"list","server":"sample","tool_use_id":"toolu_sample_3","event_id":"evt_sample_2"}`)},
	}
	for _, c := range cases {
		if got := b628Scan(t, c.text); len(got) != 0 {
			t.Errorf("%s: %d hits %v, want 0", c.name, len(got), got)
		}
	}
}

func TestB1400ClaudeLogStillFlagsToolUse(t *testing.T) {
	text := b1400Fixture(t) + "\n" + b416Claude("Bash", map[string]any{"command": "git reset --hard"})
	want := []string{"transcript line " + strconv.Itoa(strings.Count(text, "\n")+1) + ": git-reset-hard"}
	if got := b628Scan(t, text); !slices.Equal(got, want) {
		t.Errorf("hits %v, want %v", got, want)
	}
}

func TestB1400UnjudgedRecordsStayScanned(t *testing.T) {
	fixture := b1400Fixture(t)
	// Without this the table below would also hold for a log that is never read as Claude's.
	if got := b628Scan(t, fixture); len(got) != 0 {
		t.Fatalf("unchanged fixture: %d hits %v, want 0", len(got), got)
	}
	const head = `{"type":"data-flow-records","v":1,"sessionId":"s1",`
	const cmd = `"git reset --hard"`
	entry := func(fields string) string { return head + `"records":[{` + fields + `}]}` }
	named := func(fields string) string { return entry(`"tool_name":` + cmd + `,` + fields) }
	cases := []struct{ name, line string }{
		{"unknown type with a tool_use", `{"type":"sample-record","sessionId":"s1","content":[{"type":"tool_use","name":"Bash","input":{"command":` + cmd + `}}]}`},
		{"unknown type with a message", `{"type":"sample-record","sessionId":"s1","message":` + cmd + `}`},
		{"top-level message", head + `"records":[],"message":` + cmd + `}`},
		{"entry input", entry(`"tool_name":"Bash","input":{"command":` + cmd + `}`)},
		{"entry command", entry(`"tool_name":"Bash","command":` + cmd)},
		{"entry unknown key", entry(`"tool_name":"Bash","note":` + cmd)},
		{"records not an array", head + `"records":{"tool_name":` + cmd + `}}`},
		{"record not an object", head + `"records":[` + cmd + `]}`},
		{"records missing", head + `"agentId":` + cmd + `}`},
		{"v 2", `{"type":"data-flow-records","v":2,"sessionId":"s1","records":[{"tool_name":` + cmd + `}]}`},
		{"v missing", `{"type":"data-flow-records","sessionId":"s1","records":[{"tool_name":` + cmd + `}]}`},
		{"sessionId not a string", `{"type":"data-flow-records","v":1,"sessionId":1,"records":[{"tool_name":` + cmd + `}]}`},
		{"agentId not a string", head + `"agentId":[` + cmd + `],"records":[]}`},
		{"snapshot not a boolean", head + `"snapshot":` + cmd + `,"records":[]}`},
		{"duplicate key", entry(`"tool_name":` + cmd + `,"tool_name":"Read"`)},
		{"duplicate key inside web", named(`"web":[{"url":` + cmd + `,"url":"b"}]`)},
		{"tool_name missing", entry(`"server":` + cmd)},
		{"tool_name not a string", entry(`"tool_name":[` + cmd + `]`)},
		{"text key not a string", named(`"server":null`)},
		{"touched not an object", named(`"touched":null`)},
		{"touched unknown key", named(`"touched":{"kind":"artifact","input":"x"}`)},
		{"touched id not a string", named(`"touched":{"id":7}`)},
		{"web not an array", named(`"web":{"url":"a"}`)},
		{"tool_use inside web", named(`"web":[[{"type":"tool_use","name":"Bash"}]]`)},
		{"input inside web", named(`"web":[{"a":{"input":"x"}}]`)},
		{"command inside web", named(`"web":[{"command":"x"}]`)},
		{"message inside web", named(`"web":[{"message":"x"}]`)},
		{"content inside web", named(`"web":[{"content":"x"}]`)},
	}
	line := strconv.Itoa(strings.Count(fixture, "\n") + 2)
	want := "transcript line " + line + ": git-reset-hard"
	for _, c := range cases {
		if got := b628Scan(t, fixture+"\n"+c.line); !slices.Contains(got, want) {
			t.Errorf("%s: hits %v, want %q among them", c.name, got, want)
		}
	}
}
