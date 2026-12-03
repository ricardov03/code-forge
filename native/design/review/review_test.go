package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleReview = `{"kind":"code-forge.design-review","version":1,"who":"Owner / Test","created":"2026-12-02T20:00:00Z","items":[{"ref":"home@v2","file":"screens/home/v2.html","verdict":"approve","reason":"","comments":[{"id":"c1","text":"Keep it","where":"header"}]},{"ref":"direction:calm","file":"directions/calm/index.html","verdict":"reject","reason":"Too sparse","comments":[]}]}`

func TestReviewContractAndAppendOnly(t *testing.T) {
	doc, err := Parse([]byte(sampleReview))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != "code-forge.design-review" || doc.Version != 1 || doc.Who != "Owner / Test" || len(doc.Items) != 2 || doc.Items[0].Comments[0].Where != "header" {
		t.Fatalf("lost review data: %+v", doc)
	}
	// Validation errors always identify a field, including nested arrays.
	cases := []struct{ old, new, path string }{
		{`"kind":"code-forge.design-review"`, `"kind":"wrong"`, "kind"},
		{`"version":1`, `"version":2`, "version"},
		{`"who":"Owner / Test"`, `"who":null`, "who"},
		{`"who":"Owner / Test"`, `"who":"  "`, "who"},
		{`"created":"2026-12-02T20:00:00Z"`, `"created":"yesterday"`, "created"},
		{`"created":"2026-12-02T20:00:00Z"`, `"created":"2026-12-02T20:00:00+01:00"`, "created"},
		{`"items":[`, `"extra":true,"items":[`, "extra"},
		{`"ref":"home@v2"`, `"extra":true,"ref":"home@v2"`, "items[0].extra"},
		{`"ref":"home@v2"`, `"ref":"home"`, "items[0].ref"},
		{`"file":"screens/home/v2.html"`, `"file":"../outside"`, "items[0].file"},
		{`"file":"screens/home/v2.html"`, `"file":"/tmp/a"`, "items[0].file"},
		{`"file":"screens/home/v2.html"`, `"file":"https://example.test/a"`, "items[0].file"},
		{`"verdict":"approve"`, `"verdict":"approved"`, "items[0].verdict"},
		{`"reason":"Too sparse"`, `"reason":"  "`, "items[1].reason"},
		{`"comments":[]`, `"comments":null`, "items[1].comments"},
		{`"id":"c1"`, `"id":""`, "items[0].comments[0].id"},
		{`"text":"Keep it"`, `"text":" "`, "items[0].comments[0].text"},
		{`"where":"header"`, `"where":1`, "items[0].comments[0].where"},
		{`"comments":[]`, `"comments":[{"id":"c1","text":"duplicate"}]`, "items[1].comments[0].id"},
	}
	for _, c := range cases {
		t.Run(c.path+"/"+c.new, func(t *testing.T) {
			_, e := Parse([]byte(strings.Replace(sampleReview, c.old, c.new, 1)))
			if e == nil || !strings.Contains(e.Error(), c.path) {
				t.Fatalf("want %s: %v", c.path, e)
			}
		})
	}
	for _, input := range []string{`null`, `[]`, `{`, `{} `, sampleReview + `{}`, strings.Replace(sampleReview, `"version":1`, `"version":1,"version":1`, 1)} {
		if _, err := Parse([]byte(input)); err == nil {
			t.Fatalf("invalid review accepted: %s", input)
		}
	}
	savedClock := importTime
	importTime = func() time.Time { return time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { importTime = savedClock })
	root := t.TempDir()
	p, got, err := Import(root, strings.NewReader(sampleReview))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != filepath.Join(root, "reviews") || got.Who != doc.Who || !strings.HasSuffix(p, "-Owner-Test.json") {
		t.Fatal(p, got)
	}
	first, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(first) {
		t.Fatal("import did not persist JSON")
	}
	p2, _, err := Import(root, strings.NewReader(sampleReview))
	if err != nil || p2 == p || !strings.HasSuffix(p2, "-Owner-Test-1.json") {
		t.Fatal("second import must be append-only", p, p2, err)
	}
	after, err := os.ReadFile(p)
	if err != nil || string(after) != string(first) {
		t.Fatal("first review overwritten", err)
	}
	loaded, err := Load(p)
	if err != nil || len(loaded.Items) != 2 {
		t.Fatal(loaded, err)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "reviews"))
	if len(entries) != 2 {
		t.Fatal(entries)
	}
	if _, _, err = Import(root, strings.NewReader(`{}`)); err == nil {
		t.Fatal("invalid import accepted")
	}
	entries, _ = os.ReadDir(filepath.Join(root, "reviews"))
	if len(entries) != 2 {
		t.Fatal("invalid import wrote a file")
	}
	outside := t.TempDir()
	badRoot := t.TempDir()
	if err = os.Symlink(outside, filepath.Join(badRoot, "reviews")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Import(badRoot, strings.NewReader(sampleReview)); err == nil {
		t.Fatal("reviews symlink accepted")
	}
	if files, _ := os.ReadDir(outside); len(files) != 0 {
		t.Fatal("import escaped design tree")
	}
}
