package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1138SourceOnlyVet(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("CODE_FORGE_TEST_QUEUE", "off")
	root := t.TempDir()
	write := func(file, body string) {
		t.Helper()
		p := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("native/go.mod", "module fixture\n\ngo 1.22\n")
	write("native/calc/calc.go", "package calc\nfunc Value() int { return 1 }\n")
	write("native/unrelated/bad.go", "deliberately invalid unrelated Go source\n")
	file := "native/calc/calc.go"
	block := ledger.Object{{Key: "owned_files", Value: []any{"native/calc", "native/calc/not_created_test.go"}}, {Key: "owned_kinds", Value: ledger.Object{{Key: "native/calc", Value: "dir"}}}}
	changed := gatesOwnedListed(block, []string{file})
	scope := gatesChangedSelect(root, block, []string{file}, changed, true)
	if !reflect.DeepEqual(scope.Changed, []string{file}) || len(scope.Files) != 0 {
		t.Fatalf("source-only selection=%+v, want the source and zero tests", scope)
	}
	// Use the actual repository types-gate helper against the tiny module.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "cf-gotest")
	build := testexec.Slow(t, "go", "build", "-trimpath", "-o", bin, "./cmd/cf-gotest")
	build.Dir = filepath.Clean(filepath.Join(wd, "../.."))
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cf-gotest: %v %s", err, out)
	}
	plan := gates.Plan{Commands: map[string]*gates.Command{"types": {Argv: []string{bin, "--vet", "{changed_files}"}}}}
	results, ok, err := gates.Run(context.Background(), plan, filepath.Join(root, "native"), "", 30000, scope)
	if err != nil || !ok {
		t.Fatalf("source-only types gate: ok=%v err=%v results=%v", ok, err, results)
	}
	seen := 0
	for _, value := range results {
		row := value.(ledger.Object)
		if row.Get("gate") == "types" {
			seen++
			if row.Get("skipped") == true || row.Get("ok") != true || !reflect.DeepEqual(row.Get("argv"), []string{bin, "--vet", file}) {
				t.Fatalf("types did not vet exactly calc: %v", row)
			}
		}
	}

	if seen != 1 {
		t.Fatalf("types row count=%d, want 1: %v", seen, results)
	}

	// A vet-only defect in the selected package must turn that same gate red.
	write("native/calc/calc.go", "package calc\nimport \"fmt\"\nfunc Print() { fmt.Printf(\"%d\", \"wrong type\") }\n")
	results, ok, err = gates.Run(context.Background(), plan, filepath.Join(root, "native"), "", 30000, scope)
	if err != nil || ok {
		t.Fatalf("types gate missed selected-package defect: ok=%v err=%v results=%v", ok, err, results)
	}
	seen = 0
	for _, value := range results {
		row := value.(ledger.Object)
		if row.Get("gate") == "types" {
			seen++
			if row.Get("ok") != false || row.Get("skipped") == true || !strings.Contains(blockString(row.Get("stderr")), "calc/calc.go") {
				t.Fatalf("vet failure was not from selected package: %v", row)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("red types row count=%d, want 1", seen)
	}
}
