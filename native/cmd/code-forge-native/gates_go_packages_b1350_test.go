package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1350ChangedEmbeddedFileSelectsPackage(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "native")
	files := map[string]string{
		"go.mod":                        "module example.invalid/b1350\n\ngo 1.22\n",
		"review/packet.go":              "package review\nimport \"embed\"\n//go:embed lenses/*.md assets/testdata/*.json settings.json\nvar Lens embed.FS\n",
		"review/packet_test.go":         "package review\nimport (\"testing\"; _ \"embed\")\n//go:embed fixtures/x.json\nvar testOnly string\nfunc TestReviewGolden(t *testing.T) {}\nfunc TestReviewOther(t *testing.T) {}\n",
		"review/external_test.go":       "package review_test\nimport _ \"embed\"\n//go:embed external/x.json\nvar externalOnly string\n",
		"review/lenses/full.md":         "full lens\n",
		"review/lenses/notes.txt":       "not embedded\n",
		"review/testdata/a.json":        "{}\n",
		"review/testdata/deep/a.json":   "{}\n",
		"review/testdata/fixture.go":    "package fixture\n",
		"review/assets/testdata/a.json": "{}\n",
		"review/fixtures/x.json":        "{}\n",
		"review/external/x.json":        "{}\n",
		"review/settings.json":          "{}\n",
		"review/README.md":              "unembedded package documentation\n",
		"review/input.s":                "// assembly build input\n",
		"worker/worker.go":              "package worker\nimport \"example.invalid/b1350/review\"\nvar Lens = review.Lens\n",
		"worker/worker_test.go":         "package worker\nimport \"testing\"\nfunc TestWorkerGolden(t *testing.T) {}\nfunc TestWorkerOther(t *testing.T) {}\n",
		"docs/x.md":                     "unrelated docs\n",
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
	t.Run("native build input extensions", func(t *testing.T) {
		for _, ext := range []string{".s", ".S", ".sx", ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx", ".m", ".syso", ".f", ".F", ".for", ".f90", ".swig", ".swigcxx"} {
			// Removed build inputs still affect the package that contained them.
			pkgs, mod := gpkPackages(module, []string{"review/deleted" + ext})
			if mod || !reflect.DeepEqual(pkgs, []string{"./review"}) {
				t.Errorf("%s: packages=%v goMod=%v, want [./review] and false", ext, pkgs, mod)
			}
		}
	})
	// B1388: testdata and test-only embeds stay in ./review (local); files
	// embedded by non-test code and build inputs also reach the importer.
	for _, tc := range []struct {
		file     string
		selected bool
		local    bool
	}{
		{"review/lenses/full.md", true, false},
		{"review/testdata/a.json", true, true},
		{"review/testdata/deep/a.json", true, true},
		{"review/testdata/fixture.go", true, true},
		{"review/assets/testdata/a.json", true, false},
		{"review/settings.json", true, false},
		{"review/README.md", false, false},
		{"review/input.s", true, false},
		{"docs/x.md", false, false},
		{"review/lenses/notes.txt", false, false},
		{"review/fixtures/x.json", true, true},
		{"review/external/x.json", true, true},
	} {
		t.Run(tc.file, func(t *testing.T) {
			scope, err := gpkScope(module, "go", []string{tc.file}, false)
			if err != nil {
				t.Fatal(err)
			}
			changed, dependents, packages, names := []string{}, []string{}, []string{}, []string{}
			if tc.selected && tc.local {
				changed = []string{"./review"}
				packages, names = []string{"./review"}, []string{"TestReviewGolden", "TestReviewOther"}
			} else if tc.selected {
				changed, dependents = []string{"./review"}, []string{"./worker"}
				packages, names = []string{"./review", "./worker"}, []string{"TestReviewGolden", "TestReviewOther", "TestWorkerGolden", "TestWorkerOther"}
			}
			if !reflect.DeepEqual(scope.Changed, changed) || !reflect.DeepEqual(scope.Dependents, dependents) || !reflect.DeepEqual(scope.Files, packages) {
				t.Errorf("%s: scope=%+v, want changed=%v dependents=%v files=%v", tc.file, scope, changed, dependents, packages)
			}
			// The repository's go -C native wrapper uses the named selector.
			selection, err := gatesNamesSelect(root, module, "B1350", ledger.Object{}, listed, []string{"native/" + tc.file})
			if err != nil || selection == nil {
				t.Fatalf("%s: named selection=%+v err=%v", tc.file, selection, err)
			}
			gotPackages := []string{}
			for _, pkg := range selection.Packages {
				gotPackages = append(gotPackages, pkg.Package)
			}
			if !reflect.DeepEqual(gotPackages, packages) || !reflect.DeepEqual(selection.Names, names) {
				t.Errorf("%s: named packages=%v names=%v, want packages=%v names=%v", tc.file, gotPackages, selection.Names, packages, names)
			}
		})
	}
	t.Run("data with go.mod", func(t *testing.T) {
		block := ledger.Object{{Key: "test_files", Value: []any{"TestReviewOther", "TestWorkerOther"}}}
		selection, err := gatesNamesSelect(root, module, "B1350", block, listed, []string{"native/go.mod", "native/review/lenses/full.md"})
		if err != nil || selection == nil {
			t.Fatalf("data with go.mod: selection=%+v err=%v", selection, err)
		}
		want := []string{"TestReviewGolden", "TestReviewOther", "TestWorkerGolden", "TestWorkerOther"}
		if len(selection.Packages) != 2 || !reflect.DeepEqual(selection.Names, want) {
			t.Fatalf("data with go.mod: selection=%+v, want 2 packages and all names %v", selection, want)
		}
	})
}
