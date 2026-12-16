package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestB1361EmbeddedGoAssetSelectsPackage(t *testing.T) {
	for _, tc := range []struct {
		name, source, directive, asset string
		changed                        []string
		want                           []string
	}{
		{"direct", "tmpl.go", "_assets/tmpl.go", "_assets/tmpl.go", []string{"tmpl/_assets/tmpl.go"}, []string{"./tmpl"}},
		{"glob", "tmpl.go", "_assets/*.go", "_assets/tmpl.go", []string{"tmpl/_assets/tmpl.go"}, []string{"./tmpl"}},
		{"all directory", "tmpl.go", "all:_assets", "_assets/tmpl.go", []string{"tmpl/_assets/tmpl.go"}, []string{"./tmpl"}},
		{"internal test", "embed_test.go", "_assets/tmpl.go", "_assets/tmpl.go", []string{"tmpl/_assets/tmpl.go"}, []string{"./tmpl"}},
		{"external test", "external_test.go", "_assets/tmpl.go", "_assets/tmpl.go", []string{"tmpl/_assets/tmpl.go"}, []string{"./tmpl"}},
		{"plain Go", "tmpl.go", "_assets/tmpl.go", "_assets/tmpl.go", []string{"plain/plain.go"}, []string{"./plain"}},
		{"own package and embed sorted once", "tmpl.go", "assets/tmpl.go", "assets/tmpl.go", []string{"tmpl/assets/tmpl.go", "tmpl/assets/tmpl.go"}, []string{"./tmpl", "./tmpl/assets"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			pkg := "tmpl"
			if tc.source == "external_test.go" {
				pkg = "tmpl_test"
			}
			files := map[string]string{
				"go.mod":            "module example.invalid/b1361\n\ngo 1.22\n",
				"tmpl/base.go":      "package tmpl\n",
				"plain/plain.go":    "package plain\n",
				"tmpl/" + tc.asset:  "package asset\n",
				"tmpl/" + tc.source: "package " + pkg + "\nimport \"embed\"\n//go:embed " + tc.directive + "\nvar Templates embed.FS\n",
			}
			for file, body := range files {
				full := filepath.Join(root, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// _assets is skipped by package discovery, but remains valid embed data.
			got, goMod := gpkPackages(root, tc.changed)
			if goMod || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("changed=%v: packages=%v goMod=%v, want packages=%v goMod=false", tc.changed, got, goMod, tc.want)
			}
		})
	}
}
