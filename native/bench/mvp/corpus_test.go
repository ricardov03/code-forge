package mvp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These are deterministic fixture programs, not model-generated measurements.
func TestB1070FrozenCorpus(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	corpus := filepath.Join("..", "..", "..", "bench", "mvp")
	ids, e := IDs(corpus)
	want := []string{"expense-cli-0521e08741b5", "notes-api-eb45dcdba6b8", "task-cli-c3da463d97f8"}
	if e != nil || !reflect.DeepEqual(ids, want) {
		t.Fatalf("frozen corpus: got %v want %v: %v", ids, want, e)
	}
	results := []Result{}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			frozen, e := load(corpus, id)
			if e != nil {
				t.Fatal(e)
			}
			reference, e := regular(frozen.root, filepath.Join(id, "hidden", "reference.go.txt"))
			if e != nil {
				t.Fatal(e)
			}
			for _, tc := range []struct{ name, source, want string }{
				{"correct", string(reference), "passed"},
				{"broken", "package main\nfunc main(){}\n", "failed"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					driver := filepath.Join(t.TempDir(), "scripted-driver")
					script := "#!/bin/sh\nset -eu\ncat >/dev/null\ncat > go.mod <<'BENCH_MODULE_EOF'\nmodule example.com/benchfixture\n\ngo 1.22\nBENCH_MODULE_EOF\ncat > main.go <<'BENCH_PROGRAM_EOF'\n" + tc.source + "\nBENCH_PROGRAM_EOF\nprintf '%s\\n' '{\"schema_version\":1,\"usd\":0,\"fix_rounds\":0,\"owner_interventions\":0,\"audit_complete\":true,\"transcript\":\"Write(main.go)\"}'\n"
					if e := os.WriteFile(driver, []byte(script), 0700); e != nil {
						t.Fatal(e)
					}
					r, e := Run(context.Background(), Options{Corpus: corpus, ID: id, Driver: driver, Timeout: time.Minute})
					if e != nil || r.Outcome != tc.want || r.FirstPass != (tc.want == "passed") || r.BriefSHA256 != frozen.manifest.BriefSHA256 || r.SuiteSHA256 != frozen.manifest.SuiteSHA256 {
						t.Fatalf("%s %s: %+v %v", id, tc.name, r, e)
					}
					if tc.name == "correct" {
						results = append(results, r)
					}
				})
			}
		})
	}
	if len(results) != 3 {
		t.Fatalf("correct acceptance sample count %d, want 3", len(results))
	}
	d, e := NewDocument("0.33.0", "scripted-test-only", results)
	if e != nil {
		t.Fatal(e)
	}
	if d.Summary.Attempted != 3 || d.Summary.Valid != 3 || d.Summary.Passed != 3 || d.Summary.FirstPassRate == nil || *d.Summary.FirstPassRate != 1 {
		t.Fatalf("release summary: %+v", d.Summary)
	}
	output := filepath.Join(t.TempDir(), "0.33.0.json")
	if e := Write(output, d); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(output)
	if e != nil {
		t.Fatal(e)
	}
	var roundtrip Document
	if e = json.Unmarshal(raw, &roundtrip); e != nil || roundtrip.Version != "0.33.0" || len(roundtrip.Runs) != 3 || !strings.Contains(roundtrip.Driver, "test-only") {
		t.Fatalf("results contract: %+v %v", roundtrip, e)
	}
}
