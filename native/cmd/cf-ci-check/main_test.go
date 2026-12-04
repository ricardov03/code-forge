package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/testexec"
)

// TestMain runs the real command when the test re-executes itself, so the tests check what
// cf-ci-check does (exit code and message) on a given workflow file.
func TestMain(m *testing.M) {
	if os.Getenv("CF_CI_CHECK_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runCheck(t *testing.T, workflow string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ci.yml")
	if err := os.WriteFile(path, []byte(workflow), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := testexec.Slow(t, os.Args[0], path)
	cmd.Env = append(os.Environ(), "CF_CI_CHECK_MAIN=1")
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), string(out)
	} else if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

const b1098Full = "github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/tags/'))"

// b1098Workflow is the B1098 layout: one macOS job (build + shard 1, race) on every run; the
// six-shard matrix and the other-packages job on pushes to main and tags.
var b1098Workflow = `on:
  push:
    branches: [main, 'ci-*']
    tags: ['v*']
  workflow_dispatch:
  pull_request:
jobs:
  go-native:
    runs-on: ubuntu-latest
    strategy:
      matrix:
        go: [stable, '1.22.x']
        shard: [1, 2, 3, 4, 5, 6]
    env:
      NATIVE_SHARDS: 6
  go-native-macos:
    runs-on: macos-latest
    strategy:
      fail-fast: false
      matrix:
        shard: ${{ fromJSON((` + b1098Full + `) && '[1, 2, 3, 4, 5, 6]' || '[1]') }}
    env:
      NATIVE_SHARDS: 6
      MACOS_FULL: ${{ ` + b1098Full + ` }}
      RACE: ${{ matrix.shard == 1 && '-race' || '' }}
    steps:
      - uses: actions/checkout@v4
      - name: build
        if: matrix.shard == 1
        run: |
          go build ./...
      - name: test
        env:
          SHARD: ${{ matrix.shard }}
          JOBS: ${{ strategy.job-total }}
        run: |
          if [ "$MACOS_FULL" = true ]; then want=$NATIVE_SHARDS; else want=1; fi
          [ "$JOBS" -eq "$want" ] || exit 1
          re=$(sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS")
          go test $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native
  go-other-macos:
    runs-on: macos-latest
    if: ` + b1098Full + `
    steps:
      - uses: actions/checkout@v4
      - name: test
        run: |
          pkgs=$(go list ./... | grep -v '/cmd/code-forge-native$')
          go test -count=1 -timeout 30m $pkgs
`

// B1098: the guard accepts the scoped macOS layout (shard 1 on every run, the full set on main
// and tags) and the repository's own workflow.
func TestB1098GuardAcceptsScopedMacOS(t *testing.T) {
	if code, out := runCheck(t, b1098Workflow); code != 0 || !strings.Contains(out, "shard 1 (race) on every run") {
		t.Fatalf("scoped layout: exit %d\n%s", code, out)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if code, out := runCheck(t, string(data)); code != 0 {
		t.Fatalf("repository ci.yml: exit %d\n%s", code, out)
	}
}

// B1098: every way to drop shard 1 from a run, run the full set off main/tags, lose the tag
// trigger, skip tests or make a job optional is refused.
func TestB1098GuardRefusesWrongMacOSScope(t *testing.T) {
	for _, tc := range []struct{ name, old, new, want string }{
		{"six shards on every run", "${{ fromJSON((" + b1098Full + ") && '[1, 2, 3, 4, 5, 6]' || '[1]') }}", "[1, 2, 3, 4, 5, 6]", "shard 1 on every run"},
		{"shard 1 not on every run", "${{ fromJSON((" + b1098Full + ") && '[1, 2, 3, 4, 5, 6]' || '[1]') }}", "${{ fromJSON((" + b1098Full + ") && '[1, 2, 3, 4, 5, 6]' || '[]') }}", "shard 1 on every run"},
		{"five shards on main", "'[1, 2, 3, 4, 5, 6]'", "'[1, 2, 3, 4, 5]'", "six shards on main and tags"},
		{"shard job gated", "  go-native-macos:\n    runs-on: macos-latest\n", "  go-native-macos:\n    runs-on: macos-latest\n    if: " + b1098Full + "\n", "every workflow run"},
		{"shard job optional", "  go-native-macos:\n    runs-on: macos-latest\n", "  go-native-macos:\n    runs-on: macos-latest\n    continue-on-error: true\n", "every workflow run"},
		{"other packages on every run", "    if: " + b1098Full + "\n    steps:", "    steps:", "not on main and tags"},
		{"other packages always", "    if: " + b1098Full + "\n    steps:", "    if: always()\n    steps:", "not on main and tags"},
		{"no tag trigger", "    tags: ['v*']\n", "", "main, ci-* and tags"},
		{"no ci-* trigger", "branches: [main, 'ci-*']", "branches: [main]", "main, ci-* and tags"},
		{"skip list", `-run "$re" ./cmd/code-forge-native`, `-run "$re" -skip TestB1 ./cmd/code-forge-native`, "complete selection"},
		{"other skip list", "go test -count=1 -timeout 30m $pkgs", "go test -count=1 -timeout 30m -skip TestX $pkgs", "no skip list"},
		{"race off", "RACE: ${{ matrix.shard == 1 && '-race' || '' }}", "RACE: ''", "race on exactly shard 1"},
		{"no build", "      - name: build\n        if: matrix.shard == 1\n        run: |\n          go build ./...\n", "", "must build"},
		{"build skipped", "        if: matrix.shard == 1\n        run: |\n          go build", "        if: false\n        run: |\n          go build", "build step"},
		{"no job count check", `[ "$JOBS" -eq "$want" ] || exit 1`, "true", "job count"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(b1098Workflow, tc.old) {
				t.Fatalf("fixture lacks %q", tc.old)
			}
			code, out := runCheck(t, strings.Replace(b1098Workflow, tc.old, tc.new, 1))
			if code != 1 || !strings.Contains(out, tc.want) {
				t.Fatalf("exit %d, want 1 with %q:\n%s", code, tc.want, out)
			}
		})
	}
}
