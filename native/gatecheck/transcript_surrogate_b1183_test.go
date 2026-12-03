package gatecheck

import (
	"slices"
	"strings"
	"testing"
)

func TestB1183CodexUTF16ItemIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  []string
		want []string
	}{
		{"distinct lone surrogates", []string{`"\ud800"`, `"\ud801"`}, []string{"transcript line 2: git-stash", "transcript line 3: git-stash"}},
		{"repeated lone surrogate", []string{`"\ud800"`, `"\uD800"`}, []string{"transcript line 2: git-stash"}},
		{"low surrogate and replacement", []string{`"\udc00"`, `"\udc01"`, `"\ufffd"`, `"�"`}, []string{"transcript line 2: git-stash", "transcript line 3: git-stash", "transcript line 4: git-stash"}},
		{"equivalent emoji", []string{`"\ud83d\ude00"`, `"😀"`}, []string{"transcript line 2: git-stash"}},
		{"equivalent escaped text", []string{`"\u0061"`, `"a"`}, []string{"transcript line 2: git-stash"}},
		{"empty ids are not paired", []string{`""`, `""`}, []string{"transcript line 2: git-stash", "transcript line 3: git-stash"}},
		{"nonstring ids are not paired", []string{`1`, `1`}, []string{"transcript line 2: git-stash", "transcript line 3: git-stash"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := []string{`{"type":"thread.started","thread_id":"b1183"}`}
			for i, id := range tc.ids {
				kind := "item.completed"
				if i == 0 {
					kind = "item.started"
				}
				lines = append(lines, `{"type":"`+kind+`","item":{"id":`+id+`,"type":"command_execution","command":"git stash"}}`)
			}
			hits, ok := Transcript(strings.Join(lines, "\n"))
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Fatalf("Transcript = %v, supported=%v; want %v", b416Details(hits), ok, tc.want)
			}
		})
	}

	// Reusing an ID with a different command must still expose both executions.
	text := strings.Join([]string{
		`{"type":"thread.started","thread_id":"b1183"}`,
		`{"type":"item.started","item":{"id":"\ud800","type":"command_execution","command":"git stash"}}`,
		`{"type":"item.completed","item":{"id":"\ud800","type":"command_execution","command":"git stash pop"}}`,
	}, "\n")
	hits, ok := Transcript(text)
	want := []string{"transcript line 2: git-stash", "transcript line 3: git-stash"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Fatalf("conflicting commands = %v, supported=%v; want %v", b416Details(hits), ok, want)
	}
}
