package session

import (
	"os"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1347CodexAnswerWithoutTrueAtBase(t *testing.T) {
	codexTestSchema(t)
	for _, tc := range []struct {
		name, field, status string
	}{
		{"omitted", "", "ok"},
		{"wrong-type", `,"true_at_base":"yes"`, "invalid-output"},
		{"true", `,"true_at_base":true`, "ok"},
		{"null", `,"true_at_base":null`, "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, _ := testSetup(t)
			o.Cfg = map[string]any{
				"review": map[string]any{"allow_open_book_codex": true},
				"levels": map[string]any{"L1": map[string]any{"provider": "openai", "model": "fake"}},
			}
			var err error
			o.Schema, err = LoadFindingSchema()
			if err != nil {
				t.Fatal(err)
			}
			answer := `{"passed":false,"summary":"reviewed","reviewed_hunks":["h1"],"findings":[{"id":"F1","file":"a.go","line_start":1,"line_end":1,"severity":"warning","category":"bug","claim":"c","evidence":"e","fix":"x","agreement":null` + tc.field + `}],"resolved":null,"needs_file":null}`
			res, err := Spawn(o, Deps{
				Stderr: &strings.Builder{}, WriteRow: func(ledger.Object) error { return nil },
				Exec: func(e execOpts) execResult {
					for i, arg := range e.Argv {
						if arg == "-o" && i+1 < len(e.Argv) {
							if err := os.WriteFile(e.Argv[i+1], []byte(answer), 0600); err != nil {
								t.Fatal(err)
							}
						}
					}
					return execResult{OK: true, Code: 0.0, Stdout: `{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":2}}`}
				},
			})
			if err != nil || res.Get("status") != tc.status {
				t.Fatalf("true_at_base %s: want status %s; got %v, err=%v", tc.name, tc.status, res, err)
			}
		})
	}
}
