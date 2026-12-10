package redgreen

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestB1297NestedBuildTextIsNotCompile(t *testing.T) {
	for _, c := range []struct {
		name, action, test, output, invalid string
	}{
		{"nested-build", "output", "TestFixture", "    fixture_test.go:12: FAIL\texample.invalid/nested [build failed]\n", ""},
		{"nested-setup", "output", "TestFixture", "    fixture_test.go:12: FAIL\texample.invalid/nested [setup failed]\n", ""},
		{"package-build-action", "build-fail", "", "", "compile"},
		{"package-build-output", "output", "", "FAIL\texample.invalid/proof [build failed]\n", "compile"},
		{"package-setup-output", "output", "", "FAIL\texample.invalid/proof [setup failed]\n", "compile"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var stream strings.Builder
			enc := json.NewEncoder(&stream)
			for _, event := range []map[string]string{
				{"Action": "run", "Package": "example.invalid/proof", "Test": "TestFixture"},
				{"Action": c.action, "Package": "example.invalid/proof", "Test": c.test, "Output": c.output},
				{"Action": "output", "Package": "example.invalid/proof", "Test": "TestFixture", "Output": "    fixture_test.go:13: got 0, want 7\n"},
				{"Action": "fail", "Package": "example.invalid/proof", "Test": "TestFixture"},
				{"Action": "fail", "Package": "example.invalid/proof"},
			} {
				if err := enc.Encode(event); err != nil {
					t.Fatal(err)
				}
			}
			names := []string{"TestFixture"}
			result := Read(stream.String(), "", names, false)
			if result.Invalid != c.invalid || result.Outcomes["TestFixture"] != "fail" {
				t.Fatalf("Invalid=%q, outcome=%q; want Invalid=%q, outcome=fail", result.Invalid, result.Outcomes["TestFixture"], c.invalid)
			}
			wantVerdict, wantKind := "RED", "assertion"
			if c.invalid != "" {
				wantVerdict, wantKind = "RED_INVALID", c.invalid
			}
			if verdict, kind := result.Verdict(names, false, false); verdict != wantVerdict || kind != wantKind {
				t.Fatalf("verdict=%s kind=%s; want %s/%s", verdict, kind, wantVerdict, wantKind)
			}
		})
	}
}
