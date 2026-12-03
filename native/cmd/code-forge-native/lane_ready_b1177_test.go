package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1177ReadyFixtureProof(t *testing.T) {
	for _, unproven := range []bool{false, true} {
		name := "fixture-proven"
		if unproven {
			name = "unproven-file"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RUN_ID", "")
			f, _ := b1010StartFixture(t)
			const helper = "helper_test.go"
			const caller = "regression_test.go"
			write := func(file, body string) { b1010bWrite(t, filepath.Join(f.repo, file), []byte(body)) }
			write("go.mod", "module fixture\n\ngo 1.22\n")
			write(helper, "package fixture\nfunc fixtureValue() int { return 0 }\n")
			b827Commit(t, f.repo, "base fixture")
			base := b1010Git(t, f.repo, "rev-parse", "HEAD")
			if code, out, errs := b1010Start(t, f, base); code != 0 {
				t.Fatalf("lane start: %d %s %s", code, out, errs)
			}
			b1010bChdir(t, f.repo)
			write(helper, "package fixture\nfunc fixtureValue() int { return 1 }\n")
			write(caller, "package fixture\nimport \"testing\"\nfunc TestFixtureValue(t *testing.T) { if fixtureValue() != 1 { t.Fatal(\"fixture value\") } }\n")
			files := []string{helper, caller}
			if unproven {
				write("unproven_test.go", "package fixture\nimport \"testing\"\nfunc TestUnproven(t *testing.T) {}\n")
				files = append(files, "unproven_test.go")
			}
			b827Commit(t, f.repo, "B1: repair fixture")
			head := b1010Git(t, f.repo, "rev-parse", "HEAD")
			b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) {
				r["blocks"] = map[string]any{"B1": map[string]any{"status": "closed", "opened_at": "2000-01-01T00:00:00Z", "owned_files": files, "base_sha": base}}
			})
			hash := func(file string) string {
				t.Helper()
				value, err := gitx.ContentHash(f.repo, file)
				if err != nil {
					t.Fatal(err)
				}
				return value
			}
			for _, row := range []ledger.Object{
				{{Key: "event", Value: "dispatch"}, {Key: "block", Value: "B1"}},
				{{Key: "event", Value: "proof"}, {Key: "block", Value: "B1"}, {Key: "step", Value: "red-green"}, {Key: "runner", Value: "go"}, {Key: "mechanism", Value: "revert"}, {Key: "test", Value: caller}, {Key: "test_hash", Value: hash(caller)}, {Key: "red_kind", Value: "fixture"}, {Key: "red", Value: "RED"}, {Key: "green", Value: "GREEN"}, {Key: "proven", Value: true}, {Key: "covers", Value: []any{helper, caller}}, {Key: "fixture_base_sha", Value: base}, {Key: "fixture_hashes", Value: map[string]any{helper: hash(helper)}}},
				{{Key: "event", Value: "block.close"}, {Key: "block", Value: "B1"}},
			} {
				if _, err := state.WriteSigned(f.home, "r-lane", row); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range files {
				b1010bApprove(t, f, file, string(b1010bRead(t, filepath.Join(f.repo, file))), true)
			}
			code, out, errs := runCaptured(t, "lane", "ready", "--run", "r-lane", "--json")
			if unproven {
				if code != 1 || !strings.Contains(out, `"ready":false`) || !strings.Contains(errs, "unproven unproven_test.go") || strings.Contains(errs, "unproven "+helper) || strings.Contains(errs, "unproven "+caller) {
					t.Fatalf("only the truly unproven file should block readiness: %d %s %s", code, out, errs)
				}
			} else if code != 0 || !strings.Contains(out, `"ready":true`) || !strings.Contains(out, head) {
				t.Fatalf("closed fixture proof refused: %d %s %s", code, out, errs)
			}
			if got := b1010Git(t, f.repo, "rev-parse", "HEAD"); got != head {
				t.Fatalf("readiness moved HEAD: %s != %s", got, head)
			}
		})
	}
}
