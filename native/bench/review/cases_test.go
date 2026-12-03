package reviewbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1073FrozenCorpus(t *testing.T) {
	cases, err := Load("../../../bench/review")
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) < 20 || len(cases) > 30 {
		t.Fatalf("case count %d", len(cases))
	}
	difficulties := map[string]bool{}
	origins := map[string]bool{}
	clean := 0
	for _, c := range cases {
		difficulties[c.Difficulty] = true
		origins[c.Origin] = true
		if len(c.Expected) == 0 {
			clean++
		}
	}
	if len(difficulties) != 3 || !difficulties["easy"] || !difficulties["medium"] || !difficulties["hard"] || !origins["B1027-recreation"] || !origins["GATE6FIX-public-safe-analogue"] || !origins["GATE7FIX-public-safe-analogue"] || clean < 2 {
		t.Fatalf("coverage: %v %v clean=%d", difficulties, origins, clean)
	}
}

func TestB1073RejectChangedCase(t *testing.T) {
	c := Case{ID: "fixture", Difficulty: "easy", Origin: "synthetic", Context: "An absent order must return zero.", File: "a.go", Before: "old", After: "new", Diff: "diff", Expected: []Finding{}}
	rawCase, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(rawCase)
	raw, err := json.Marshal(corpus{Version: 1, Cases: []frozenCase{{SHA256: hex.EncodeToString(sum[:]), Case: rawCase}}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "cases.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if cases, loadErr := Load(dir); loadErr != nil || len(cases) != 1 {
		t.Fatalf("valid corpus rejected: %v count=%d", loadErr, len(cases))
	}
	changed := strings.Replace(string(raw), "An absent order must return zero.", "Silently changed ground truth.", 1)
	if changed == string(raw) {
		t.Fatal("tamper did not change fixture")
	}
	raw = []byte(changed)
	if err = os.WriteFile(filepath.Join(dir, "cases.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(dir); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("want SHA-256 mismatch, got %v", err)
	}
}
