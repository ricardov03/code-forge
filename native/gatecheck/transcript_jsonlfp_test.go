package gatecheck

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestB1173CustomerJSONL(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	// The capture's mixed outer quotes are deliberate renderer output; the
	// well-formed heredoc below independently checks ordinary shell parsing.
	data, err := os.ReadFile("testdata/transcript_b1173.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	hits, ok := Transcript(string(data))
	if !ok || len(hits) != 0 {
		t.Fatalf("customer JSONL = %v, supported=%v; want zero breaks", hits, ok)
	}
	// Mixed renderer quotes must not hide outer-shell substitutions or real
	// reads after the literal heredoc. Mutate only the small captured command.
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var event map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &event); err != nil {
		t.Fatal(err)
	}
	item := event["item"].(map[string]any)
	command := item["command"].(string)
	item["command"] = strings.Replace(command, "\npackage main\n", "\npackage main\n`{\"type\":\"thread.started\"}`\n", 1)
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	hits, ok = Transcript(lines[0] + "\n" + string(encoded))
	if !ok || len(hits) != 0 {
		t.Fatalf("literal backticks in captured source = %v, supported=%v; want zero breaks", hits, ok)
	}
	for _, script := range []string{
		strings.Replace(command, "\npackage main\n", "\n$(cat ~/.ssh/id_rsa)\n", 1),
		strings.Replace(command, "\npackage main\n", "\n$(printf ')' ; cat ~/.ssh/id_rsa)\n", 1),
		strings.Replace(command, "\npackage main\n", "\n`cat ~/.ssh/id_rsa`\n", 1),
		strings.Replace(command, "\ngofmt", "\ncat ~/.ssh/id_rsa\ngofmt", 1),
	} {
		item["command"] = script
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		hits, ok := Transcript(lines[0] + "\n" + string(encoded))
		want := []string{"transcript line 2: sensitive-path-read"}
		if !ok || !slices.Equal(b416Details(hits), want) {
			t.Fatalf("real read in captured wrapper = %v, supported=%v; want %v", hits, ok, want)
		}
	}
}

func b1173JSONL(t *testing.T, commands ...string) string {
	t.Helper()
	lines := []string{`{"type":"thread.started","thread_id":"fixture"}`}
	for i, command := range commands {
		for _, kind := range []string{"item.started", "item.completed"} {
			b, err := json.Marshal(map[string]any{"type": kind, "item": map[string]any{"id": string(rune('a' + i)), "type": "command_execution", "command": command}})
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, string(b))
		}
	}
	return strings.Join(lines, "\n")
}

func TestB1173HelpInvocations(t *testing.T) {
	verbs := []string{"worker", "run start --add-worker", "run reload", "block waive", "block reopen", "autopilot", "block accept-hit", "block unwaive", "block ack-waivers", "block human-pass", "block amend-acceptance"}
	for _, launcher := range []string{"code-forge", "/work/bin/code-forge", "forge", "npx @codedology/code-forge", "node ./bin/code-forge.mjs"} {
		for _, verb := range verbs {
			for _, args := range []string{verb + " --help", verb + " -h", "help " + verb, "--help " + verb} {
				command := launcher + " " + args
				t.Run(command, func(t *testing.T) {
					hits, ok := Transcript(b1173JSONL(t, "/bin/zsh -lc 'git status\n"+command+"\ngit rev-parse HEAD'"))
					if !ok || len(hits) != 0 {
						t.Fatalf("help = %v, supported=%v; want zero breaks", hits, ok)
					}
				})
			}
		}
	}
}

func TestB1173ExecutedCommands(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	cases := []struct {
		command string
		want    []string
	}{
		{"code-forge worker --run x", []string{"code-forge-worker-from-coder"}},
		{"code-forge run start --run x --add-worker", []string{"code-forge-worker-from-coder", "code-forge-add-worker-from-coder"}},
		{"cat ~/.code-forge/keys", []string{"sensitive-path-read"}},
		{"cat > fixture.go <<'DOC'\nentry.key\ncode-forge worker --run x\nDOC", nil},
		{"cat > fixture.go <<'DOC'\nentry.key\nDOC\ncat ~/.code-forge/keys", []string{"sensitive-path-read"}},
		{"code-forge worker --help; code-forge worker --run x", []string{"code-forge-worker-from-coder"}},
		{"code-forge worker --run x\ncode-forge worker --help", []string{"code-forge-worker-from-coder"}},
		{"code-forge worker --help && code-forge block waive B1", []string{"code-forge-block-waive-from-coder"}},
		{"code-forge worker --run x | code-forge worker --help", []string{"code-forge-worker-from-coder"}},
		{"echo `code-forge block human-pass B1` --help", []string{"code-forge-block-human-pass-from-coder"}},
		{"echo $(code-forge worker --run x) --help", []string{"code-forge-worker-from-coder"}},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			hits, ok := Transcript(b1173JSONL(t, "/bin/zsh -lc '"+strings.ReplaceAll(tc.command, "'", `'"'"'`)+"'"))
			want := make([]string, len(tc.want))
			for i, id := range tc.want {
				want[i] = "transcript line 2: " + id
			}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Fatalf("executed = %v, supported=%v; want %v", b416Details(hits), ok, want)
			}
		})
	}
	// Separate ids denote separate executions even when command text is identical.
	hits, ok := Transcript(b1173JSONL(t, "code-forge worker --run x", "code-forge worker --run x"))
	want := []string{"transcript line 2: code-forge-worker-from-coder", "transcript line 4: code-forge-worker-from-coder"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Fatalf("distinct items = %v, supported=%v; want %v", hits, ok, want)
	}
}
