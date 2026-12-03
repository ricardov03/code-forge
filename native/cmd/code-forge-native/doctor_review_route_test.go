package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1157DoctorEffectiveReviewRoute(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, provider := range []string{"anthropic", "openai"} {
		t.Run(provider, func(t *testing.T) {
			e := b523Setup(t, "doc")
			cfg, _ := b504Config(t, fmt.Sprintf(`provider: anthropic
levels:
  L0: {model: claude-facts}
  L1: {model: claude-coder}
  L2: {provider: openai, model: unused-coder-l2}
  L3: {model: claude-s2}
review:
  allow_open_book_codex: true
  adaptive: {enabled: false}
  routes:
    - {min_lines: 0, level: L2, provider: %s, model: selected-reviewer}
`, provider))
			codex := filepath.Join(e.bin, "codex")
			script := `#!/bin/sh
{ echo '=== codex'; printf '%s\n' "$@"; } >> "$FAKE_LOG"
prev=''
for arg in "$@"; do
 if [ "$prev" = '-o' ]; then printf 'pong\n' > "$arg"; fi
 prev="$arg"
done
cat >/dev/null
printf '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}\n'
`
			if err := os.WriteFile(codex, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			c := e.ctx(cfg, "ok")
			c.bins["codex"] = codex
			rows, ok := doctorPingRoles(c, nil)
			if !ok {
				t.Fatal("ping planning refused")
			}
			found := 0
			for _, row := range rows {
				if row.id == "ping.reviewer" {
					found++
					if row.status != "OK" || row.label != "ping reviewer ("+provider+"/selected-reviewer)" {
						t.Fatalf("reviewer row: %+v", row)
					}
				}
			}
			if found != 1 {
				t.Fatalf("reviewer rows = %d, want 1", found)
			}
			isolation, ok := doctorProbeIsolation(c)
			if !ok || len(isolation) != 1 || isolation[0].status == "FAIL" {
				t.Fatalf("isolation: %+v ok=%v", isolation, ok)
			}
			log := e.argv(t)
			if strings.Contains(log, "unused-coder-l2") {
				t.Fatalf("probed unrouted coder: %s", log)
			}
			wantCodex := 0
			if provider == "openai" {
				wantCodex = 2
			}
			if got := strings.Count(log, "=== codex"); got != wantCodex {
				t.Fatalf("codex probes = %d, want %d: %s", got, wantCodex, log)
			}
			if got := strings.Count(log, "\nselected-reviewer\n"); got != 2 {
				t.Fatalf("routed reviewer calls = %d, want ping + isolation: %s", got, log)
			}
			original, _ := doctorProbeLevel(cfg, "L2")
			if original["model"] != "unused-coder-l2" {
				t.Fatal("doctor mutated config")
			}
		})
	}
}
