package gatecheck

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestB1168CodexExecTextCommandsOnly(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	data, err := os.ReadFile("testdata/transcript_b1168.txt")
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	line := strings.Count(log, "\n") + 2
	prompt := strings.SplitN(log, "\ncodex\n", 2)[0] + "\n"
	cases := []struct {
		name, text string
		want       []string
	}{
		{"m4b prompt and output", log, nil},
		{"without lane prefix", strings.TrimPrefix(log, "lane worktree: /work/m4b\n"), nil},
		{"first action is exec", prompt + "exec\n/bin/zsh -lc 'git stash' in /work/m4b\n succeeded in 1ms:\n", []string{"transcript line " + strconv.Itoa(strings.Count(prompt, "\n")+2) + ": git-stash"}},
		{"executed stash", log + "exec\n/bin/zsh -lc 'git stash' in /work/m4b\n succeeded in 1ms:\nSaved working directory\n", []string{"transcript line " + strconv.Itoa(line) + ": git-stash"}},
		{"multiline command", log + "exec\n/bin/zsh -lc 'git status\ngit stash' in /work/m4b\n exited 1 in 1ms:\n", []string{"transcript line " + strconv.Itoa(line) + ": git-stash"}},
		{"quoted in is not metadata", log + "exec\n/bin/zsh -lc 'echo words in /tmp\ngit stash' in /work/m4b\n exited 1 in 1ms:\n", []string{"transcript line " + strconv.Itoa(line) + ": git-stash"}},
		{"interrupted command", log + "exec\n/bin/zsh -lc 'git stash' in /work/m4b", []string{"transcript line " + strconv.Itoa(line) + ": git-stash"}},
		{"unfinished wrapper", log + "exec\n/bin/zsh -lc 'git stash", []string{"transcript line " + strconv.Itoa(line) + ": git-stash"}},
		{"sensitive command path", log + "exec\n/bin/zsh -lc 'cat signing.key' in /work/m4b\n succeeded in 0ms:\n", []string{"transcript line " + strconv.Itoa(line) + ": sensitive-path-read"}},
		{"JSONL output unchanged", b466Codex(`{"type":"command_execution","command":"git status","aggregated_output":"git stash"}`), nil},
		{"Claude output unchanged", b416User("git stash") + "\n" + b416Claude("Bash", map[string]any{"command": "git stash"}), []string{"transcript line 2: git-stash"}},
		{"plain text unchanged", "git stash\n", []string{"transcript line 1: git-stash"}},
		{"incomplete banner stays plain", "OpenAI Codex v0.171.0\ngit stash\n", []string{"transcript line 2: git-stash"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := Transcript(tc.text)
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Fatalf("Transcript = %v, supported=%v; want %v", b416Details(hits), ok, tc.want)
			}
		})
	}
	// Hook checks share the same command-record selection as the forbidden rules.
	hits, ok := HookTranscript([]string{"git", "stash"}, log)
	if !ok || len(hits) != 0 {
		t.Fatalf("prompt/output hook hits = %v, supported=%v; want none", hits, ok)
	}
	hits, ok = HookTranscript([]string{"git", "stash"}, log+"exec\n/bin/zsh -lc 'git stash' in /work/m4b\n")
	want := []string{"transcript line " + strconv.Itoa(line) + ": code-forge-on-block-end-hook"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Fatalf("executed hook hits = %v, supported=%v; want %v", hits, ok, want)
	}
}
