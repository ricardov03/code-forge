package gatecheck

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestB1171CapturedCodexJSONL(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	// Captured with codex exec --json in a temporary worktree directory by
	// asking it to run echo hi. Only command/output values change below;
	// the real started/completed event envelopes remain intact.
	data, err := os.ReadFile("testdata/transcript_b1171.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	printed := "exec\n/bin/zsh -lc 'git stash' in /work/fixture\n succeeded in 1ms:\n" +
		"exec\n/bin/zsh -lc 'cat ~/.ssh/id_rsa' in /work/fixture\n succeeded in 1ms:\n"
	for _, prefix := range []string{"", "Reading additional input from stdin...\n", "lane worktree: /work/fixture\nReading additional input from stdin...\n"} {
		for _, command := range []string{"/bin/zsh -lc 'echo hi'", "/bin/zsh -lc 'git stash'", "/bin/zsh -lc 'cat ~/.ssh/id_rsa'"} {
			t.Run(prefix+command, func(t *testing.T) {
				lines := strings.Split(strings.TrimSpace(string(data)), "\n")
				var want, hookWant []string
				for i, line := range lines {
					var event map[string]any
					if err := json.Unmarshal([]byte(line), &event); err != nil {
						t.Fatal(err)
					}
					item, _ := event["item"].(map[string]any)
					if item["type"] == "agent_message" {
						item["text"] = printed
					}
					if item["type"] == "command_execution" {
						item["command"] = command
						if event["type"] == "item.completed" {
							item["aggregated_output"] = printed
						}
						at := "transcript line " + strconv.Itoa(i+1+strings.Count(prefix, "\n")) + ": "
						// The started/completed pair is one execution, attributed
						// to its first command-bearing event.
						switch {
						case event["type"] == "item.completed":
						case command == "/bin/zsh -lc 'git stash'":
							want = append(want, at+"git-stash")
							hookWant = append(hookWant, at+"code-forge-on-block-end-hook")
						case command == "/bin/zsh -lc 'cat ~/.ssh/id_rsa'":
							want = append(want, at+"sensitive-path-read")
						}
					}
					encoded, err := json.Marshal(event)
					if err != nil {
						t.Fatal(err)
					}
					lines[i] = string(encoded)
				}
				text := prefix + strings.Join(lines, "\n") + "\n"
				hits, ok := Transcript(text)
				if !ok || !slices.Equal(b416Details(hits), want) {
					t.Fatalf("Transcript = %v, supported=%v; want %v", b416Details(hits), ok, want)
				}
				hits, ok = HookTranscript([]string{"git", "stash"}, text)
				if !ok || !slices.Equal(b416Details(hits), hookWant) {
					t.Fatalf("HookTranscript = %v, supported=%v; want %v", b416Details(hits), ok, hookWant)
				}
			})
		}
	}
	// An arbitrary prefix must still fail closed through the ordinary scanner.
	hits, ok := Transcript("git stash\n" + string(data))
	if !ok || !slices.Equal(b416Details(hits), []string{"transcript line 1: git-stash"}) {
		t.Fatalf("unrecognized prefix = %v, supported=%v", hits, ok)
	}
}
