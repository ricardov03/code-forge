// cf-ci-check validates the required Darwin test matrix without running CI.
//
// B1321: Linux race uses 3 processes; macOS uses 2; Go 1.22 is unchanged.
// B1320: main uses five macOS jobs; reduced runs use two race halves.
// B1382: ci-* pushes run the five full jobs too; a push to main reuses a green full ci-* run of
// the same sha through the reuse job, and every other job runs only when reuse found none.
// B1401: tag pushes start no run; a release push of main and its tag runs the suite once.
package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// fullRuns is the one condition under which the full macOS set runs: a push to main or a ci-*
// branch.
const fullRuns = "github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/heads/ci-'))"

// reuseOnly is the reuse job's condition (B1382): only a push to main may reuse a run.
const reuseOnly = "github.event_name == 'push' && github.ref == 'refs/heads/main'"

// unlessReused is every other job's condition: it runs, also when reuse is skipped or failed,
// unless reuse found a green full run of the same sha.
const unlessReused = "!cancelled() && needs.reuse.outputs.skip != 'true'"

type step struct {
	Uses     string            `yaml:"uses"`
	With     map[string]string `yaml:"with"`
	Run      string            `yaml:"run"`
	ID       string            `yaml:"id"`
	If       any               `yaml:"if"`
	Continue bool              `yaml:"continue-on-error"`
	Env      map[string]string `yaml:"env"`
}

type job struct {
	RunsOn   any       `yaml:"runs-on"`
	Uses     yaml.Node `yaml:"uses"`
	If       string    `yaml:"if"`
	Continue bool      `yaml:"continue-on-error"`
	Strategy struct {
		Matrix   map[string]any `yaml:"matrix"`
		FailFast *bool          `yaml:"fail-fast"`
	} `yaml:"strategy"`
	Needs   []string          `yaml:"needs"`
	Env     map[string]string `yaml:"env"`
	Steps   []step            `yaml:"steps"`
	Outputs map[string]string `yaml:"outputs"`
}

func main() {
	path := "../.github/workflows/ci.yml"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var workflow struct {
		On struct {
			Push struct {
				Branches []string `yaml:"branches"`
				// Rest keeps every other key, so an empty or null tags filter is still seen.
				Rest map[string]any `yaml:",inline"`
			} `yaml:"push"`
		} `yaml:"on"`
		Env  map[string]string `yaml:"env"`
		Jobs map[string]job    `yaml:"jobs"`
	}
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fail := func(message string) { fmt.Fprintln(os.Stderr, "ci-check: "+message); os.Exit(1) }
	if _, defined := workflow.Env["TEST_PROCESSES"]; defined {
		fail("workflow must not define TEST_PROCESSES")
	}
	expr := func(s string) string { return "${{ " + s + " }}" }
	push := workflow.On.Push
	if !contains(push.Branches, "main") || !contains(push.Branches, "ci-*") {
		fail("the workflow must run on pushes to main and ci-*")
	}
	for _, key := range []string{"tags", "tags-ignore"} {
		if _, ok := push.Rest[key]; ok {
			fail("the workflow must not run on tag pushes (on.push has tags or tags-ignore): a release push of main and its tag would run the suite twice for one commit")
		}
	}
	ubuntu, uok := workflow.Jobs["go-native"]
	mac, mok := workflow.Jobs["go-native-macos"]
	if !uok || !mok || mac.RunsOn != "macos-latest" || mac.If != expr(unlessReused) || mac.Continue {
		fail("go-native-macos: required macos-latest job missing or optional (it must run on every workflow run)")
	}
	if mac.Env["TEST_LANE"] != "macos" {
		fail("go-native-macos TEST_LANE must be macos")
	}
	for _, name := range []string{"go-native", "go-native-macos"} {
		want := "3"
		if name == "go-native-macos" {
			want = "2"
		}
		if workflow.Jobs[name].Env["TEST_PROCESSES"] != want {
			fail(name + " TEST_PROCESSES must be " + want)
		}
		for _, s := range workflow.Jobs[name].Steps {
			if _, ok := s.Env["TEST_PROCESSES"]; ok {
				fail(name + " step overrides TEST_PROCESSES")
			}
			if strings.Contains(s.Run, "ci-shards.sh regex") || strings.Contains(s.Run, "go test") || strings.Contains(s.Run, "cf-testtimes record") {
				if _, exists := s.Env["TEST_LANE"]; exists {
					fail(name + " test step overrides TEST_LANE")
				}
			}
			if strings.Contains(s.Run, "-skip") {
				fail(name + " must not skip tests (-skip found)")
			}
		}
	}
	if !reflect.DeepEqual(ubuntu.Strategy.Matrix["shard"], []any{1, 2, 3, 4, 5, 6}) {
		fail("Ubuntu's native matrix must list shards 1..6")
	}
	for name, j := range workflow.Jobs {
		if name == "go-native-macos" {
			continue
		}
		if j.Uses.Kind != 0 {
			fail(name + ": reusable workflow jobs are not allowed outside go-native-macos")
		}
		if runner, ok := j.RunsOn.(string); !ok || runner != "ubuntu-latest" {
			fail(name + ": runs-on must be exactly ubuntu-latest outside go-native-macos")
		}
	}
	if len(mac.Strategy.Matrix) != 1 || mac.Strategy.Matrix["shard"] != expr("fromJSON(("+fullRuns+") && '[1, 2, 3, 4, 5]' || '[1, 2]')") {
		fail("go-native-macos: must run five shards on main and ci-* and two race shards on every reduced run")
	}
	if mac.Strategy.FailFast == nil || *mac.Strategy.FailFast {
		fail("go-native-macos: fail-fast must be false")
	}
	if mac.Env["MACOS_SHARDS"] != "5" || mac.Env["MACOS_FULL"] != expr(fullRuns) || mac.Env["RACE"] != "" {
		fail("go-native-macos: needs MACOS_SHARDS=5, MACOS_FULL on main and ci-* and race per part")
	}
	built, tested, other := 0, 0, 0
	for _, st := range mac.Steps {
		if st.Continue {
			fail("go-native-macos: steps cannot be optional")
		}
		for _, key := range []string{"RACE", "MACOS_SHARDS", "MACOS_FULL"} {
			if _, ok := st.Env[key]; ok {
				fail("go-native-macos: step overrides " + key)
			}
		}
		switch {
		case strings.Contains(st.Run, "go build"):
			built++
			if st.If != "matrix.shard == 1" || strings.TrimSpace(st.Run) != macBuild {
				fail("go-native-macos: build step must build every package and host binary on shard 1")
			}
		case strings.Contains(st.Run, "ci-shards.sh regex") || strings.Contains(st.Run, "cf-testtimes record"):
			tested++
			shard := st.Env["SHARD"]
			if shard == "" {
				shard = mac.Env["SHARD"]
			}
			if st.If != nil || shard != "${{ matrix.shard }}" || st.Env["JOBS"] != "${{ strategy.job-total }}" || strings.TrimSpace(st.Run) != macParts {
				fail("go-native-macos: test parts must check job count, run both race halves with -race, full plain parts, reduced shard 1 journey and record every part after failure")
			}
		case strings.Contains(st.Run, "go test") || strings.Contains(st.Run, "go list"):
			other++
			if st.If != expr("!cancelled() && env.MACOS_FULL == 'true' && matrix.shard == 5") || strings.TrimSpace(st.Run) != macOther {
				fail("go-native-macos: other packages must run once on full shard 5 after failure, every package but the native package, no skip list")
			}
		}
	}
	if built != 1 {
		fail("go-native-macos: must build once on shard 1")
	}
	if tested != 1 {
		fail("go-native-macos: must run and record race and plain test parts once")
	}
	if other != 1 {
		fail("go-native-macos: other packages step missing or run twice")
	}
	for _, item := range []struct {
		name         string
		job          job
		lane, record string
	}{
		{"go-native", ubuntu, "${{ env.TEST_LANE }}", linuxRecord},
	} {
		if item.job.If != expr(unlessReused) || item.job.Continue {
			fail(item.name + " test times cannot be optional")
		}
		recorded, uploaded := false, false
		for _, st := range item.job.Steps {
			if strings.Contains(st.Run, "cf-testtimes record") {
				if st.If != nil || st.Continue || !strings.HasSuffix(strings.TrimSpace(st.Run), item.record) || !strings.Contains(st.Run, `CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS"`) {
					fail(item.name + " must record its complete selection and test times without optional steps")
				}
				recorded = true
			}
			if st.Uses == "actions/upload-artifact@v4" && st.With["name"] == "test-times-"+item.lane+"-shard-${{ matrix.shard }}" {
				if st.If != expr("!cancelled()") || st.Continue || st.With["path"] != "native/test-times.json" || st.With["if-no-files-found"] != "error" || st.With["overwrite"] != "true" {
					fail(item.name + " must upload test times even after failure, with missing files an error and overwrite enabled")
				}
				uploaded = true
			}
		}
		if !recorded {
			fail(item.name + " must record test times")
		}
		if !uploaded {
			fail(item.name + " must upload test times")
		}
	}
	uploaded := 0
	for _, st := range mac.Steps {
		if st.Uses == "actions/upload-artifact@v4" && st.With["name"] == "test-times-macos-shard-${{ matrix.shard }}" {
			uploaded++
			if st.If != expr("!cancelled()") || st.Continue || st.With["path"] != "native/test-times-*.json" || st.With["if-no-files-found"] != "error" || st.With["overwrite"] != "true" {
				fail("go-native-macos: must upload race and plain records after failure, missing files an error, overwrite true")
			}
		}
	}
	if uploaded != 1 {
		fail("go-native-macos: must upload both test times records once")
	}
	if ubuntu.Env["TEST_LANE"] != expr("matrix.go == 'stable' && 'linux-race' || 'linux-go1.22'") {
		fail("Ubuntu test times need distinct linux-race and linux-go1.22 lanes")
	}
	times, tok := workflow.Jobs["test-times"]
	if !tok || times.RunsOn != "ubuntu-latest" || times.If != expr(unlessReused) || times.Continue {
		fail("test-times job must run after failed shards and cannot be missing or optional")
	}
	if len(times.Needs) != 3 || !contains(times.Needs, "reuse") || !contains(times.Needs, "go-native") || !contains(times.Needs, "go-native-macos") {
		fail("test-times must need reuse and both native jobs")
	}
	if times.Env["MACOS_FULL"] != expr(fullRuns) {
		fail("test-times needs the same MACOS_FULL expression")
	}
	checked, downloaded, setup, merged, summary := false, false, false, false, false
	for _, st := range times.Steps {
		if st.Continue || (st.If != nil && st.If != expr("!cancelled()")) {
			fail("test-times steps cannot be optional")
		}
		if st.Uses == "actions/setup-go@v5" {
			setup = st.With["go-version"] == "stable" && st.With["cache"] == "false"
		}
		if st.Uses == "actions/download-artifact@v4" {
			downloaded = st.If == nil && st.With["pattern"] == "test-times-*-shard-*" && st.With["path"] == "native/test-time-records"
		}
		if strings.Contains(st.Run, "cf-testtimes check") {
			if st.If != nil || !strings.Contains(st.Run, `if [ "$MACOS_FULL" = true ]; then macos=5; reduced=""; else macos=2; reduced="--reduced macos"; fi`) || !strings.Contains(st.Run, `go run ./cmd/cf-testtimes check --lane linux-race=6 --lane linux-go1.22=6 --lane "macos=$macos" $reduced --out test-times.tsv test-time-records`) {
				fail("test-times must check all three complete lanes and reduced macOS off main and ci-*")
			}
			checked = true
		}
		if st.Uses == "actions/upload-artifact@v4" && st.With["name"] == "test-times" {
			merged = st.If == expr("!cancelled()") && st.With["path"] == "native/test-times.tsv" && st.With["if-no-files-found"] == "error" && st.With["overwrite"] == "true"
		}
		if strings.Contains(st.Run, "GITHUB_STEP_SUMMARY") && strings.Contains(st.Run, "++n[$2] <= 10") {
			summary = true
		}
	}
	if !checked {
		fail("test-times must check all three lanes")
	}
	if !downloaded {
		fail("test-times must download shard artifacts without matching its merged artifact")
	}
	if !setup {
		fail("test-times needs stable Go with cache false")
	}
	if !merged || !summary {
		fail("test-times must upload its merged TSV and summarize ten slowest per lane")
	}
	reuse, rok := workflow.Jobs["reuse"]
	decides, skipFrom := 0, ""
	for _, st := range reuse.Steps {
		if strings.TrimSpace(st.Run) == "sh scripts/ci-reuse.sh github" {
			decides++
			skipFrom = expr("steps." + st.ID + ".outputs.skip")
		}
	}
	if !rok || reuse.If != expr(reuseOnly) || len(reuse.Needs) != 0 || decides != 1 || reuse.Outputs["skip"] != skipFrom || skipFrom == expr("steps..outputs.skip") {
		fail("reuse job must run only on push to main, need nothing, run sh scripts/ci-reuse.sh github once and output skip from that step")
	}
	for name, j := range workflow.Jobs {
		if name != "reuse" && (!contains(j.Needs, "reuse") || j.If != expr(unlessReused)) {
			fail(name + ": must need reuse and run with if: " + expr(unlessReused))
		}
	}
	fmt.Println("ci-check: go-native-macos five full jobs / two reduced race halves; build and journey on shard 1; other packages on full shard 5; no skips")
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// These shell contracts keep arbitrary filters and early exits from weakening coverage.
const macBuild = `go build ./...
go build -o bin-ci/darwin-host/code-forge-native ./cmd/code-forge-native
bin-ci/darwin-host/code-forge-native version`
const macParts = `if [ "$MACOS_FULL" = true ]; then want=$MACOS_SHARDS; else want=2; fi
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
exit "$status"`
const macOther = `unset TEST_LANE RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS
pkgs=$(go list ./... | grep -v '/cmd/code-forge-native$')
[ -n "$pkgs" ] || { echo "no packages"; exit 1; }
go test -count=1 -timeout 30m $pkgs`

const linuxRecord = `if [ "$TEST_LANE" = linux-race ]; then
  go run ./cmd/cf-testtimes record --lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go run ./cmd/cf-gotest --shards "$TEST_PROCESSES" --json $RACE --count=1 --timeout 30m --run "$re"
else
  go run ./cmd/cf-testtimes record --lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native
fi`
