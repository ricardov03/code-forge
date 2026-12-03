package design

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestB1078FullPlanScope(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "design.json")
	if err := os.WriteFile(file, []byte(`{"name":"Full project","scope":["old"],"groups":["Core"],"widths":[390]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := SyncScope(root, []string{"home", "settings", "home"}); err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := ReadJSON(root, "design.json", &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Scope) != 2 || manifest.Scope[0] != "home" || manifest.Scope[1] != "settings" || manifest.Name != "Full project" || len(manifest.Groups) != 1 || manifest.Widths[0] != 390 {
		t.Fatalf("scope metadata: %+v", manifest)
	}
	first, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = SyncScope(root, []string{"home", "settings"}); err != nil {
		t.Fatal(err)
	}
	again, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(first, again) {
		t.Fatalf("no-op changed manifest: %v", err)
	}
	for _, pages := range [][]string{nil, {"../outside"}} {
		if err := SyncScope(root, pages); err == nil {
			t.Fatalf("accepted pages: %v", pages)
		}
	}
	again, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(first, again) {
		t.Fatalf("invalid scope changed manifest: %v", err)
	}
	link := filepath.Join(t.TempDir(), "design-link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if err := SyncScope(link, []string{"outside"}); err == nil {
		t.Fatal("accepted symlink design root")
	}
	again, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(first, again) {
		t.Fatalf("symlink scope changed target: %v", err)
	}

}
