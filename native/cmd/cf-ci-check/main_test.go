package main

import (
	"gopkg.in/yaml.v3"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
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

const b1320Workflow = `on:
  push:
    branches: [main, 'ci-*']
    tags: ['v*']
jobs:
  reuse:
    name: reuse
    if: ${{ github.event_name == 'push' && github.ref == 'refs/heads/main' }}
    permissions: {contents: read, actions: read}
    runs-on: ubuntu-latest
    outputs:
      skip: ${{ steps.decide.outputs.skip }}
      run: ${{ steps.decide.outputs.run }}
    steps:
      - uses: actions/checkout@v4
      - name: reuse a green full run of this commit
        id: decide
        env:
          GH_TOKEN: ${{ github.token }}
        run: sh scripts/ci-reuse.sh github

  go-native:
    name: go native (${{ matrix.go }}, shard ${{ matrix.shard }})
    needs: [reuse]
    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}
    runs-on: ubuntu-latest
    strategy:
      fail-fast: false
      matrix:
        go: [stable, '1.22.x']
        shard: &native-shards [1, 2, 3, 4, 5, 6]
    env:
      NATIVE_SHARDS: 6
      TEST_PROCESSES: 3
      TEST_LANE: ${{ matrix.go == 'stable' && 'linux-race' || 'linux-go1.22' }}
      RACE: ${{ matrix.go == 'stable' && '-race' || '' }}
    defaults:
      run:
        working-directory: native
    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version: ${{ matrix.go }}
          cache-dependency-path: native/go.sum

      - name: go test (shard ${{ matrix.shard }} of cmd/code-forge-native)
        env:
          SHARD: ${{ matrix.shard }}
          JOBS: ${{ strategy.job-total }}
          GOFLAGS: -trimpath
        run: |
          [ "$JOBS" -eq $((2 * NATIVE_SHARDS)) ] || { echo "the go-native matrix has $JOBS jobs, NATIVE_SHARDS=$NATIVE_SHARDS needs $((2 * NATIVE_SHARDS)) (2 Go versions)"; exit 1; }
          re=$(CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS")
          echo "RACE='$RACE', shard $SHARD of $NATIVE_SHARDS: $(printf '%s\n' "$re" | tr '|' '\n' | wc -l | tr -d ' ') tests"
          if [ "$TEST_LANE" = linux-race ]; then
            go run ./cmd/cf-testtimes record --lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go run ./cmd/cf-gotest --shards "$TEST_PROCESSES" --json $RACE --count=1 --timeout 30m --run "$re"
          else
            go run ./cmd/cf-testtimes record --lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native
          fi
      # Preserve failure records too; overwrite permits rerunning failed jobs on the same run.
      - uses: actions/upload-artifact@v4
        if: ${{ !cancelled() }}
        with:
          name: test-times-${{ env.TEST_LANE }}-shard-${{ matrix.shard }}
          path: native/test-times.json
          if-no-files-found: error
          overwrite: true

  go-native-macos:
    name: go native (macOS stable, shard ${{ matrix.shard }})
    needs: [reuse]
    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}
    runs-on: macos-latest
    strategy:
      fail-fast: false
      matrix:
        shard: ${{ fromJSON((github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/heads/ci-') || startsWith(github.ref, 'refs/tags/'))) && '[1, 2, 3, 4, 5]' || '[1, 2]') }}
    env:
      TEST_LANE: macos
      TEST_PROCESSES: 2
      MACOS_SHARDS: 5
      MACOS_FULL: ${{ github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/heads/ci-') || startsWith(github.ref, 'refs/tags/')) }}
    defaults:
      run:
        working-directory: native
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: stable
          cache-dependency-path: native/go.sum
      - name: go build (macOS, every native package and the host binary)
        if: matrix.shard == 1
        env:
          GOFLAGS: -trimpath
        run: |
          go build ./...
          go build -o bin-ci/darwin-host/code-forge-native ./cmd/code-forge-native
          bin-ci/darwin-host/code-forge-native version
      - name: go test (macOS shard ${{ matrix.shard }})
        env:
          SHARD: ${{ matrix.shard }}
          JOBS: ${{ strategy.job-total }}
          GOFLAGS: -trimpath
        run: |
          if [ "$MACOS_FULL" = true ]; then want=$MACOS_SHARDS; else want=2; fi
          [ "$JOBS" -eq "$want" ] || { echo "macOS shard matrix has $JOBS jobs, want $want (MACOS_FULL=$MACOS_FULL)"; exit 1; }
          reduced=""; if [ "$MACOS_FULL" != true ]; then reduced=--reduced; fi
          status=0
          for part in race plain; do
            if [ "$part" = plain ] && [ "$MACOS_FULL" != true ]; then continue; fi
            RACE=; if [ "$part" = race ]; then RACE=-race; fi
            export RACE
            re=$(CI_SHARDS_LIST_OUT=test-list.txt CI_SHARDS_RACE_OUT=race-list.txt sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$MACOS_SHARDS" "$part") || { status=1; continue; }
            # Reduced shard 1 adds the journey only if it is outside the race set.
            if [ "$SHARD" -eq 1 ] && [ "$MACOS_FULL" != true ] && ! grep -qx TestB1071Journey race-list.txt; then re="${re:+$re|}^TestB1071Journey$"; fi
            [ -n "$re" ] || continue
            go run ./cmd/cf-testtimes record --lane macos --shard "$SHARD" --of "$MACOS_SHARDS" $reduced --list test-list.txt --race-list race-list.txt --out "test-times-$part.json" -- go run ./cmd/cf-gotest --shards "$TEST_PROCESSES" --json $RACE --count=1 --timeout 30m --run "$re" || status=1
          done
          exit "$status"
      - name: go test (all other macOS packages)
        if: ${{ !cancelled() && env.MACOS_FULL == 'true' && matrix.shard == 5 }}
        env:
          GOFLAGS: -trimpath
        run: |
          unset TEST_LANE RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS
          pkgs=$(go list ./... | grep -v '/cmd/code-forge-native$')
          [ -n "$pkgs" ] || { echo "no packages"; exit 1; }
          go test -count=1 -timeout 30m $pkgs
      # Preserve failure records too; overwrite permits rerunning failed jobs on the same run.
      - uses: actions/upload-artifact@v4
        if: ${{ !cancelled() }}
        with:
          name: test-times-macos-shard-${{ matrix.shard }}
          path: native/test-times-*.json
          if-no-files-found: error
          overwrite: true

  # B1318: verify the existing runs; no extra test execution or listing. Missing artifacts fail.
  test-times:
    runs-on: ubuntu-latest
    needs: [reuse, go-native, go-native-macos]
    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}
    env:
      MACOS_FULL: ${{ github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/heads/ci-') || startsWith(github.ref, 'refs/tags/')) }}
    defaults:
      run:
        working-directory: native
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: stable
          cache: false
      - uses: actions/download-artifact@v4
        with:
          # The merged artifact is exactly test-times, so this does not download it on a rerun.
          pattern: test-times-*-shard-*
          path: native/test-time-records
      - name: Check coverage and merge times
        run: |
          if [ "$MACOS_FULL" = true ]; then macos=5; reduced=""; else macos=2; reduced="--reduced macos"; fi
          go run ./cmd/cf-testtimes check --lane linux-race=6 --lane linux-go1.22=6 --lane "macos=$macos" $reduced --out test-times.tsv test-time-records
      - name: Ten slowest tests per lane
        if: ${{ !cancelled() }}
        run: |
          awk -F '\t' 'NR == 1 { print "| Test | Lane | Seconds | Result |\n| --- | --- | --- | --- |"; next } ++n[$2] <= 10 { printf "| %s | %s | %s | %s |\n", $1, $2, $3, $4 }' test-times.tsv >> "$GITHUB_STEP_SUMMARY"
      - uses: actions/upload-artifact@v4
        if: ${{ !cancelled() }}
        with:
          name: test-times
          path: native/test-times.tsv
          if-no-files-found: error
          overwrite: true
`

func TestB1098GuardAcceptsScopedMacOS(t *testing.T) {
	for _, w := range []string{b1320Workflow, b1320Repo(t)} {
		if code, out := runCheck(t, w); code != 0 || !strings.Contains(out, "five full jobs / two reduced race halves") {
			t.Fatalf("layout refused: %d %s", code, out)
		}
	}
}
func b1320Repo(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func b1320Refusals(t *testing.T, cases []struct{ old, new, want, job string }) {
	t.Helper()
	var before struct{ Jobs map[string]any }
	if err := yaml.Unmarshal([]byte(b1320Workflow), &before); err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		t.Run("case-"+strconv.Itoa(i+1), func(t *testing.T) {
			if !strings.Contains(b1320Workflow, tc.old) {
				t.Fatalf("fixture lacks %q", tc.old)
			}
			changed := strings.Replace(b1320Workflow, tc.old, tc.new, 1)
			var after struct{ Jobs map[string]any }
			if err := yaml.Unmarshal([]byte(changed), &after); err != nil {
				t.Fatal(err)
			}
			for name, j := range before.Jobs {
				if name != tc.job && !reflect.DeepEqual(j, after.Jobs[name]) {
					t.Fatalf("mutation for %q changed job %q", tc.job, name)
				}
			}
			if tc.job != "" && reflect.DeepEqual(before.Jobs[tc.job], after.Jobs[tc.job]) {
				t.Fatalf("mutation did not change job %s", tc.job)
			}
			code, out := runCheck(t, changed)
			if code != 1 || !strings.Contains(out, tc.want) {
				t.Fatalf("wrong refusal for %q: exit=%d want %q: %s", tc.old, code, tc.want, out)
			}
		})
	}
}
func TestB1320GuardRefusesWrongLayout(t *testing.T) {
	if code, out := runCheck(t, b1320Workflow); code != 0 {
		t.Fatalf("five-job/two-race layout rejected: %d %s", code, out)
	}
	const matrix = "go-native-macos: must run five shards on main, ci-* and tags and two race shards on every reduced run"
	const parts = "go-native-macos: test parts must check job count, run both race halves with -race, full plain parts, reduced shard 1 journey and record every part after failure"
	const other = "go-native-macos: other packages must run once on full shard 5 after failure, every package but the native package, no skip list"
	const runner = "extra: runs-on must be exactly ubuntu-latest outside go-native-macos"
	b1320Refusals(t, []struct{ old, new, want, job string }{
		{"'[1, 2, 3, 4, 5]'", "'[1, 2, 3, 4, 5, 6]'", matrix, "go-native-macos"},
		{"'[1, 2, 3, 4, 5]'", "'[1, 2, 3, 4]'", matrix, "go-native-macos"},
		{"|| '[1, 2]'", "|| '[1]'", matrix, "go-native-macos"},
		{"|| '[1, 2]'", "|| '[2, 3]'", matrix, "go-native-macos"},
		{"  go-native-macos:", "  extra:\n    runs-on: macos-14\n  go-native-macos:", runner, "extra"},
		{"  go-native-macos:", "  extra:\n    runs-on: ${{ matrix.os }}\n    strategy:\n      matrix:\n        os: [ubuntu-latest, macos-14]\n  go-native-macos:", runner, "extra"},
		{"  go-native-macos:", "  extra:\n    uses: ./.github/workflows/reusable.yml\n  go-native-macos:", "extra: reusable workflow jobs are not allowed outside go-native-macos", "extra"},
		{"  go-native-macos:", "  extra:\n    runs-on: [macos-14]\n  go-native-macos:", runner, "extra"},
		{"  go-native-macos:", "  extra:\n    runs-on: {group: macos}\n  go-native-macos:", runner, "extra"},
		{"unset TEST_LANE RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS", ":", other, "go-native-macos"},
		{"unset TEST_LANE RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS", "unset RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS", other, "go-native-macos"},
		{"unset TEST_LANE RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS", "unset TEST_LANE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS", other, "go-native-macos"},
		{"for part in race plain; do", "for part in plain; do", parts, "go-native-macos"},
		{"for part in race plain; do", "for part in race plain; do\n            [ \"$SHARD\" -eq 1 ] || continue", parts, "go-native-macos"},
		{"RACE=-race", "RACE=", parts, "go-native-macos"},
		{"--race-list race-list.txt", "--race-list race-list.txt -skip TestX", "go-native-macos must not skip tests (-skip found)", "go-native-macos"},
		{"matrix.shard == 5 }}", "matrix.shard == 1 }}", other, "go-native-macos"},
		{"env.MACOS_FULL == 'true'", "env.MACOS_FULL != 'true'", other, "go-native-macos"},
		{"!cancelled() && env.MACOS_FULL", "success() && env.MACOS_FULL", other, "go-native-macos"},
		{"grep -v '/cmd/code-forge-native$'", "grep -v '/cmd/'", other, "go-native-macos"},
		{"go test -count=1 -timeout 30m $pkgs", "go test -count=1 -timeout 30m $pkgs\n          go test -count=1 -timeout 30m $pkgs", other, "go-native-macos"},
		{"go test -count=1 -timeout 30m $pkgs", "echo lost-other", other, "go-native-macos"},
	})
}
func TestB1098GuardRefusesWrongMacOSScope(t *testing.T) {
	const parts = "go-native-macos: test parts must check job count, run both race halves with -race, full plain parts, reduced shard 1 journey and record every part after failure"
	const required = "go-native-macos: required macos-latest job missing or optional (it must run on every workflow run)"
	b1320Refusals(t, []struct{ old, new, want, job string }{
		{"    tags: ['v*']\n", "", "the workflow must run on pushes to main, ci-* and tags", ""},
		{"branches: [main, 'ci-*']", "branches: [main]", "the workflow must run on pushes to main, ci-* and tags", ""},
		{"    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n    runs-on: macos-latest", "    if: false\n    runs-on: macos-latest", required, "go-native-macos"},
		{"    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n    runs-on: macos-latest", "    runs-on: macos-latest", required, "go-native-macos"},
		{"    runs-on: macos-latest", "    runs-on: macos-latest\n    continue-on-error: true", required, "go-native-macos"},
		{"matrix.shard == 1\n        env:", "false\n        env:", "go-native-macos: build step must build every package and host binary on shard 1", "go-native-macos"},
		{"go build ./...", "echo lost-build", "go-native-macos: build step must build every package and host binary on shard 1", "go-native-macos"},
		{"TestB1071Journey race-list.txt", "TestOther race-list.txt", parts, "go-native-macos"},
		{"[ \"$JOBS\" -eq \"$want\" ]", "true", parts, "go-native-macos"},
		{"      fail-fast: false\n      matrix:\n        shard:", "      fail-fast: true\n      matrix:\n        shard:", "go-native-macos: fail-fast must be false", "go-native-macos"},
		{"-run \"$re\" ./cmd/code-forge-native", "-run \"$re\" -skip TestX ./cmd/code-forge-native", "go-native must not skip tests (-skip found)", "go-native"},
	})
}
func TestB1318GuardRequiresTestTimes(t *testing.T) {
	const check = "test-times must check all three complete lanes and reduced macOS off main/tags"
	b1320Refusals(t, []struct{ old, new, want, job string }{
		{"go run ./cmd/cf-testtimes record", "echo lost-record", "go-native must record its complete selection and test times without optional steps", "go-native"},
		{"path: native/test-times-*.json", "path: native/test-times-race.json", "go-native-macos: must upload race and plain records after failure, missing files an error, overwrite true", "go-native-macos"},
		{"name: test-times-macos-shard-${{ matrix.shard }}", "name: lost-upload", "go-native-macos: must upload both test times records once", "go-native-macos"},
		{"  test-times:", "  renamed-times:", "test-times job must run after failed shards and cannot be missing or optional", "test-times"},
		{"needs: [reuse, go-native, go-native-macos]", "needs: [reuse, go-native]", "test-times must need reuse and both native jobs", "test-times"},
		{"needs: [reuse, go-native, go-native-macos]", "needs: [go-native, go-native-macos]", "test-times must need reuse and both native jobs", "test-times"},
		{"--lane linux-go1.22=6", "", check, "test-times"},
		{"then macos=5;", "then macos=6;", check, "test-times"},
		{"else macos=2;", "else macos=1;", check, "test-times"},
		{"          overwrite: true", "          overwrite: false", "go-native must upload test times even after failure, with missing files an error and overwrite enabled", "go-native"},
		{"pattern: test-times-*-shard-*", "pattern: test-times*", "test-times must download shard artifacts without matching its merged artifact", "test-times"},
		{"    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n    env:", "    if: success()\n    env:", "test-times job must run after failed shards and cannot be missing or optional", "test-times"},
		{"    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n    env:", "    if: ${{ !cancelled() }}\n    env:", "test-times job must run after failed shards and cannot be missing or optional", "test-times"},
	})
}
func TestB1319GuardRequiresMacLane(t *testing.T) {
	b1320Refusals(t, []struct{ old, new, want, job string }{
		{"      TEST_LANE: macos\n", "", "go-native-macos TEST_LANE must be macos", "go-native-macos"},
		{"      TEST_LANE: macos\n", "      TEST_LANE: linux-race\n", "go-native-macos TEST_LANE must be macos", "go-native-macos"},
		{"          JOBS: ${{ strategy.job-total }}\n", "          JOBS: ${{ strategy.job-total }}\n          TEST_LANE: macos\n", "go-native test step overrides TEST_LANE", "go-native"},
		{"      - name: go test (macOS shard ${{ matrix.shard }})\n        env:\n", "      - name: go test (macOS shard ${{ matrix.shard }})\n        env:\n          TEST_LANE: linux-race\n", "go-native-macos test step overrides TEST_LANE", "go-native-macos"},
	})
}

func TestB1321GuardRefusesWrongProcesses(t *testing.T) {
	workflow := b1320Repo(t)
	// Exercise the intended job-scoped configuration even against the old checker.
	var configured map[string]any
	if err := yaml.Unmarshal([]byte(workflow), &configured); err != nil {
		t.Fatal(err)
	}
	delete(configured, "env")
	jobs := configured["jobs"].(map[string]any)
	for name, value := range map[string]int{"go-native": 3, "go-native-macos": 2} {
		jobs[name].(map[string]any)["env"].(map[string]any)["TEST_PROCESSES"] = value
	}
	baseline, err := yaml.Marshal(configured)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := runCheck(t, string(baseline)); code != 0 {
		t.Fatalf("job counts refused: %d %s", code, out)
	}
	for _, tc := range []struct{ name, job, kind, value, want string }{
		{"global", "", "global", "3", "workflow must not define TEST_PROCESSES"},
		{"global empty", "", "global", "", "workflow must not define TEST_PROCESSES"},
		{"linux missing", "go-native", "missing", "", "go-native TEST_PROCESSES must be 3"},
		{"linux wrong", "go-native", "value", "2", "go-native TEST_PROCESSES must be 3"},
		{"mac missing", "go-native-macos", "missing", "", "go-native-macos TEST_PROCESSES must be 2"},
		{"mac wrong", "go-native-macos", "value", "3", "go-native-macos TEST_PROCESSES must be 2"},
		{"linux step", "go-native", "step", "3", "go-native step overrides TEST_PROCESSES"},
		{"mac step", "go-native-macos", "step", "2", "go-native-macos step overrides TEST_PROCESSES"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w map[string]any
			if err := yaml.Unmarshal(baseline, &w); err != nil {
				t.Fatal(err)
			}
			if tc.kind == "global" {
				w["env"] = map[string]any{"TEST_PROCESSES": tc.value}
			} else {
				j := w["jobs"].(map[string]any)[tc.job].(map[string]any)
				env := j["env"].(map[string]any)
				switch tc.kind {
				case "missing":
					delete(env, "TEST_PROCESSES")
				case "value":
					env["TEST_PROCESSES"] = tc.value
				case "step":
					st := j["steps"].([]any)[0].(map[string]any)
					st["env"] = map[string]any{"TEST_PROCESSES": tc.value}
				}
			}
			b, err := yaml.Marshal(w)
			if err != nil {
				t.Fatal(err)
			}
			if code, out := runCheck(t, string(b)); code != 1 || out != "ci-check: "+tc.want+"\n" {
				t.Fatalf("%s: code=%d out=%q want %q", tc.name, code, out, "ci-check: "+tc.want+"\n")
			}
		})
	}
	const command = `go run ./cmd/cf-gotest --shards "$TEST_PROCESSES" --json $RACE --count=1 --timeout 30m --run "$re"`
	for _, job := range []string{"go-native", "go-native-macos"} {
		want := job + " must record its complete selection and test times without optional steps"
		if job == "go-native-macos" {
			want = "go-native-macos: test parts must check job count, run both race halves with -race, full plain parts, reduced shard 1 journey and record every part after failure"
		}
		for _, tc := range []struct{ old, new string }{
			{`--shards "$TEST_PROCESSES"`, `--shards 1`},
			{"--timeout 30m", "--timeout 1m"},
			{"--count=1", "--count=2"},
			{command, `go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`},
			{"go run ./cmd/cf-testtimes record", "echo lost-record"},
		} {
			// Decode the fixture and change exactly one job, leaving the other intact.
			var w map[string]any
			if err := yaml.Unmarshal([]byte(workflow), &w); err != nil {
				t.Fatal(err)
			}
			jobs := w["jobs"].(map[string]any)
			j := jobs[job].(map[string]any)
			changes := 0
			for _, raw := range j["steps"].([]any) {
				st := raw.(map[string]any)
				run, _ := st["run"].(string)
				if strings.Contains(run, tc.old) {
					st["run"] = strings.Replace(run, tc.old, tc.new, 1)
					changes++
				}
			}
			if changes != 1 {
				t.Fatalf("%s changed %d steps for %q", job, changes, tc.old)
			}
			b, err := yaml.Marshal(w)
			if err != nil {
				t.Fatal(err)
			}
			if code, out := runCheck(t, string(b)); code != 1 || !strings.Contains(out, want) {
				t.Fatalf("%s guard (%q): %d want %q: %s", job, tc.old, code, want, out)
			}
		}
	}
}

// B1382: ci-* pushes run the full macOS set, the reuse job runs only on push to main, and every
// other job needs reuse and runs unless reuse found a green full run of the same sha.
func TestB1382GuardRequiresReuseGate(t *testing.T) {
	const matrix = "go-native-macos: must run five shards on main, ci-* and tags and two race shards on every reduced run"
	const reuse = "reuse job must run only on push to main, need nothing, run sh scripts/ci-reuse.sh github once and output skip from that step"
	const gate = "    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n    runs-on: ubuntu-latest\n    strategy:"
	b1320Refusals(t, []struct{ old, new, want, job string }{
		{"(github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/heads/ci-') || startsWith(github.ref, 'refs/tags/'))) && '[1, 2, 3, 4, 5]'",
			"(github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/tags/'))) && '[1, 2, 3, 4, 5]'", matrix, "go-native-macos"},
		{"    if: ${{ github.event_name == 'push' && github.ref == 'refs/heads/main' }}\n", "", reuse, "reuse"},
		{"github.ref == 'refs/heads/main' }}\n    permissions", "startsWith(github.ref, 'refs/heads/') }}\n    permissions", reuse, "reuse"},
		{"        run: sh scripts/ci-reuse.sh github\n", "        run: echo skip=false\n", reuse, "reuse"},
		{"      skip: ${{ steps.decide.outputs.skip }}\n", "", reuse, "reuse"},
		{"      skip: ${{ steps.decide.outputs.skip }}\n", "      skip: 'true'\n", reuse, "reuse"},
		{"        id: decide\n", "        id: other\n", reuse, "reuse"},
		{"  reuse:\n    name: reuse\n", "  renamed:\n    name: reuse\n", reuse, "reuse"},
		{gate, "    if: ${{ needs.reuse.outputs.skip != 'true' }}\n    runs-on: ubuntu-latest\n    strategy:", "go-native test times cannot be optional", "go-native"},
	})
	// A job outside the guarded set that ignores reuse is refused too.
	extra := strings.Replace(b1320Workflow, "  go-native-macos:", "  extra:\n    runs-on: ubuntu-latest\n    steps:\n      - run: true\n  go-native-macos:", 1)
	if code, out := runCheck(t, extra); code != 1 || out != "ci-check: extra: must need reuse and run with if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n" {
		t.Fatalf("ungated job: exit=%d %q", code, out)
	}
	gated := strings.Replace(b1320Workflow, "  go-native-macos:", "  extra:\n    needs: [reuse]\n    if: ${{ !cancelled() && needs.reuse.outputs.skip != 'true' }}\n    runs-on: ubuntu-latest\n    steps:\n      - run: true\n  go-native-macos:", 1)
	if code, out := runCheck(t, gated); code != 0 {
		t.Fatalf("gated job refused: exit=%d %s", code, out)
	}
}
