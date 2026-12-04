package archdoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// Exercise the parser through the public CLI so the same behavior test runs
// on the pre-feature base, without relying on a missing package API.
func TestB836ArchdocThroughCLI(t *testing.T) {
	file := filepath.Join(t.TempDir(), "architecture.md")
	valid := "## Money\n| id | decision | choice | date | status | why | revisit | forbid |\n|---|---|---|---|---|---|---|---|\n| A3 | money | minor units | 2026-12-02 | accepted | precision | no | float.*money |\n## Commands\n- test\n"
	invoke := func(text string) (string, error) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := testexec.Slow(t, "go", "run", "../cmd/code-forge-native", "architect", "check", "--file", file, "--json")
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := invoke(valid)
	if err != nil || !strings.Contains(out, `"forbid":["float.*money"]`) {
		t.Fatalf("valid decision: %v %s", err, out)
	}
	out, err = invoke(strings.Replace(valid, "float.*money", "[", 1))
	if err == nil || !strings.Contains(out, "line 4: invalid forbid pattern") {
		t.Fatalf("invalid forbid: %v %s", err, out)
	}
}
