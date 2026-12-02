package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1087CombineRunsWholePackages(t *testing.T) {
	for _, runner := range []string{"direct", "cf-gotest"} {
		t.Run(runner, func(t *testing.T) {
			f, _, _ := b1010bLane(t)
			b1010bWrite(t, filepath.Join(f.repo, "feature_test.go"), []byte(`package fixture
import "fmt"
func Example() { fmt.Println("actual")
// Output: expected
}
`))
			if err := os.Mkdir(filepath.Join(f.repo, "unrelated"), 0700); err != nil {
				t.Fatal(err)
			}
			b1010bWrite(t, filepath.Join(f.repo, "unrelated", "other_test.go"), []byte("package unrelated\nimport \"testing\"\nfunc TestOther(t *testing.T) { t.Fatal(\"untouched package ran\") }\n"))
			if runner == "cf-gotest" {
				b1010bWrite(t, filepath.Join(f.repo, ".code-forge.yml"), []byte("gates:\n  test: [go, run, ./cmd/cf-gotest, '{test_files}']\n  types: null\n  format: null\n"))
			}
			b1010Git(t, f.repo, "add", ".")
			b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: example")
			t.Setenv("CODE_FORGE_TEST_RUN", "^TestMissing$")
			block := &laneVerifiedBlock{id: "B1", files: []string{"feature_test.go"}, entry: ledger.Object{}}
			_, err := laneCombinedTests(f.repo, "r-combine", block)
			if err == nil || !strings.Contains(err.Error(), "Example") || strings.Contains(err.Error(), "untouched package ran") {
				t.Fatalf("combine missed example or ran untouched package: %v", err)
			}
			b1010bWrite(t, filepath.Join(f.repo, "feature_test.go"), []byte("package fixture\nimport \"fmt\"\nfunc Example() { fmt.Println(\"actual\")\n// Output: actual\n}\n"))
			b1010Git(t, f.repo, "add", ".")
			b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: green example")
			if _, err := laneCombinedTests(f.repo, "r-combine", block); err != nil {
				t.Fatalf("full touched package: %v", err)
			}
		})
	}
}
