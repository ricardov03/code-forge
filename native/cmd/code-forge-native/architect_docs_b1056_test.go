package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1056ApplyRegistersLiveDocsGate(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\n")
	writeHomeFile(t, repo, "docs/architecture.md", `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | stack | yes |
## Commands
- test: vendor/bin/pest
`)
	original := `{"mcpServers":{"other":{"command":"other-tool","args":[]}}}`
	writeHomeFile(t, repo, ".mcp.json", original)
	code, out, e := runCaptured(t, "architect", "apply", "--dry-run", "--json")
	if code != 0 || !strings.Contains(out, "docs-laravel-boost") {
		t.Fatalf("preview %d %s %s", code, out, e)
	}
	b, err := os.ReadFile(filepath.Join(repo, ".mcp.json"))
	if err != nil || string(b) != original {
		t.Fatal("dry-run wrote registration", err)
	}
	code, out, e = runCaptured(t, "architect", "apply")
	if code != 0 {
		t.Fatalf("apply %d %s %s", code, out, e)
	}
	b, err = os.ReadFile(filepath.Join(repo, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err = json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Servers) != 2 || cfg.Servers["other"].Command != "other-tool" || cfg.Servers["laravel-boost"].Command != "php" || strings.Join(cfg.Servers["laravel-boost"].Args, " ") != "artisan boost:mcp" {
		t.Fatalf("registration %s", b)
	}
	before := string(b)
	code, out, e = runCaptured(t, "architect", "apply")
	if code != 0 {
		t.Fatalf("again %d %s %s", code, out, e)
	}
	b, err = os.ReadFile(filepath.Join(repo, ".mcp.json"))
	if err != nil || string(b) != before {
		t.Fatal("registration not idempotent", err)
	}
	configBytes, err := os.ReadFile(filepath.Join(repo, ".code-forge.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(configBytes), "name: docs-laravel-boost") != 1 || !strings.Contains(string(configBytes), "docs-check") {
		t.Fatalf("gate %s", configBytes)
	}
	acceptance, err := os.ReadFile(filepath.Join(repo, ".code-forge/foundations/b1.acc.yml"))
	if err != nil || strings.Count(string(acceptance), "docs-laravel-boost passes:") != 1 {
		t.Fatalf("acceptance %v %s", err, acceptance)
	}
}

func TestB1056LiveDocsFakeGate(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\n")
	writeHomeFile(t, repo, "docs/architecture.md", `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | stack | yes |
## Commands
- test: vendor/bin/pest
`)
	code, out, e := runCaptured(t, "architect", "apply")
	if code != 0 {
		t.Fatalf("apply %d %s %s", code, out, e)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	php := filepath.Join(bin, "php")
	fake := `#!/bin/sh
[ "$*" = 'artisan boost:mcp' ] || exit 4
while IFS= read -r line; do
 case "$line" in
  *'"method":"initialize"'*) printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}}}}' ;;
  *'"method":"tools/list"'*) printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"search-docs"}]}}' ;;
  *'"method":"tools/call"'*) printf '%s\n' '{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"Use the current API."}]}}' ;;
 esac
done
`
	if err := os.WriteFile(php, []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out, e = runCaptured(t, "architect", "docs-check", "--timeout-ms", "1000", "--json")
	if code != 0 || !strings.Contains(out, `"ok":true`) || !strings.Contains(out, "laravel-boost") {
		t.Fatalf("answering fake %d %s %s", code, out, e)
	}
	errorFake := strings.Replace(fake, `{"content":[{"type":"text","text":"Use the current API."}]}`, `{"isError":true,"content":[{"type":"text","text":"failure"}]}`, 1)
	if errorFake == fake {
		t.Fatal("fake error response was not installed")
	}
	if err := os.WriteFile(php, []byte(errorFake), 0700); err != nil {
		t.Fatal(err)
	}
	code, out, e = runCaptured(t, "architect", "docs-check", "--timeout-ms", "1000")
	if code != 1 || !strings.Contains(e, "docs MCP laravel-boost did not answer: documentation tool failed") {
		t.Fatalf("tool failure %d %s %s", code, out, e)
	}
	if err := os.WriteFile(php, []byte("#!/bin/sh\nwhile IFS= read -r line; do :; done\n"), 0700); err != nil {
		t.Fatal(err)
	}
	code, out, e = runCaptured(t, "architect", "docs-check", "--timeout-ms", "50", "--json")
	if code != 1 || !strings.Contains(out, `"ok":false`) || !strings.Contains(e, "docs MCP laravel-boost did not answer") {
		t.Fatalf("non-answering fake %d %s %s", code, out, e)
	}
}
