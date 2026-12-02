package worker

import (
	"github.com/ricardov03/code-forge/native/ledger"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1036WorkerFoundSessions(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	if err := os.Unsetenv("CODE_FORGE_RUN_ID"); err != nil {
		t.Fatal(err)
	}
	for _, light := range []bool{false, true} {
		name := "full"
		if light {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			clock := fixedNow
			fx, w, _ := b497Fixture(t, &clock)
			script := b497FakeClaude
			if light {
				fx.blocksRecord(t, `,"blocks":{"B1":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","b.txt"],"kind":"light"}}`)
				b545Write("b.txt", "one\ntwo\n")(fx.root)
				script = readFile(t, filepath.Join("testdata", "b545_fake_light.sh"))
			}
			script = strings.ReplaceAll(script, `"findings":[]`, `"findings":[],"found":[{"title":"friction","evidence":"help.go:12","label":"papercut"}]`)
			bin := filepath.Join(t.TempDir(), "claude")
			if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			w.SessionDeps.Bins = map[string]string{"claude": bin}
			if light {
				// B1047 requires checked evidence as well as optional B1036 found work.
				b1047CheckedFake(t, w, "B1")
			}
			id := fx.ticket(t, "r1", "B1", "a.txt", sha("hello\nworld\n"))
			done, poison, err := w.RunTicket(id)
			if err != nil || done != 1 || poison {
				t.Fatalf("RunTicket: %d %v %v", done, poison, err)
			}
			data, err := os.ReadFile(filepath.Join(fx.root, ".code-forge", "reviews", "r1", id+".json"))
			if err != nil {
				t.Fatal(err)
			}
			result, err := ledger.DecodeObject(data)
			if err != nil {
				t.Fatal(err)
			}
			if result.Get("approved") != true {
				t.Fatalf("review lost approval: %s", data)
			}
			sessions, _ := result.Get("sessions").([]any)
			if len(sessions) != 1 {
				t.Fatalf("sessions = %v", sessions)
			}
			found, _ := sessions[0].(ledger.Object).Get("found").([]any)
			if len(found) != 1 || found[0].(ledger.Object).Get("title") != "friction" {
				t.Fatalf("worker lost found work: %v", sessions)
			}
		})
	}
}
