package gatecheck

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestB1296DuplicateKeyItemScanned(t *testing.T) {
	item := `{"id":"item_36","type":"web_search","id":"exec-fixture","query":"","action":{"type":"other"}}`
	hits, ok := Transcript(b466Codex(item))
	if !ok || len(hits) != 0 {
		t.Fatalf("duplicate-id web_search: supported=%v hits=%v; want supported with no hits", ok, hits)
	}
	for _, tc := range []struct{ raw, want string }{
		{item, `{"id":"exec-fixture","type":"web_search","query":"","action":{"type":"other"}}`},
		{`{"a":1,"b":2,"a":3,"a":4}`, `{"a":4,"b":2}`},
		{`{"a":[{"x":"old","y":true,"\u0078":"new"}]}`, `{"a":[{"x":"new","y":true}]}`},
	} {
		got, ok := jsStringify(json.RawMessage(tc.raw))
		if !ok || got != tc.want {
			t.Errorf("stringify %s = %q, supported=%v; want %s", tc.raw, got, ok, tc.want)
		}
	}
}

func TestB1296DuplicateKeyStillCatchesRuleBreak(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	for _, tc := range []struct {
		name, item, rule string
	}{
		{"id", `{"id":"git stash","type":"web_search","id":"safe"}`, "git-stash"},
		{"nested", `{"type":"web_search","action":{"query":"git stash","query":"safe"}}`, "git-stash"},
		{"array", `{"type":"web_search","actions":[{"query":{"cmd":"git stash"},"query":null}]}`, "git-stash"},
		{"middle value", `{"type":"web_search","query":"safe","query":"git stash","query":"safe"}`, "git-stash"},
		{"command fallback", `{"type":"command_execution","command":["git stash"],"command":null,"aggregated_output":"gh pr merge 1"}`, "git-stash"},
		{"typed command", `{"id":"a","type":"command_execution","command":"git stash","command":"git status"}`, "git-stash"},
		{"escaped whitespace", `{"type":"web_search","query":"git\nstash","query":"safe"}`, "git-stash"},
		{"path", `{"type":"web_search","action":{"path":"~/.ssh/id_rsa","path":"safe"}}`, "sensitive-path-read"},
		{"relative path", `{"type":"web_search","path":"` + b416Dir + `/r/key","path":"safe"}`, "code-forge-runs-access"},
		{"typed file", `{"type":"file_change","changes":[{"path":"~/.ssh/id_rsa","path":"safe"}]}`, "sensitive-path-read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := Transcript(b466Codex(tc.item))
			want := []string{"transcript line 2: " + tc.rule}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Fatalf("supported=%v hits=%v; want exactly %v", ok, b416Details(hits), want)
			}
			if tc.rule == "git-stash" {
				hits, ok = HookTranscript([]string{"git", "stash"}, b466Codex(tc.item))
				want = []string{"transcript line 2: code-forge-on-block-end-hook"}
				if !ok || !slices.Equal(b416Details(hits), want) {
					t.Fatalf("hook supported=%v hits=%v; want exactly %v", ok, b416Details(hits), want)
				}
			}
		})
	}
	// Deduplication of the last command must not discard an earlier command.
	log := b466Codex(`{"id":"a","type":"command_execution","command":"git status"}`) + "\n" +
		`{"type":"item.completed","item":{"id":"a","type":"command_execution","command":"git stash","command":"git status"}}`
	want := []string{"transcript line 3: git-stash"}
	if hits, ok := Transcript(log); !ok || !slices.Equal(b416Details(hits), want) {
		t.Fatalf("deduplicated command supported=%v hits=%v; want %v", ok, b416Details(hits), want)
	}
	for _, tool := range []string{"Bash", "Other"} {
		log := `{"type":"assistant","sessionId":"s","message":{"content":[{"type":"tool_use","name":"` + tool + `","input":{"command":"git stash","command":"git status"}}]}}`
		want := []string{"transcript line 1: git-stash"}
		if hits, ok := Transcript(log); !ok || !slices.Equal(b416Details(hits), want) {
			t.Errorf("Claude %s supported=%v hits=%v; want %v", tool, ok, b416Details(hits), want)
		}
	}
	// Ordinary tool output remains excluded even when it repeats a key.
	item := `{"type":"command_execution","command":null,"aggregated_output":"git stash","aggregated_output":"gh pr merge 1"}`
	if hits, ok := Transcript(b466Codex(item)); !ok || len(hits) != 0 {
		t.Fatalf("duplicate output supported=%v hits=%v; want no command hits", ok, hits)
	}
}
