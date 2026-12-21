package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

// B1388: a changed testdata or test-only embedded file selects only the
// owning package's tests plus packages whose tests name its path; a file
// embedded by non-test code still selects the package and its importers.
func TestB1388TestdataStaysInOwningPackage(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "native")
	files := map[string]string{
		"go.mod":                        "module example.invalid/b1388\n\ngo 1.22\n",
		"review/engine.go":              "package review\nimport \"embed\"\n//go:embed lenses/*.md\nvar Lens embed.FS\nfunc Engine() int { return 1 }\n",
		"review/engine_test.go":         "package review\nimport (\"testing\"; _ \"embed\")\n//go:embed fixtures/t.json\nvar testOnly string\nfunc TestReviewEngine(t *testing.T) {}\nfunc TestReviewGolden(t *testing.T) {}\n",
		"review/testdata/x_golden.json": "{}\n",
		"review/lenses/a.md":            "lens\n",
		"review/fixtures/t.json":        "{}\n",
		"worker/worker.go":              "package worker\nimport \"example.invalid/b1388/review\"\nfunc Run() int { return review.Engine() }\n",
		"worker/worker_test.go":         "package worker\nimport \"testing\"\nfunc TestWorkerRun(t *testing.T) {}\nfunc TestWorkerOther(t *testing.T) {}\n",
		"session/session.go":            "package session\nimport \"example.invalid/b1388/review\"\nfunc Open() int { return review.Engine() }\n",
		"audit/audit.go":                "package audit\n",
		"audit/audit_test.go":           "package audit\nimport (\"path/filepath\"; \"testing\")\nfunc TestAuditDir(t *testing.T) { _ = filepath.Join(\"../review/testdata\", \"x_golden.json\") }\n",
		"shared/testdata/y.json":        "{}\n",
		"session/session_test.go":       "package session\nimport (\"os\"; \"testing\")\nfunc TestSessionGolden(t *testing.T) { _, _ = os.ReadFile(\"../review/testdata/x_golden.json\") }\nfunc TestSessionOther(t *testing.T) { _, _ = os.ReadFile(\"../shared/testdata/y.json\") }\n",
	}
	listed := []string{}
	for file, body := range files {
		full := filepath.Join(module, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		listed = append(listed, "native/"+file)
	}
	auditNames := []string{"TestAuditDir"} // names the testdata directory, imports nothing
	reviewNames := []string{"TestReviewEngine", "TestReviewGolden"}
	sessionNames := []string{"TestSessionGolden", "TestSessionOther"}
	workerNames := []string{"TestWorkerOther", "TestWorkerRun"}
	join := func(lists ...[]string) []string {
		out := []string{}
		for _, l := range lists {
			out = append(out, l...)
		}
		return out
	}
	for _, tc := range []struct {
		name       string
		changed    []string
		packages   []string
		names      []string
		dependents []string // gpkScope importer/referencing packages; nil skips the scope check
		scoped     []string // gpkScope changed packages
	}{
		{"engine and testdata", []string{"review/engine.go", "review/testdata/x_golden.json"}, []string{"./audit", "./review", "./session"}, join(auditNames, reviewNames, sessionNames), nil, nil},
		{"testdata only", []string{"review/testdata/x_golden.json"}, []string{"./audit", "./review", "./session"}, join(auditNames, reviewNames, sessionNames), []string{"./audit", "./session"}, []string{"./review"}},
		{"embedded by source", []string{"review/lenses/a.md"}, []string{"./review", "./session", "./worker"}, join(reviewNames, sessionNames, workerNames), []string{"./session", "./worker"}, []string{"./review"}},
		{"test-only embed", []string{"review/fixtures/t.json"}, []string{"./review"}, reviewNames, []string{}, []string{"./review"}},
		// shared holds no Go file: only the package whose test reads it.
		{"testdata of a folder without Go", []string{"shared/testdata/y.json"}, []string{"./session"}, sessionNames, []string{"./session"}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := []string{}
			for _, f := range tc.changed {
				changed = append(changed, "native/"+f)
			}
			selection, err := gatesNamesSelect(root, module, "B1388", ledger.Object{}, listed, changed)
			if err != nil || selection == nil {
				t.Fatalf("%s: selection=%+v err=%v", tc.name, selection, err)
			}
			got := []string{}
			for _, p := range selection.Packages {
				got = append(got, p.Package)
			}
			if !reflect.DeepEqual(got, tc.packages) || !reflect.DeepEqual(selection.Names, tc.names) {
				t.Errorf("%s: named packages=%v names=%v, want packages=%v names=%v", tc.name, got, selection.Names, tc.packages, tc.names)
			}
			if tc.dependents == nil {
				return
			}
			scope, err := gpkScope(module, "go", tc.changed, false)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(scope.Changed, tc.scoped) || !reflect.DeepEqual(scope.Dependents, tc.dependents) {
				t.Errorf("%s: scope changed=%v dependents=%v, want changed=%v dependents=%v", tc.name, scope.Changed, scope.Dependents, tc.scoped, tc.dependents)
			}
		})
	}
}
