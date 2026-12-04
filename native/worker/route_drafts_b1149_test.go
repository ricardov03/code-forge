package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/testexec"
)

func TestB1149WorkerDraftsStayCleanAndScoped(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := testexec.Command(t, "git", args...)
		c.Dir = root
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".code-forge/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".gitignore")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	key := []byte(strings.Repeat("k", 32))
	home := t.TempDir()
	t.Setenv("HOME", home)
	signerDir := filepath.Join(home, ".code-forge", "runs")
	if err := os.MkdirAll(signerDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(signerDir, "B.key"), key, 0600); err != nil {
		t.Fatal(err)
	}

	rows := []any{}
	for _, run := range []string{"A", "B"} {
		for _, event := range []string{"review.approved", "gate.red"} {
			row := map[string]any{"event": event, "run": run, "block": "B1", "file": run + ".go", "content_hash": "hash", "ts": "2026-11-11T09:00:00Z"}
			if event == "gate.red" {
				row["ts"] = "2026-11-11T10:00:00Z"
			}
			signed, err := sign.SignRow(row, key)
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, signed)
		}
	}
	w := &TicketRunner{RepoRoot: root, RunID: "A", Key: key}
	w.captureBenchDrafts(rows)
	if status := git("status", "--porcelain"); status != "" {
		t.Fatalf("draft capture dirtied fixture lane: %s", status)
	}
	dir := filepath.Join(root, ".code-forge", "bench", "review", "drafts")
	files, err := filepath.Glob(filepath.Join(dir, "A", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("run A drafts=%v err=%v", files, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "B")); !os.IsNotExist(err) {
		t.Fatalf("capture for A wrote B state: %v", err)
	}
}
