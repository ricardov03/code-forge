package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestB1153GoTestdataProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	for _, fixture := range []string{"lib/testdata/want.txt", "lib/nested/testdata/want.txt"} {
		t.Run(fixture, func(t *testing.T) {
			testFile := "lib/value_test.go"
			home, repo := b827Fixture(t, "", func(t *testing.T, repo string) {
				w := func(path, body string) { b462Write(t, filepath.Join(repo, path), []byte(body), 0644) }
				w("go.mod", "module example.invalid/testdata\n\ngo 1.22\n")
				w("lib/value.go", "package value\nfunc Value() string { return \"old\" }\n")
				b827Commit(t, repo, "testdata base")
				w("lib/value.go", "package value\nfunc Value() string { return \"new\" }\n")
				w(fixture, "new")
				w(testFile, `package value
import ("os"; "testing")
func TestValue(t *testing.T) {
 want, err := os.ReadFile("`+fixture[len("lib/"):]+`")
 if err != nil { panic(err) }
 if Value() != string(want) { t.Fatalf("got %q, want %q", Value(), want) }
}
`)
			})
			code, out, stderr := b827Call(t, home, repo, b827Args(testFile)...)
			if code != 0 {
				t.Fatalf("fixture-backed proof: %d %s %s", code, out, stderr)
			}
			row, _ := b1123SignedProof(t, home)
			covers, _ := row["covers"].([]any)
			if row["proven"] != true || row["red"] != "RED" || row["red_kind"] != "assertion" || row["green"] != "GREEN" || !slices.Contains(covers, any("lib/value.go")) || slices.Contains(covers, any(fixture)) {
				t.Fatalf("fixture must remain test input through RED and GREEN: %v", row)
			}
			data, err := os.ReadFile(filepath.Join(repo, fixture))
			if err != nil || string(data) != "new" {
				t.Fatalf("working fixture changed: %q %v", data, err)
			}
		})
	}
}
