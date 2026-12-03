package gatecheck

import (
	"strings"
	"testing"
)

func TestB1103CloseStubProof(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	for _, c := range []struct {
		name     string
		change   Row
		accepted bool
	}{
		{"stub", nil, true},
		{"no-symbols", Row{"stubbed_symbols": []any{}}, false},
		{"unknown-classification", Row{"classification": "other"}, false},
		{"not-green", Row{"green": "NOT_GREEN"}, false},
		{"not-red", Row{"red": "RED_INVALID"}, false},
		{"not-go", Row{"runner": "junit"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			row := Row{"event": "proof", "step": "red-green", "proven": true, "red_kind": "stub", "red": "RED", "green": "GREEN", "runner": "go", "classification": "new_api", "stubbed_symbols": []any{"lib.Value"}, "covers": []any{"lib/value.go"}}
			for k, v := range c.change {
				row[k] = v
			}
			rows := b380Rows(t, key, row)
			in := Input{Run: "r1", Block: "B1", Files: []File{}, ProofFiles: []File{{File: "lib/value.go", Hash: "h"}}, Rows: rows, Key: key, HighPaths: []any{"lib/**"}}
			got := Evaluate(in)
			unproven := false
			for _, b := range got.Blockers {
				if b.Code == "unproven" {
					unproven = true
				}
			}
			if unproven == c.accepted {
				t.Fatalf("accepted=%v blockers=%v", c.accepted, got.Blockers)
			}
			if c.accepted {
				rows[0]["mac"] = strings.Repeat("0", 64)
				unproven = false
				for _, b := range Evaluate(in).Blockers {
					if b.Code == "unproven" {
						unproven = true
					}
				}
				if !unproven {
					t.Fatal("unsigned stub evidence supplied proof coverage")
				}
			}
		})
	}
}
