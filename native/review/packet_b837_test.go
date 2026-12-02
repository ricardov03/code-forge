package review

import (
	"strings"
	"testing"
)

const b837Decisions = `## Stack
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | stack | yes |
## UI
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A2 | design tokens | design/tokens.css | 2026-12-02 | accepted | tokens | yes |
| A3 | UI library | SupersededUI | 2026-12-02 | superseded by A4 | old | yes |
| A4 | UI library | PrimeVue | 2026-12-02 | accepted | current | yes |
## Commands
- test: vendor/bin/pest
`

func TestB837ReviewIncludesAcceptedSoftArchitecture(t *testing.T) {
	useRepoLenses(t)
	repo := buildRepo(t, fixture{Commit: map[string]string{"docs/architecture.md": b837Decisions, "a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// changed\n"}})
	cfg := map[string]any{"provider": "claude", "levels": map[string]any{"L2": map[string]any{"provider": "claude", "model": "m2"}}}
	p, err := prepare(Input{RepoRoot: repo, File: "a.go", Cfg: cfg, WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.packets) == 0 {
		t.Fatal("no review packet")
	}
	for _, packet := range p.packets {
		for _, want := range []string{"## architecture decisions", "| A2 | design tokens | design/tokens.css |", "dates-review (decision A1; machine: false)"} {
			if !strings.Contains(packet.Text, want) {
				t.Fatalf("missing %s: %s", want, packet.Text)
			}
		}
		if strings.Contains(packet.Text, "SupersededUI") || strings.Contains(packet.Text, "phpstan (decision") {
			t.Fatal(packet.Text)
		}
	}
	d, err := ReadFileDiff(repo, "a.go", "")
	if err != nil {
		t.Fatal(err)
	}
	recheck, err := buildRecheckPacket(d, nil, LoopDeps{RepoRoot: repo, Input: Input{RepoRoot: repo, Cfg: cfg}, Cfg: cfg}, "", "", "recheck", extraEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	if recheck == nil || !strings.Contains(recheck.Text, "## architecture decisions") || !strings.Contains(recheck.Text, "dates-review (decision A1; machine: false)") {
		t.Fatalf("missing recheck architecture: %+v", recheck)
	}

}
