package contextpack

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestB1042WarmPack(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pack.md")
	body := "warm context\n"
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1000, 0)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	r := Result{Path: file, Text: body, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
	last := map[string]any{"path": file, "sha256": r.SHA256}
	if msg, err := Publish(t.TempDir(), "run", "B1", r, last); err != nil || msg != "" {
		t.Fatalf("reuse: %s %v", msg, err)
	}
	st, err := os.Stat(file)
	if err != nil || !st.ModTime().Equal(old) {
		t.Fatalf("unchanged verified pack rewritten: %v %v", st, err)
	}
	if err := os.WriteFile(file, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if msg, err := Publish(t.TempDir(), "run", "B1", r, last); err != nil || msg != "" {
		t.Fatalf("repair: %s %v", msg, err)
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != body {
		t.Fatalf("corrupt pack reused: %q %v", got, err)
	}
}
