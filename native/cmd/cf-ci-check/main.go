// cf-ci-check validates the required Darwin test matrix without running CI.
package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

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
		Jobs map[string]struct {
			RunsOn   string `yaml:"runs-on"`
			If       string `yaml:"if"`
			Continue bool   `yaml:"continue-on-error"`
			Strategy struct {
				Matrix map[string]any `yaml:"matrix"`
			} `yaml:"strategy"`
			Env   map[string]string `yaml:"env"`
			Steps []struct {
				Run      string            `yaml:"run"`
				If       any               `yaml:"if"`
				Continue bool              `yaml:"continue-on-error"`
				Env      map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ubuntu, uok := workflow.Jobs["go-native"]
	mac, mok := workflow.Jobs["go-native-macos"]
	fail := func(message string) { fmt.Fprintln(os.Stderr, "ci-check: "+message); os.Exit(1) }
	if !uok || !mok || mac.RunsOn != "macos-latest" || mac.If != "" || mac.Continue {
		fail("required macos-latest native job missing or optional")
	}
	if !reflect.DeepEqual(ubuntu.Strategy.Matrix["shard"], mac.Strategy.Matrix["shard"]) || len(mac.Strategy.Matrix) != 1 || !reflect.DeepEqual(mac.Strategy.Matrix["shard"], []any{1, 2, 3, 4, 5, 6}) {
		fail("macOS must use Ubuntu's six shards with no exclusions or skip list")
	}
	if mac.Env["RACE"] != "${{ matrix.shard == 1 && '-race' || '' }}" || mac.Env["NATIVE_SHARDS"] != ubuntu.Env["NATIVE_SHARDS"] {
		fail("macOS needs race on exactly shard 1 and the same shard count")
	}
	script := ""
	for _, step := range mac.Steps {
		script += step.Run + "\n"
		if strings.Contains(step.Run, "ci-shards.sh regex") || strings.Contains(step.Run, "go test") {
			if step.If != nil || step.Continue {
				fail("macOS test steps cannot be skipped or optional")
			}
			shard := step.Env["SHARD"]
			if shard == "" {
				shard = mac.Env["SHARD"]
			}
			if shard != "${{ matrix.shard }}" {
				fail("macOS SHARD must come from matrix.shard")
			}
			for _, key := range []string{"RACE", "NATIVE_SHARDS"} {
				if _, exists := step.Env[key]; exists {
					fail("macOS test step overrides " + key)
				}
			}
		}
	}
	if !strings.Contains(script, `sh ../scripts/ci-shards.sh regex $((SHARD - 1)) "$NATIVE_SHARDS"`) || !strings.Contains(script, `go test $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native`) || strings.Contains(script, "-skip") || strings.Contains(script, "grep -v") {
		fail("macOS must run the shared splitter's complete selection")
	}
	other, ok := workflow.Jobs["go-other-macos"]
	if !ok || other.RunsOn != "macos-latest" || other.If != "" || other.Continue {
		fail("required macOS other-packages job missing or optional")
	}
	fmt.Println("ci-check: required macOS six-shard matrix matches Ubuntu; race only shard 1; no skips")
}
