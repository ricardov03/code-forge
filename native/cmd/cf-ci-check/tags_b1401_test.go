package main

import (
	"path"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// B1401: a release pushes main and the v* tag on one commit. A tag trigger would start the
// whole suite a second time, so the guard refuses it and any condition left over from it.
func TestB1401GuardRefusesTagTriggers(t *testing.T) {
	const branches = "    branches: [main, 'ci-*']\n"
	const trigger = "ci-check: the workflow must not run on tag pushes (on.push has tags or tags-ignore): a release push of main and its tag would run the suite twice for one commit\n"
	const matrix = "ci-check: go-native-macos: must run five shards on main and ci-* and two race shards on every reduced run\n"
	const full = "ci-check: go-native-macos: needs MACOS_SHARDS=5, MACOS_FULL on main and ci-* and race per part\n"
	const times = "ci-check: test-times needs the same MACOS_FULL expression\n"
	const ci = "startsWith(github.ref, 'refs/heads/ci-')"
	const tags = ci + " || startsWith(github.ref, 'refs/tags/')"
	if code, out := runCheck(t, b1320Workflow); code != 0 {
		t.Fatalf("workflow without a tag trigger refused: exit=%d %s", code, out)
	}
	// The fixture names the ci- prefix three times: the macOS matrix, its MACOS_FULL and test-times' MACOS_FULL.
	parts := strings.Split(b1320Workflow, ci)
	if len(parts) != 4 {
		t.Fatalf("fixture has %d ci- conditions, want 3", len(parts)-1)
	}
	leftover := func(place int) string {
		changed := parts[0]
		for i, part := range parts[1:] {
			if i == place {
				changed += tags + part
			} else {
				changed += ci + part
			}
		}
		return changed
	}
	add := func(line string) string { return strings.Replace(b1320Workflow, branches, branches+line, 1) }
	for _, tc := range []struct{ name, workflow, want string }{
		{"tags", add("    tags: ['v*']\n"), trigger},
		{"empty tags", add("    tags:\n"), trigger},
		{"tags-ignore", add("    tags-ignore: ['x*']\n"), trigger},
		{"empty tags-ignore", add("    tags-ignore:\n"), trigger},
		{"matrix condition", leftover(0), matrix},
		{"macOS MACOS_FULL", leftover(1), full},
		{"test-times MACOS_FULL", leftover(2), times},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.workflow == b1320Workflow {
				t.Fatal("case did not change the fixture")
			}
			if code, out := runCheck(t, tc.workflow); code != 1 || out != tc.want {
				t.Fatalf("exit=%d output %q, want exit=1 %q", code, out, tc.want)
			}
		})
	}
}

// b1401Runs applies GitHub's push trigger filters to one pushed ref.
func b1401Runs(t *testing.T, push map[string]any, ref string) bool {
	t.Helper()
	matches := func(key, name string) bool {
		list, _ := push[key].([]any)
		for _, p := range list {
			pattern, _ := p.(string)
			ok, err := path.Match(pattern, name)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				return true
			}
		}
		return false
	}
	has := func(key string) bool { _, ok := push[key]; return ok }
	filtered := has("branches") || has("branches-ignore") || has("tags") || has("tags-ignore")
	if tag, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
		return !filtered || matches("tags", tag) || has("tags-ignore") && !matches("tags-ignore", tag)
	}
	branch := strings.TrimPrefix(ref, "refs/heads/")
	return !filtered || matches("branches", branch) || has("branches-ignore") && !matches("branches-ignore", branch)
}

func TestB1401ReleasePushStartsOneRun(t *testing.T) {
	var w struct {
		On map[string]any `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(b1320Repo(t)), &w); err != nil {
		t.Fatal(err)
	}
	push, ok := w.On["push"].(map[string]any)
	if !ok {
		t.Fatalf("on.push is %T, want a mapping", w.On["push"])
	}
	for _, tc := range []struct {
		name string
		refs []string
		want int
	}{
		{"release push", []string{"refs/heads/main", "refs/tags/v1.6.0"}, 1},
		{"main", []string{"refs/heads/main"}, 1},
		{"ci branch", []string{"refs/heads/ci-b1401"}, 1},
		{"feature branch", []string{"refs/heads/feature"}, 0},
	} {
		runs := 0
		for _, ref := range tc.refs {
			if b1401Runs(t, push, ref) {
				runs++
			}
		}
		if runs != tc.want {
			t.Errorf("%s: %d CI runs, want %d", tc.name, runs, tc.want)
		}
	}
	for _, event := range []string{"pull_request", "workflow_dispatch"} {
		if _, ok := w.On[event]; !ok {
			t.Errorf("trigger %s is missing", event)
		}
	}
}
