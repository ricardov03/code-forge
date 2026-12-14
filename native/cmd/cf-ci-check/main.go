// cf-ci-check validates the required Darwin test matrix without running CI.
//
// B1030 made macOS Go CI required with no skip list. B1098 scopes it by ref: every run (ci-*
// pushes, pull requests, manual runs) has exactly one macOS native job, the build plus shard 1
// (race on); pushes to main and tags run Ubuntu's full six-shard matrix plus every other
// package on macOS.
package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// fullRuns is the one condition under which the full macOS set runs: a push to main or a tag.
const fullRuns = "github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/tags/'))"

type step struct {
	Uses     string            `yaml:"uses"`
	With     map[string]string `yaml:"with"`
	Run      string            `yaml:"run"`
	If       any               `yaml:"if"`
	Continue bool              `yaml:"continue-on-error"`
	Env      map[string]string `yaml:"env"`
}

type job struct {
	RunsOn   string `yaml:"runs-on"`
	If       string `yaml:"if"`
	Continue bool   `yaml:"continue-on-error"`
	Strategy struct {
		Matrix map[string]any `yaml:"matrix"`
	} `yaml:"strategy"`
	Needs []string          `yaml:"needs"`
	Env   map[string]string `yaml:"env"`
	Steps []step            `yaml:"steps"`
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
				Tags     []string `yaml:"tags"`
			} `yaml:"push"`
		} `yaml:"on"`
		Jobs map[string]job `yaml:"jobs"`
	}
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fail := func(message string) { fmt.Fprintln(os.Stderr, "ci-check: "+message); os.Exit(1) }
	expr := func(s string) string { return "${{ " + s + " }}" }
	push := workflow.On.Push
	if !contains(push.Branches, "main") || !contains(push.Branches, "ci-*") || len(push.Tags) == 0 {
		fail("the workflow must run on pushes to main, ci-* and tags")
	}
	ubuntu, uok := workflow.Jobs["go-native"]
	mac, mok := workflow.Jobs["go-native-macos"]
	if !uok || !mok || mac.RunsOn != "macos-latest" || mac.If != "" || mac.Continue {
		fail("required macos-latest native job missing or optional (it must run on every workflow run)")
	}
	if mac.Env["TEST_LANE"] != "macos" {
		fail("go-native-macos TEST_LANE must be macos")
	}
	for _, name := range []string{"go-native", "go-native-macos"} {
		for _, s := range workflow.Jobs[name].Steps {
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
	// Shard 1 on every run; Ubuntu's six shards, with no exclusions, on main and tags only.
	if len(mac.Strategy.Matrix) != 1 || mac.Strategy.Matrix["shard"] != expr("fromJSON(("+fullRuns+") && '[1, 2, 3, 4, 5, 6]' || '[1]')") {
		fail("macOS must run shard 1 on every run and Ubuntu's six shards on main and tags, with no exclusions or skip list")
	}
	if mac.Env["RACE"] != expr("matrix.shard == 1 && '-race' || ''") || mac.Env["NATIVE_SHARDS"] != ubuntu.Env["NATIVE_SHARDS"] || mac.Env["MACOS_FULL"] != expr(fullRuns) {
		fail("macOS needs race on exactly shard 1, the same shard count and MACOS_FULL on main and tags")
	}
	script, built := "", false
	for _, s := range mac.Steps {
		script += s.Run + "\n"
		if strings.Contains(s.Run, "go build") {
			if (s.If != nil && s.If != "matrix.shard == 1") || s.Continue {
				fail("the macOS build step must run on shard 1 and cannot be optional")
			}
			built = true
		}
		if strings.Contains(s.Run, "ci-shards.sh regex") || strings.Contains(s.Run, "go test") {
			if s.If != nil || s.Continue {
				fail("macOS test steps cannot be skipped or optional")
			}
			shard := s.Env["SHARD"]
			if shard == "" {
				shard = mac.Env["SHARD"]
			}
			if shard != "${{ matrix.shard }}" {
				fail("macOS SHARD must come from matrix.shard")
			}
			for _, key := range []string{"RACE", "NATIVE_SHARDS", "MACOS_FULL"} {
				if _, exists := s.Env[key]; exists {
					fail("macOS test step overrides " + key)
				}
			}
		}
	}
	if !built {
		fail("the macOS shard-1 job must build the native packages")
	}
	if !strings.Contains(script, `if [ "$MACOS_FULL" = true ]; then want=$NATIVE_SHARDS; else want=1; fi`) || !strings.Contains(script, `[ "$JOBS" -eq "$want" ]`) {
		fail("macOS must check its job count against MACOS_FULL")
	}
	if !strings.Contains(script, `CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS"`) || !strings.Contains(script, `go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`) || strings.Contains(script, "-skip") || strings.Contains(script, "grep -v") {
		fail("macOS must run the shared splitter's complete selection")
	}
	if !strings.Contains(script, `if [ "$SHARD" -eq 1 ] && [ "$MACOS_FULL" != true ]; then re="$re|^TestB1071Journey$"; fi`) {
		fail("macOS must include TestB1071Journey in reduced shard 1 only")
	}
	for _, item := range []struct {
		name         string
		job          job
		lane, record string
	}{
		{"go-native", ubuntu, "${{ env.TEST_LANE }}", `go run ./cmd/cf-testtimes record --lane "$TEST_LANE" --shard "$SHARD" --of "$NATIVE_SHARDS" --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`},
		{"go-native-macos", mac, "macos", `go run ./cmd/cf-testtimes record --lane macos --shard "$SHARD" --of "$NATIVE_SHARDS" $reduced --list test-list.txt --out test-times.json -- go test -json $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`},
	} {
		if item.job.If != "" || item.job.Continue {
			fail(item.name + " test times cannot be optional")
		}
		recorded, uploaded := false, false
		for _, st := range item.job.Steps {
			if strings.Contains(st.Run, "cf-testtimes record") {
				if st.If != nil || st.Continue || !strings.Contains(st.Run, item.record) || !strings.Contains(st.Run, `CI_SHARDS_LIST_OUT=test-list.txt sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS"`) {
					fail(item.name + " must record its complete selection and test times without optional steps")
				}
				if item.name == "go-native-macos" && !strings.Contains(st.Run, `reduced=""; if [ "$MACOS_FULL" != true ]; then reduced=--reduced; fi`) {
					fail("macOS test times must mark reduced records")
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
	if ubuntu.Env["TEST_LANE"] != expr("matrix.go == 'stable' && 'linux-race' || 'linux-go1.22'") {
		fail("Ubuntu test times need distinct linux-race and linux-go1.22 lanes")
	}
	times, tok := workflow.Jobs["test-times"]
	if !tok || times.RunsOn != "ubuntu-latest" || times.If != expr("!cancelled()") || times.Continue {
		fail("test-times job must run after failed shards and cannot be missing or optional")
	}
	if len(times.Needs) != 2 || !contains(times.Needs, "go-native") || !contains(times.Needs, "go-native-macos") {
		fail("test-times must need both native jobs")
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
			if st.If != nil || !strings.Contains(st.Run, `if [ "$MACOS_FULL" = true ]; then macos=6; reduced=""; else macos=1; reduced="--reduced macos"; fi`) || !strings.Contains(st.Run, `go run ./cmd/cf-testtimes check --lane linux-race=6 --lane linux-go1.22=6 --lane "macos=$macos" $reduced --out test-times.tsv test-time-records`) {
				fail("test-times must check all three complete lanes and reduced macOS off main/tags")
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
	other, ok := workflow.Jobs["go-other-macos"]
	if !ok || other.RunsOn != "macos-latest" || (other.If != fullRuns && other.If != expr(fullRuns)) || other.Continue {
		fail("required macOS other-packages job missing, optional or not on main and tags")
	}
	otherScript := ""
	for _, s := range other.Steps {
		if s.Run != "" && (s.If != nil || s.Continue) {
			fail("macOS other-packages steps cannot be skipped or optional")
		}
		otherScript += s.Run + "\n"
	}
	if !strings.Contains(otherScript, `go list ./... | grep -v '/cmd/code-forge-native$'`) || !strings.Contains(otherScript, "go test -count=1 -timeout 30m $pkgs") || strings.Contains(otherScript, "-skip") {
		fail("macOS other-packages must test every package but cmd/code-forge-native, with no skip list")
	}
	fmt.Println("ci-check: macOS build + shard 1 (race) on every run; six shards and other packages on main and tags; all run locally before land (B1278); no skips")
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
