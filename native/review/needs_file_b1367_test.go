package review

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func b1367Needs(paths ...string) ledger.Object {
	return okSession(ledger.Field{Key: "needs_file", Value: toAny(paths)})
}

func b1367Run(t *testing.T, files map[string]string, script []any, secrets ...string) engineRun {
	t.Helper()
	useRepoLenses(t)
	files["notes.txt"] = "before\n"
	repo := buildRepo(t, fixture{Commit: files, After: map[string]string{"notes.txt": "after\n"}})
	risk := 1.0
	run := runEngine(t, Input{RepoRoot: repo, File: "notes.txt", Cfg: baseCfg(), Risk: &risk,
		WorkDir: filepath.Join(t.TempDir(), "b1367-work"), Secrets: secrets}, script, true)
	if run.err != nil {
		t.Fatal(run.err)
	}
	return run
}

func b1367Refused(t *testing.T, run engineRun, calls int) {
	t.Helper()
	if run.result.Get("status") != "unavailable" || run.result.Get("reason") != "needs_file-refused" || run.result.Get("approved") != false || len(run.spawns) != calls {
		t.Fatalf("want unavailable/needs_file-refused, approved=false, %d calls; got %s, %d calls", calls, mustJSON(t, run.result), len(run.spawns))
	}
}

func TestB1367MissingPathOffersCandidates(t *testing.T) {
	const candidate = "native/session/finding.schema.json"
	const body = "B1367_SCHEMA_BODY"
	run := b1367Run(t, map[string]string{candidate: body}, []any{
		b1367Needs("schema/review/finding.schema.json"), b1367Needs(candidate), okSession(),
	})
	if len(run.spawns) != 3 || run.result.Get("status") != "reviewed" || run.result.Get("approved") != true {
		t.Fatalf("wrong path must recover via an exact request: want 3 calls and approval, got %d calls: %s", len(run.spawns), mustJSON(t, run.result))
	}
	prompt := run.spawns[1].Get("text").(string)
	if !strings.Contains(prompt, "not found") || !strings.Contains(prompt, candidate) || strings.Contains(prompt, body) {
		t.Fatalf("candidate reply must name %s without attaching its body: %s", candidate, prompt)
	}
	if got := run.spawns[2].Get("text").(string); !strings.Contains(got, "### "+candidate+"\n1| "+body) {
		t.Fatalf("exact-path request did not attach the candidate body: %s", got)
	}
	sessions := run.result.Get("sessions").([]any)
	if got := mustJSON(t, sessions[0].(ledger.Object).Get("needs_file_requested")); got != `["native/session/finding.schema.json"]` {
		t.Fatalf("final exact-path diagnostics = %s", got)
	}

	t.Run("mixed-attachments", func(t *testing.T) {
		run := b1367Run(t, map[string]string{candidate: body, "first.txt": "B1367_FIRST_BODY"}, []any{
			b1367Needs("first.txt", "wrong/finding.schema.json"), b1367Needs(candidate), okSession(),
		})
		if len(run.spawns) != 3 || run.result.Get("approved") != true {
			t.Fatalf("mixed request did not recover: %d calls, %s", len(run.spawns), mustJSON(t, run.result))
		}
		prompt := run.spawns[2].Get("text").(string)
		for _, want := range []string{"### first.txt\n1| B1367_FIRST_BODY", "### " + candidate + "\n1| " + body} {
			if !strings.Contains(prompt, want) {
				t.Errorf("final review lost attachment %q: %s", want, prompt)
			}
		}
	})

	t.Run("retained-body-cannot-serve-a-new-missing-request", func(t *testing.T) {
		// B1384: the new missing request gets a does-not-exist reply, never a retained body.
		run := b1367Run(t, map[string]string{candidate: body, "first.txt": "B1367_FIRST_BODY"}, []any{
			b1367Needs("first.txt", "wrong/finding.schema.json"), b1367Needs("no-candidate.txt"), okSession(),
		})
		if len(run.spawns) != 3 || run.result.Get("approved") != true {
			t.Fatalf("missing request after a retained body: want 3 calls and approval, got %d: %s", len(run.spawns), mustJSON(t, run.result))
		}
		prompt := run.spawns[2].Get("text").(string)
		if !strings.Contains(prompt, "### no-candidate.txt (missing)") || !strings.Contains(prompt, "- \"no-candidate.txt\": this path does not exist") {
			t.Fatalf("new missing request must get the does-not-exist reply: %s", prompt)
		}
	})

	t.Run("bounded redacted tracked candidates", func(t *testing.T) {
		files := map[string]string{".code-forge/finding.schema.json": "SECRET_BODY"}
		for i := range 12 {
			files[fmt.Sprintf("real/%02d/finding.schema.json", i)] = body
		}
		run := b1367Run(t, files, []any{b1367Needs("wrong/finding.schema.json"), okSession()}, "real/00")
		if len(run.spawns) != 2 || run.result.Get("approved") != true {
			t.Fatalf("candidate reply should permit review: %s (%d calls)", mustJSON(t, run.result), len(run.spawns))
		}
		prompt := run.spawns[1].Get("text").(string)
		if got := strings.Count(prompt, "- \""); got != 10 {
			t.Fatalf("candidate count = %d, want 10: %s", got, prompt)
		}
		for _, forbidden := range []string{".code-forge/finding.schema.json", "real/00", "real/10", "real/11", body, "SECRET_BODY"} {
			if strings.Contains(prompt, forbidden) {
				t.Errorf("candidate reply leaked or exceeded limit with %q", forbidden)
			}
		}
	})
}

func TestB1367MissingPathNoCandidateStaysRefused(t *testing.T) {
	// B1384: a missing path with no eligible candidate gets two does-not-exist
	// replies and one last round; asking again there stays refused.
	for _, files := range []map[string]string{{}, {".code-forge/absent.json": "SECRET_BODY"}} {
		ask := b1367Needs("wrong/absent.json")
		run := b1367Run(t, files, []any{ask, ask, ask, ask})
		b1367Refused(t, run, 4)
		for i, s := range run.spawns {
			prompt := s.Get("text").(string)
			if strings.Contains(prompt, "SECRET_BODY") || strings.Contains(prompt, ".code-forge/absent.json") || strings.Contains(prompt, "## needs_file path not found") {
				t.Errorf("call %d leaked a secret-like candidate: %s", i+1, prompt)
			}
		}
	}
}

func TestB1367NotFoundRoundsAreBounded(t *testing.T) {
	for _, exactAtLimit := range []bool{false, true} {
		t.Run(fmt.Sprintf("exact-at-limit=%t", exactAtLimit), func(t *testing.T) {
			script := []any{b1367Needs("wrong/schema.json"), b1367Needs("again/schema.json")}
			if exactAtLimit {
				script = append(script, b1367Needs("real/schema.json"), okSession())
			} else {
				// B1384: past the limit one last round runs; asking again refuses
				script = append(script, b1367Needs("still-wrong/schema.json"), b1367Needs("still-wrong/schema.json"))
			}
			run := b1367Run(t, map[string]string{"real/schema.json": "B1367_BODY"}, script)
			if exactAtLimit {
				if len(run.spawns) != 4 || run.result.Get("approved") != true {
					t.Fatalf("exact request after two candidate replies must attach: %d calls, %s", len(run.spawns), mustJSON(t, run.result))
				}
				if prompt := run.spawns[3].Get("text").(string); !strings.Contains(prompt, "### real/schema.json\n1| B1367_BODY") {
					t.Fatalf("exact request at the limit did not attach the schema body: %s", prompt)
				}
			} else {
				b1367Refused(t, run, 4)
			}
			t.Logf("not-found replies=2; total sessions=%d", len(run.spawns))
		})
	}
	t.Run("mixed-at-limit", func(t *testing.T) {
		for _, usable := range []string{"real/schema.json", ".env"} {
			const secretBody = "B1371_ENV_SECRET"
			run := b1367Run(t, map[string]string{"real/schema.json": "B1367_BODY", ".env": secretBody}, []any{
				b1367Needs("wrong/schema.json"), b1367Needs("again/schema.json"),
				b1367Needs(usable, "still-wrong/schema.json"), okSession(),
			})
			if len(run.spawns) != 4 || run.result.Get("approved") != true {
				t.Fatalf("%s must still get its normal attachment/refusal round at the limit: %d calls, %s", usable, len(run.spawns), mustJSON(t, run.result))
			}
			prompt := run.spawns[3].Get("text").(string)
			if strings.Contains(prompt, "## needs_file path not found") || !strings.Contains(prompt, "### "+usable) {
				t.Fatalf("final session must serve %s without a third candidate reply: %s", usable, prompt)
			}
			if usable == "real/schema.json" {
				if !strings.Contains(prompt, "### real/schema.json\n1| B1367_BODY") {
					t.Fatalf("mixed request at the limit did not attach the schema body: %s", prompt)
				}
			} else {
				if !strings.Contains(prompt, "### .env (refused: secret-like path)") {
					t.Fatalf("mixed request at the limit did not refuse the secret-like path: %s", prompt)
				}
				for _, forbidden := range []string{"B1367_BODY", secretBody, "### .env\n"} {
					if strings.Contains(prompt, forbidden) {
						t.Errorf("secret refusal at the limit leaked attachment %q: %s", forbidden, prompt)
					}
				}
			}
		}
	})
}
