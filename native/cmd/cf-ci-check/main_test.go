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

// b1318LegacyWorkflow is the pre-B1318 layout without native test-time recording.
var b1318LegacyWorkflow = `on:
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
		{"macOS skip list", `--lane macos --shard "$SHARD" --of "$NATIVE_SHARDS" $reduced --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`, `--lane macos --shard "$SHARD" --of "$NATIVE_SHARDS" $reduced --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" -skip TestB1 ./cmd/code-forge-native`, "go-native-macos must not skip tests (-skip found)"},
		{"Ubuntu skip list", `--lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`, `--lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" -skip TestB1 ./cmd/code-forge-native`, "go-native must not skip tests (-skip found)"},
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

func TestB1318GuardRequiresTestTimes(t *testing.T) {
	// The pre-B1318 fixture has no timing evidence. Keep this assertion red on the base.
	legacy := b1318LegacyWorkflow
	if code, out := runCheck(t, legacy); code == 0 {
		t.Fatalf("guard accepted native jobs without test times: exit=%d %s", code, out)
	}
	for _, tc := range []struct{ old, new, want string }{
		{"go run ./cmd/cf-testtimes record", "echo removed-record", "record"},
		{b1318Upload("${{ env.TEST_LANE }}"), "", "upload"},
		{b1318Upload("macos"), "", "upload"},
		{"  test-times:", "  renamed-times:", "test-times job"},
		{"needs: [go-native, go-native-macos]", "needs: [go-native]", "need both"},
		{"    if: ${{ !cancelled() }}\n    env:", "    if: success()\n    env:", "after failed shards"},
		{"  test-times:\n    runs-on: ubuntu-latest", "  test-times:\n    continue-on-error: true\n    runs-on: ubuntu-latest", "optional"},
		{"--lane linux-go1.22=6", "", "all three"},
		{"--lane \"macos=$macos\"", "--lane macos=1", "all three"},
		{"[ \"$MACOS_FULL\" != true ]; then re=", "[ true ]; then re=", "reduced shard 1"},
		{"          overwrite: true", "          overwrite: false", "overwrite"},
		{"pattern: test-times-*-shard-*", "pattern: test-times*", "download"},
		{"      - run: |\n          if [ \"$MACOS_FULL\" = true ]; then macos", "      - if: success()\n        run: |\n          if [ \"$MACOS_FULL\" = true ]; then macos", "optional"},
	} {
		if !strings.Contains(b1098Workflow, tc.old) {
			t.Fatalf("fixture missing %q", tc.old)
		}
		code, out := runCheck(t, strings.Replace(b1098Workflow, tc.old, tc.new, 1))
		if code == 0 || !strings.Contains(out, tc.want) {
			t.Fatalf("mutation %q: exit=%d want %s: %s", tc.old, code, tc.want, out)
		}
	}
}

// b1098Workflow extends the scoped B1098 layout with B1318 test-time recording and uploads.
var b1098Workflow = func() string {
	s := strings.Replace(b1318LegacyWorkflow, "      MACOS_FULL:", "      TEST_LANE: macos\n      MACOS_FULL:", 1)
	s = strings.Replace(s, "      NATIVE_SHARDS: 6", "      NATIVE_SHARDS: 6\n      TEST_LANE: ${{ matrix.go == 'stable' && 'linux-race' || 'linux-go1.22' }}", 1)
	linux := `    steps:
      - name: test
        run: |
          re=$(CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS")
          go run ./cmd/cf-testtimes record --lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native
` + b1318Upload("${{ env.TEST_LANE }}")
	s = strings.Replace(s, "  go-native-macos:", linux+"  go-native-macos:", 1)
	s = strings.Replace(s, `re=$(sh ../scripts/ci-shards.sh regex`, `re=$(CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex`, 1)
	s = strings.Replace(s, `          go test $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`, `          if [ "$SHARD" -eq 1 ] && [ "$MACOS_FULL" != true ]; then re="$re|^TestB1071Journey$"; fi
          reduced=""; if [ "$MACOS_FULL" != true ]; then reduced=--reduced; fi
          go run ./cmd/cf-testtimes record --lane macos --shard "$SHARD" --of "$NATIVE_SHARDS" $reduced --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native
`+b1318Upload("macos"), 1)
	return s + `  test-times:
    runs-on: ubuntu-latest
    needs: [go-native, go-native-macos]
    if: ${{ !cancelled() }}
    env:
      MACOS_FULL: ${{ ` + b1098Full + ` }}
    steps:
      - uses: actions/setup-go@v5
        with:
          go-version: stable
          cache: false
      - uses: actions/download-artifact@v4
        with:
          pattern: test-times-*-shard-*
          path: native/test-time-records
      - run: |
          if [ "$MACOS_FULL" = true ]; then macos=6; reduced=""; else macos=1; reduced="--reduced macos"; fi
          go run ./cmd/cf-testtimes check --lane linux-race=6 --lane linux-go1.22=6 --lane "macos=$macos" $reduced --out test-times.tsv test-time-records
      - run: awk '++n[$2] <= 10' test-times.tsv >> "$GITHUB_STEP_SUMMARY"
      - uses: actions/upload-artifact@v4
        if: ${{ !cancelled() }}
        with:
          name: test-times
          path: native/test-times.tsv
          if-no-files-found: error
          overwrite: true
`
}()

func b1318Upload(lane string) string {
	return `      - uses: actions/upload-artifact@v4
        if: ${{ !cancelled() }}
        with:
          name: test-times-` + lane + `-shard-${{ matrix.shard }}
          path: native/test-times.json
          if-no-files-found: error
          overwrite: true
`
}

func TestB1319GuardRequiresMacLane(t *testing.T) {
	// Supply a valid new-layout fixture even on the base, then change only the lane policy.
	workflow := b1098Workflow
	if !strings.Contains(workflow, "      TEST_LANE: macos\n") {
		workflow = strings.Replace(workflow, "      MACOS_FULL:", "      TEST_LANE: macos\n      MACOS_FULL:", 1)
	}
	for _, tc := range []struct{ name, old, new, job string }{
		{"missing", "      TEST_LANE: macos\n", "", "go-native-macos"},
		{"wrong", "      TEST_LANE: macos\n", "      TEST_LANE: linux-race\n", "go-native-macos"},
		{"empty", "      TEST_LANE: macos\n", "      TEST_LANE: ''\n", "go-native-macos"},
		{"linux override", "      - name: test\n        run:", "      - name: test\n        env:\n          TEST_LANE: linux-go1.22\n        run:", "go-native"},
		{"mac override", "          JOBS: ${{ strategy.job-total }}\n", "          JOBS: ${{ strategy.job-total }}\n          TEST_LANE: macos\n", "go-native-macos"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(workflow, tc.old) {
				t.Fatalf("fixture lacks %q", tc.old)
			}
			code, out := runCheck(t, strings.Replace(workflow, tc.old, tc.new, 1))
			if code == 0 || !strings.Contains(out, tc.job) || !strings.Contains(out, "TEST_LANE") {
				t.Fatalf("lane policy accepted: exit=%d want %s TEST_LANE: %s", code, tc.job, out)
			}
		})
	}
}
