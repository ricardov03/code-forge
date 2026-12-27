package main

// B1190: the release CI gate accepts a HEAD with no CI run of its own when every commit since the
// nearest green ancestor changes docs files only, and prints the green base and the files.

import (
	"path/filepath"
	"strings"
	"testing"
)

// b1190Commit writes files in the fixture repository and commits them; it returns the new HEAD.
func b1190Commit(f *fixture, msg string, files map[string]string) string {
	for name, body := range files {
		f.write(filepath.Join(f.repo, name), body)
	}
	f.git(f.repo, "add", "-A")
	f.git(f.repo, "commit", "-q", "-m", msg)
	return strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
}

// b1190Restamp writes docs/release-docs.json through the current HEAD and commits it, so the docs
// block check passes and the CI gate is what decides.
func b1190Restamp(f *fixture) string {
	through := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
	return b1190Commit(f, "docs: stamp", map[string]string{
		"docs/release-docs.json": "{\n  \"through\": \"" + through + "\",\n  \"tag\": \"v0.21.0\"\n}\n"})
}

// b1190Shas writes the fake gh's per-sha CI states.
func b1190Shas(f *fixture, states map[string]string) string {
	path := filepath.Join(f.dir, "gh-shas")
	body := ""
	for sha, st := range states {
		body += sha + " " + st + "\n"
	}
	f.write(path, body)
	return path
}

// b1190Refusal is the refusal of an unpushed HEAD with no CI run that is not docs-only.
func b1190Refusal(head, why string) string {
	return b580Refusal(head, "no CI run for HEAD "+head[:12], "push HEAD, then wait for CI: code-forge ci watch --sha "+head+" (not docs-only: "+why+")")
}

func TestB1190ReleaseDocsOnlyOnGreenBase(t *testing.T) {
	f := newFixture(t, fixtureOpts{native: true})
	base := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
	b1190Commit(f, "docs: fix", map[string]string{"README.md": "# pkg\n\nLatest: 0.21.0 - see [CHANGELOG](CHANGELOG.md)\n\nMore.\n", "docs/guide/start.md": "# Start\n\nNew.\n"})
	head := b1190Commit(f, "docs: more", map[string]string{"docs/guide/next.md": "# Next\n"})
	shas := b1190Shas(f, map[string]string{base: "green"})
	r := b580Run(f, map[string]string{"FAKE_GH_SHAS": shas}, 0, "release", "patch", "--date", date)
	if r.code != 0 {
		t.Fatalf("exit %d\nstdout %s\nstderr %s", r.code, r.stdout, r.stderr)
	}
	want := "ok    CI for HEAD " + head[:12] + ": docs-only since green base " + base + " (2 commit(s), CI green on the base): README.md, docs/guide/next.md, docs/guide/start.md (release check, HEAD " + head + ")\n"
	if !strings.Contains(r.stdout, want) {
		t.Fatalf("stdout lacks %q:\n%s", want, r.stdout)
	}
	if !strings.Contains(r.stdout, "ok    annotated tag v0.21.1") {
		t.Fatalf("no tag:\n%s", r.stdout)
	}
}

func TestB1190ReleaseRefusesNonDocs(t *testing.T) {
	cases := []struct{ name, file string }{
		{"code", "native/x.go"},
		{"md-in-testdata", "native/cmd/x/testdata/case.md"},
		{"skill-script", "skill/scripts/helper.md"},
		{"generated-reference", "docs/reference/commands.md"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, fixtureOpts{native: true})
			base := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
			changed := b1190Commit(f, "change", map[string]string{c.file: "changed\n"})
			head := b1190Restamp(f)
			shas := b1190Shas(f, map[string]string{base: "green"})
			r := b580Run(f, map[string]string{"FAKE_GH_SHAS": shas}, 0, "release", "patch", "--date", date)
			want := b1190Refusal(head, "commit "+changed[:12]+" changes "+c.file+", which is not a docs file")
			if r.code != 1 || !strings.HasPrefix(r.stderr, want) {
				t.Fatalf("exit %d stderr %q, want 1 and %q", r.code, r.stderr, want)
			}
		})
	}
}

func TestB1190ReleaseRefusesRedBase(t *testing.T) {
	f := newFixture(t, fixtureOpts{native: true})
	base := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
	head := b1190Commit(f, "docs: fix", map[string]string{"docs/guide/start.md": "# Start\n\nNew.\n"})
	shas := b1190Shas(f, map[string]string{base: "red"})
	r := b580Run(f, map[string]string{"FAKE_GH_SHAS": shas}, 0, "release", "patch", "--date", date)
	want := b1190Refusal(head, "the nearest checked base "+base[:12]+" is red (run failure)")
	if r.code != 1 || !strings.HasPrefix(r.stderr, want) {
		t.Fatalf("exit %d stderr %q, want 1 and %q", r.code, r.stderr, want)
	}
}

// A red HEAD is refused even when it is docs-only on a green base: CI ran and failed.
func TestB1190ReleaseRefusesRedDocsHead(t *testing.T) {
	f := newFixture(t, fixtureOpts{native: true})
	base := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
	head := b1190Commit(f, "docs: fix", map[string]string{"docs/guide/start.md": "# Start\n\nNew.\n"})
	shas := b1190Shas(f, map[string]string{base: "green", head: "red"})
	r := b580Run(f, map[string]string{"FAKE_GH_SHAS": shas}, 0, "release", "patch", "--date", date)
	want := b580Refusal(head, "CI for HEAD "+head[:12]+" failed: run (failure)",
		"fix the failure, push, and check again (code-forge ci watch --sha "+head+" names the failed tests)")
	if r.code != 1 || !strings.HasPrefix(r.stderr, want) {
		t.Fatalf("exit %d stderr %q, want 1 and %q", r.code, r.stderr, want)
	}
}

// A docs-only HEAD whose files fail a docs check CI runs (here the B690b no-project-names sweep)
// keeps the old rule: CI would go red on it.
func TestB1190ReleaseRefusesDocsThatFailACheck(t *testing.T) {
	f := newFixture(t, fixtureOpts{native: true})
	base := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
	head := b1190Commit(f, "docs: fix", map[string]string{"docs/guide/start.md": "# Start\n\nAs in " + "Condo" + "mera.\n"})
	shas := b1190Shas(f, map[string]string{base: "green"})
	r := b580Run(f, map[string]string{"FAKE_GH_SHAS": shas}, 0, "release", "patch", "--date", date)
	want := b1190Refusal(head, "a docs check CI runs fails: docs/guide/start.md names a project code-forge never names (B690b no-project-names sweep)")
	if r.code != 1 || !strings.HasPrefix(r.stderr, want) {
		t.Fatalf("exit %d stderr %q, want 1 and %q", r.code, r.stderr, want)
	}
}

// A docs-only HEAD whose own run is still going passes on the green base too.
func TestB1190ReleaseDocsOnlyWhileHeadRuns(t *testing.T) {
	f := newFixture(t, fixtureOpts{native: true})
	base := strings.TrimSpace(f.git(f.repo, "rev-parse", "HEAD"))
	head := b1190Commit(f, "docs: fix", map[string]string{"CHANGELOG.md": fixtureChangelog + "\n"})
	shas := b1190Shas(f, map[string]string{base: "green", head: "pending"})
	r := b580Run(f, map[string]string{"FAKE_GH_SHAS": shas}, 0, "release", "patch", "--date", date)
	want := "ok    CI for HEAD " + head[:12] + ": docs-only since green base " + base + " (1 commit(s), CI green on the base): CHANGELOG.md (release check, HEAD " + head + ")\n"
	if r.code != 0 || !strings.Contains(r.stdout, want) {
		t.Fatalf("exit %d, want 0 and %q\nstdout %s\nstderr %s", r.code, want, r.stdout, r.stderr)
	}
}
