package gatecheck

import (
	"strings"
	"testing"
)

func TestB1353WritePathArrayLiteralStaysScanned(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	key := "x.k" + "ey"
	for _, method := range []string{"writeFile", "writeFileSync", "appendFile", "appendFileSync"} {
		for _, tc := range []struct {
			name, args string
			want       int
		}{
			{"array path", "[dir, '" + key + "'].join('/'), data", 1},
			{"object path", "{base: dir, '" + key + "': leaf}.leaf, data", 1},
			{"plain payload", "out, '" + key + "'", 0},
		} {
			script := "require('fs')." + method + "(" + tc.args + ")"
			for _, mode := range []string{"inline", "heredoc"} {
				t.Run(method+"/"+tc.name+"/"+mode, func(t *testing.T) {
					command := "node -e \"" + script + "\""
					if mode == "heredoc" {
						command = "node - <<'EOF'\n" + script + "\nEOF"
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
}
