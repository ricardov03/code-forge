package gatecheck

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestB1178ZshPythonHeredoc(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	data, err := os.ReadFile("testdata/transcript_b1178.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	hits, ok := Transcript(string(data))
	if !ok || len(hits) != 0 {
		t.Fatalf("customer Python heredoc = %v, supported=%v; want zero breaks", hits, ok)
	}
	for _, script := range []string{
		"python3 - <<'PY'\nline = 'source text'\nif '.env' in line: print(line)\nPY",
		"python3 - <<'PY'\nfrom pathlib import Path\nPath('brief.txt').write_text('Keep .env and ~/.code-forge/keys reads forbidden.')\nPY",
	} {
		hits, ok := Transcript(b1173JSONL(t, "/bin/zsh -lc \""+script+"\""))
		if !ok || len(hits) != 0 {
			t.Fatalf("Python data = %v, supported=%v; want zero breaks", hits, ok)
		}
	}
}

func TestB1178ZshPythonRealReads(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	cases := []struct{ name, script string }{
		{"after heredoc", "python3 - <<'PY'\ns = 'data'.replace('old', 'new')\nPY\ncat .env"},
		{"before heredoc", "cat .env\npython3 - <<'PY'\nprint('data')\nPY"},
		{"keys", "cat ~/.code-forge/keys"},
		{"Python read", "python3 - <<'PY'\nopen('.env').read()\nPY"},
		{"Python Path read", "python3 - <<'PY'\nfrom pathlib import Path\nPath('.env').read_text().replace('old', 'new')\nPY"},
		{"Python spaced path", "python3 - <<'PY'\nopen('my folder/.env').read()\nPY"},
		{"Python spaced key path", "python3 - <<'PY'\nopen('/home/tester/.code-forge/keys/my key').read()\nPY"},
		{"replacement expression", "python3 - <<'PY'\n'data'.replace('old', open('.env').read())\nPY"},
		{"interpolated replacement", "python3 - <<'PY'\n'data'.replace('old', f\"{open('.env').read()}\")\nPY"},
		{"replacement spelling in data", "python3 - <<'PY'\ns = \".replace('old', 'new')\"\nopen('.env').read()\nPY"},
		{"shell substitution", "python3 - <<PY\nprint('$(cat .env)'.replace('old', 'new'))\nPY"},
		{"unfinished heredoc", "python3 - <<'PY'\ns = 'data'.replace('old', '.env')"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Same shell quoting as the captured records, including escaped quotes.
			quoted := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(tc.script)
			hits, ok := Transcript(b1173JSONL(t, "/bin/zsh -lc \""+quoted+"\""))
			want := []string{"transcript line 2: sensitive-path-read"}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Fatalf("real read = %v, supported=%v; want %v", hits, ok, want)
			}
		})
	}
	// Insert real reads into the captured command, preserving its escaped source.
	data, err := os.ReadFile("testdata/transcript_b1178.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var event map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &event); err != nil {
		t.Fatal(err)
	}
	item := event["item"].(map[string]any)
	command := item["command"].(string)
	for _, read := range []string{"cat .env", "cat ~/.code-forge/keys"} {
		item["command"] = strings.Replace(command, "\nGOMAXPROCS=4 gofmt", "\n"+read+"\nGOMAXPROCS=4 gofmt", 1)
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		hits, ok := Transcript(lines[0] + "\n" + string(encoded))
		want := []string{"transcript line 2: sensitive-path-read"}
		if !ok || !slices.Equal(b416Details(hits), want) {
			t.Fatalf("captured command plus %s = %v, supported=%v; want %v", read, hits, ok, want)
		}
	}
}
