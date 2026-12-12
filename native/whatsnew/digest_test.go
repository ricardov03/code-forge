package whatsnew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

const b1308Changelog = `# Changelog
## [Unreleased]
- unreleased sentinel
## [1.2.0] — 2026-10-01
- old sentinel
## [1.4.0] — 2026-12-11
### Added
- newest sentinel
  wrapped continuation
## [1.3.0] — 2026-11-01
### Fixed
- middle sentinel
`

func TestB1308DigestRange(t *testing.T) {
	want := "# what's new in code-forge 1.2.0 → 1.4.0\n## 1.4.0 — 2026-12-11\n### Added\n- newest sentinel\n  wrapped continuation\n## 1.3.0 — 2026-11-01\n### Fixed\n- middle sentinel"
	if got := Digest([]byte(b1308Changelog), "1.2.0", "1.4.0", "CHANGELOG.md"); got != want {
		t.Fatalf("range digest:\ngot %q\nwant %q", got, want)
	}
	for _, bounds := range [][2]string{{"1.4.0", "1.4.0"}, {"1.4.0", "1.3.0"}, {"1.2.0", "invalid"}, {"1.2.0", "1.1.0"}} {
		if got := Digest([]byte(b1308Changelog), bounds[0], bounds[1], "notes"); got != "" {
			t.Errorf("bounds %v: got %q, want empty", bounds, got)
		}
	}
	semver := "## [1.9.0]\n- nine\n## [1.10.0+build.2]\n- ten\n## [1.10.0-rc.10]\n- rc ten\n## [1.10.0-rc.2]\n- rc two\n## [v1.10.1]\n- patch\n"
	got := Digest([]byte(semver), "1.9.0", "v1.10.1", "notes")
	ordered := []string{"## v1.10.1", "## 1.10.0+build.2", "## 1.10.0-rc.10", "## 1.10.0-rc.2"}
	last := -1
	for _, heading := range ordered {
		at := strings.Index(got, heading)
		if at <= last {
			t.Fatalf("semver heading %q out of order or missing in %q", heading, got)
		}
		last = at
	}
}

func TestB1308DigestNamesCommandsFlagsKeys(t *testing.T) {
	input := "## [1.4.0] — 2026-12-11\n### Fixed\n" +
		"- Use `code-forge lane ready --json` and `code-forge config fix --dry-run`; set `land.local_checks` and `worker.idle.minutes`.\n" +
		"  `code-forge lane ready` repeats --json and `land.local_checks`.\n" +
		"- Run code-forge upgrade; `e.g.` and `docs/x.md` and `README.md` are not keys.\n"
	got := Digest([]byte(input), "", "1.4.0", "notes")
	want := "# what's new in code-forge unknown → 1.4.0\n## 1.4.0 — 2026-12-11\n" +
		"commands: code-forge lane ready, code-forge config fix, code-forge upgrade\n" +
		"flags: --json, --dry-run\nconfig keys: land.local_checks, worker.idle.minutes\n" +
		strings.SplitN(input, "\n", 2)[1]
	if got != strings.TrimSuffix(want, "\n") {
		t.Fatalf("extracted names and preserved bullets:\ngot %q\nwant %q", got, want)
	}
	plain := Digest([]byte("## [1.4.0]\n- ordinary prose\n"), "", "1.4.0", "notes")
	if plain != "# what's new in code-forge unknown → 1.4.0\n## 1.4.0\n- ordinary prose" {
		t.Fatalf("unexpected name summaries for plain bullet: %q", plain)
	}
}

func TestB1308DigestCap(t *testing.T) {
	for _, input := range []string{strings.Repeat("line\n", 100), strings.Repeat("界", 3000), strings.Repeat("- "+strings.Repeat("é", 100)+"\n", 80)} {
		got := Cap(input, "CHANGELOG.md")
		lines := len(strings.Split(got, "\n"))
		t.Logf("capped bytes=%d lines=%d", len(got), lines)
		if got == "" || len(got) > 6144 || lines > 60 || !utf8.ValidString(got) || !strings.HasSuffix(got, "full notes: CHANGELOG.md") {
			t.Fatalf("invalid capped output: bytes=%d lines=%d suffix=%q", len(got), lines, got[max(0, len(got)-30):])
		}
	}
	for _, input := range []string{"", "short\n", strings.Repeat("a", 6144), strings.TrimSuffix(strings.Repeat("x\n", 60), "\n")} {
		if got := Cap(input, "notes"); got != input {
			t.Errorf("within-cap input changed: bytes=%d got bytes=%d", len(input), len(got))
		}
	}
	input := "## [1.4.0]\n" + strings.Repeat("- long bullet\n", 100)
	got := Digest([]byte(input), "", "1.4.0", "releases/CHANGELOG.md")
	if len(strings.Split(got, "\n")) != 60 || !strings.HasSuffix(got, "full notes: releases/CHANGELOG.md") {
		t.Fatalf("Digest did not apply line cap: %q", got)
	}
}

func TestB1308DigestMissingInputs(t *testing.T) {
	for _, from := range []string{"", "nonsense", "1.1.0", "01.2.0"} {
		label := from
		if label == "" {
			label = "unknown"
		}
		want := "# what's new in code-forge " + label + " → 1.4.0\n## 1.4.0 — 2026-12-11\n### Added\n- newest sentinel\n  wrapped continuation"
		if got := Digest([]byte(b1308Changelog), from, "1.4.0", "notes"); got != want {
			t.Fatalf("fallback from %q: got %q want %q", from, got, want)
		}
	}
	if got := Digest([]byte(b1308Changelog), "", "1.3.5", "notes"); !strings.Contains(got, "## 1.3.0") || strings.Contains(got, "## 1.4.0") {
		t.Fatalf("fallback must respect target: %q", got)
	}
	for _, input := range []string{"", "## [Unreleased]\n- future\n", "## [1.4.0]oops\n- malformed\n"} {
		if got := Digest([]byte(input), "", "1.4.0", "notes"); got != "" {
			t.Errorf("no releases: got %q", got)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	if got, err := DigestFile(path, "", "1.4.0"); err != nil || got != "" {
		t.Fatalf("missing file: got %q err %v", got, err)
	}
	if err := os.WriteFile(path, []byte(b1308Changelog), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := DigestFile(path, "1.2.0", "1.4.0"); err != nil || got != Digest([]byte(b1308Changelog), "1.2.0", "1.4.0", path) {
		t.Fatalf("file digest differs: %q err %v", got, err)
	}
	if _, err := DigestFile(dir, "", "1.4.0"); err == nil {
		t.Fatal("reading a directory must report an error")
	}
}
