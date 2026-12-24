package session

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/review"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB837OptionalDecisionAcrossReviewPaths(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Setenv("HOME", t.TempDir())
	for _, provider := range []string{"anthropic", "openai"} {
		for _, batch := range []bool{false, true} {
			for _, tc := range []struct {
				name, field string
				valid       bool
			}{
				{"absent", "", true}, {"null", `,"decision":null`, true},
				{"known", `,"decision":"A1"`, true}, {"unknown", `,"decision":"A99"`, false},
				{"malformed", `,"decision":"oops"`, false}, {"wrong-type", `,"decision":1`, false},
			} {
				t.Run(fmt.Sprintf("%s/batch=%t/%s", provider, batch, tc.name), func(t *testing.T) {
					repo := t.TempDir()
					if err := os.MkdirAll(filepath.Join(repo, "docs"), 0700); err != nil {
						t.Fatal(err)
					}
					architecture := "# Architecture\n\n## UI\n\n| id | decision | choice | date | status | why | revisit |\n|---|---|---|---|---|---|---|\n| A1 | tokens | tokens.css | 2026-12-02 | accepted | consistent | no |\n\n## Commands\n\nNone.\n"
					for path, text := range map[string]string{"docs/architecture.md": architecture, "a.go": "package a\n"} {
						if err := os.WriteFile(filepath.Join(repo, path), []byte(text), 0600); err != nil {
							t.Fatal(err)
						}
					}
					for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "base"}} {
						cmd := testexec.Command(t, "git", args...)
						cmd.Dir = repo
						if out, err := cmd.CombinedOutput(); err != nil {
							t.Fatalf("git: %v %s", err, out)
						}
					}
					if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n// changed\n"), 0600); err != nil {
						t.Fatal(err)
					}
					cfg := map[string]any{"levels": map[string]any{"L2": map[string]any{"provider": provider, "model": "fake"}}, "review": map[string]any{"allow_open_book_codex": true, "single_reviewer_max_risk": 3.0}}
					var statuses []string
					spawn := ReviewSpawn(Opts{RunRoot: filepath.Join(repo, "session")}, Deps{
						Stderr: &strings.Builder{}, WriteRow: func(ledger.Object) error { return nil },
						Exec: func(e execOpts) execResult {
							heads := []any{}
							for _, m := range regexp.MustCompile(`(?m)^- (@@[^\n]*@@)`).FindAllStringSubmatch(string(e.Input), -1) {
								heads = append(heads, m[1])
							}
							h, _ := ledger.Stringify(heads, false)
							finding := `{"id":"F1","file":"a.go","line_start":1,"line_end":1,"severity":"nit","category":"style","claim":"c","evidence":"e","fix":"x"` + tc.field
							tail := ""
							if provider == "openai" {
								finding += `,"agreement":null,"true_at_base":null`
								tail = `,"resolved":null,"needs_file":null`
							}
							answer := `{"passed":false,"summary":"reviewed","reviewed_hunks":` + string(h) + `,"findings":[` + finding + `}]` + tail + `}`
							if provider == "openai" {
								for i, a := range e.Argv {
									if a == "-o" && i+1 < len(e.Argv) {
										if err := os.WriteFile(e.Argv[i+1], []byte(answer), 0600); err != nil {
											t.Fatal(err)
										}
									}
								}
								return execResult{OK: true, Code: 0.0, Stdout: `{"type":"turn.completed","usage":{"input_tokens":1000,"output_tokens":1000}}`}
							}
							return execResult{OK: true, Code: 0.0, Stdout: `{"is_error":false,"structured_output":` + answer + `,"usage":{"input_tokens":1000,"output_tokens":1000}}`}
						},
					})
					deps := review.Deps{Spawn: func(o review.SpawnOpts) (ledger.Object, error) {
						r, e := spawn(o)
						if r != nil {
							statuses = append(statuses, fmt.Sprint(r.Get("status")))
						}
						return r, e
					}}
					var result ledger.Object
					var err error
					if batch {
						var b *review.LightBatch
						b, err = review.PrepareLight(review.LightInput{RepoRoot: repo, Files: []string{"a.go"}, Cfg: cfg, WorkDir: filepath.Join(repo, "packets")})
						if err == nil {
							result, err = b.Run(deps)
						}
					} else {
						result, err = review.File(review.Input{RepoRoot: repo, File: "a.go", Cfg: cfg, WorkDir: filepath.Join(repo, "packets")}, deps)
					}
					if err != nil {
						t.Fatal(err)
					}
					if tc.valid {
						if result.Get("status") != "reviewed" || len(statuses) == 0 || statuses[0] != "ok" {
							t.Fatalf("optional decision refused: sessions=%v result=%v", statuses, result)
						}
					} else if result.Get("status") != "unavailable" || result.Get("reason") != "schema" {
						t.Fatalf("invalid decision accepted: %v", result)
					}
				})
			}
		}
	}
}
