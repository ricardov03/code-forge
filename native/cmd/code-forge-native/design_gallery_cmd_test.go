package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesignGalleryHandlers(t *testing.T) {
	old, e := os.Getwd()
	if e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	if e = os.Chdir(root); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.Chdir(old) })
	if runDesignBuild([]string{"extra"}) != 2 || runDesignOpen([]string{"one", "two"}) != 2 {
		t.Fatal("bad args accepted")
	}
	if runDesignBuild(nil) != 1 || runDesignOpen(nil) != 1 {
		t.Fatal("missing tree accepted")
	}
	os.Mkdir("design", 0755)
	os.WriteFile(filepath.Join("design", "design.json"), []byte(`{"name":"Empty","scope":[]}`), 0644)
	saved := designGalleryOpener
	t.Cleanup(func() { designGalleryOpener = saved })
	opened := ""
	designGalleryOpener = func(s string) error { opened = s; return nil }
	if runDesignBuild(nil) != 0 || runDesignOpen([]string{"home"}) != 0 || opened == "" {
		t.Fatal("valid build/open failed")
	}
}
