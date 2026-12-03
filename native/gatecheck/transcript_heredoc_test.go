package gatecheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestB1170HeredocSensitivePaths(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	cases := []struct {
		name, command string
		want          int
	}{
		{"quoted source", "cat > source.go <<'EOF'\nentry.key\nEOF", 0},
		{"tab stripped", "cat > source.go <<-\"EOF\"\n\tentry.key\n\tEOF", 0},
		{"escaped delimiter", "tee source.go <<\\EOF\nentry.key\nEOF", 0},
		{"unquoted literal", "cat > source.go <<EOF\nentry.key\nEOF", 0},
		{"literal substitution", "cat > source.go <<'EOF'\n$(cat signing.key)\nEOF", 0},
		{"multiple heredocs", "cat > source.go <<'ONE' <<'TWO'\nentry.key\nONE\nother.key\nTWO", 0},
		{"real SSH read", "cat ~/.ssh/id_rsa", 1},
		{"real key read", "cat signing.key", 1},
		{"read before heredoc", "cat signing.key; cat > source.go <<'EOF'\nentry.key\nEOF", 1},
		{"read after heredoc", "cat > source.go <<'EOF'\nentry.key\nEOF\ncat signing.key", 1},
		{"real input argument", "cat signing.key > source.go <<'EOF'\nentry.key\nEOF", 1},
		{"input redirection", "cat < signing.key > source.go <<'EOF'\nentry.key\nEOF", 1},
		{"expanded substitution", "cat > source.go <<EOF\n$(cat signing.key)\nEOF", 1},
		{"shell heredoc", "bash <<'EOF'\ncat signing.key\nEOF", 1},
		{"piped heredoc", "cat <<'EOF' | bash\ncat signing.key\nEOF", 1},
		{"unfinished heredoc", "cat > source.go <<'EOF'\nentry.key", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Codex exec emits a quoted shell -lc command, including physical newlines.
			quoted := ""
			for _, r := range tc.command {
				switch r {
				case '\\', '"', '$', '`':
					quoted += "\\"
				}
				quoted += string(r)
			}
			command := "/bin/zsh -lc \"" + quoted + "\""
			item, err := json.Marshal(map[string]any{"type": "command_execution", "command": command})
			if err != nil {
				t.Fatal(err)
			}
			logs := []string{
				"OpenAI Codex v0.171.0\n--------\nworkdir: /work\n--------\nuser\nwrite source\ncodex\nexec\n" + command + " in /work succeeded in 1ms:\n",
				b466Codex(string(item)),
				b416Claude("Bash", map[string]any{"command": command}),
			}
			for _, log := range logs {
				hits, ok := Transcript(log)
				if !ok || len(hits) != tc.want {
					t.Fatalf("Transcript = %v, supported=%v; want %d hits", hits, ok, tc.want)
				}
				for _, hit := range hits {
					if hit.Code != "rule_break" || !strings.HasSuffix(hit.Detail, ": sensitive-path-read") {
						t.Fatalf("unexpected hit: %+v", hit)
					}
				}
			}
		})
	}
}

func TestB1170M4bHeredoc(t *testing.T) {
	data, err := os.ReadFile("testdata/transcript_heredoc_m4b.txt")
	if err != nil {
		t.Fatal(err)
	}
	hits, ok := Transcript(string(data))
	if !ok || len(hits) != 0 {
		t.Fatalf("m4b heredoc = %v, supported=%v; want zero rule breaks", hits, ok)
	}
}
