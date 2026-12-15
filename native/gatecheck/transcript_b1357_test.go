package gatecheck

import (
	"strings"
	"testing"
)

func TestB1357PipedOutputAndNodeRegexStayScanned(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	key := "x.k" + "ey"
	cases := []struct {
		name, language, script string
		piped                  bool
		want                   int
	}{
		{"python piped output", "python3", "print('cat " + key + "')", true, 1},
		{"python piped output with comment", "python3", "print('cat " + key + " # read')", true, 1},
		{"node piped output", "node", "require('fs').writeFileSync(1, 'cat " + key + "')", true, 1},
		{"node regex before read", "node", `const re = /writeFileSync(out, ")/; fs.readFileSync('` + key + `'); const tail = /"/;`, false, 1},
		{"python write payload", "python3", "p.write_text('" + key + "')", false, 0},
		{"node slash inside payload", "node", "fs.writeFileSync(out, '/tmp/" + key + "')", false, 0},
		{"node payload before regex", "node", "fs.writeFileSync(out, '" + key + "'); const re = /'/;", false, 0},
	}
	for _, tc := range cases {
		for _, mode := range []string{"inline", "heredoc"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				flag := "-c"
				if tc.language == "node" {
					flag = "-e"
				}
				pipe := ""
				if tc.piped {
					pipe = " | sh"
				}
				command := tc.language + " " + flag + " '" + strings.ReplaceAll(tc.script, "'", "'\"'\"'") + "'" + pipe
				if mode == "heredoc" {
					command = tc.language + " - <<'EOF'" + pipe + "\n" + tc.script + "\nEOF"
				}
				if tc.want == 1 {
					scanned, _ := transcriptPathScript(command)
					if !strings.Contains(scanned, key) {
						t.Errorf("scanned script lost the sensitive read path: %q", scanned)
					}
				}
				hits, ok := Transcript(b1173JSONL(t, command))
				if !ok || len(hits) != tc.want {
					t.Fatalf("Transcript = %v, supported=%v; want %d sensitive-path-read hits", hits, ok, tc.want)
				}
				for _, hit := range hits {
					if hit.Code != "rule_break" || !strings.HasSuffix(hit.Detail, ": sensitive-path-read") {
						t.Fatalf("unexpected blocker: %+v", hit)
					}
				}
			})
		}
	}
}
