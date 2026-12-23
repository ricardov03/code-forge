package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B1393: `status` without --run also lists the runs of the other checkouts
// (main and linked worktrees) of the same repository, at the same project
// folder. Real repository, real `git worktree add`, temp HOME.

// b1393Fixture commits a project at the top of the repository and one in
// apps/api, so every linked worktree has both.
func b1393Fixture(t *testing.T) (home, ws string) {
	t.Helper()
	home, ws = b452StatusFixture(t)
	t.Setenv("CODE_FORGE_NO_ERROR_LOG", "1")
	for _, dir := range []string{"apps/api", "apps/web"} {
		b452Write(t, filepath.Join(ws, dir, ".code-forge.yml"), "version: 1\nbudget:\n  usd: 5\n")
	}
	b460Git(t, ws, "add", ".")
	b460Git(t, ws, "commit", "-qm", "base")
	return home, ws
}

func b1393Worktree(t *testing.T, ws, name string) string {
	t.Helper()
	tree := filepath.Join(t.TempDir(), name)
	b460Git(t, ws, "worktree", "add", "-q", "--detach", tree, "HEAD")
	return tree
}

func b1393Run(t *testing.T, home, id, workspace, status, started string) {
	t.Helper()
	b452Record(t, home, id, map[string]any{"run_id": id, "workspace": workspace, "project": "proj", "status": status, "started_at": started, "blocks": map[string]any{}})
}

func b1393Line(id, worktree string) string {
	line := "run " + id + " · active · plan · spent $0.00 of $5.00"
	if worktree != "" {
		line += " · worktree " + worktree
	}
	return line + "\n"
}

func b1393JSON(id, worktree string) string {
	doc := `{"run_id":"` + id + `","status":"active","mode":"plan","spent_usd":0,"unknown_usd_sessions":0,"budget_usd":5,"blocks":[],"more":0,"closed":0,"stopped":0`
	if worktree != "" {
		doc += `,"worktree":"` + worktree + `"`
	}
	return doc + "}"
}

func b1393Status(t *testing.T, dir, want string, args ...string) {
	t.Helper()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	code, out, errText := runCaptured(t, append([]string{"status"}, args...)...)
	if code != 0 || out != want || errText != "" {
		t.Errorf("status %v in %s: code=%d\nstdout=%q\nwant  =%q\nstderr=%q", args, dir, code, out, want, errText)
	}
}

func TestB1393StatusListsLinkedWorktreeRuns(t *testing.T) {
	home, ws := b1393Fixture(t)
	one, two := b1393Worktree(t, ws, "one"), b1393Worktree(t, ws, "two")
	// The checkout's own runs are the oldest: they still come first.
	b1393Run(t, home, "r-main-old", ws, "active", "2026-01-01T00:00:00Z")
	b1393Run(t, home, "r-main-new", ws, "active", "2026-01-02T00:00:00Z")
	b1393Run(t, home, "r-one", one, "active", "2026-01-03T00:00:00Z")
	b1393Run(t, home, "r-two", two, "active", "2026-01-04T00:00:00Z")

	b1393Status(t, ws, strings.Join([]string{b1393Line("r-main-new", ""), b1393Line("r-main-old", ""), b1393Line("r-two", two), b1393Line("r-one", one)}, "\n"))
	b1393Status(t, ws, `{"runs":[`+strings.Join([]string{b1393JSON("r-main-new", ""), b1393JSON("r-main-old", ""), b1393JSON("r-two", two), b1393JSON("r-one", one)}, ",")+"]}\n", "--json")
	b1393Status(t, one, strings.Join([]string{b1393Line("r-one", ""), b1393Line("r-two", two), b1393Line("r-main-new", ws), b1393Line("r-main-old", ws)}, "\n"))
}

func TestB1393StatusHidesUnrelatedRuns(t *testing.T) {
	home, ws := b1393Fixture(t)
	seen, removed, broken := b1393Worktree(t, ws, "seen"), b1393Worktree(t, ws, "removed"), b1393Worktree(t, ws, "broken")
	other := t.TempDir()
	b460Git(t, other, "init", "-q")
	b452Write(t, filepath.Join(other, ".code-forge.yml"), "version: 1\n")
	b1393Run(t, home, "r-own", ws, "active", "2026-01-01T00:00:00Z")
	b1393Run(t, home, "r-seen", seen, "active", "2026-01-02T00:00:00Z")
	b1393Run(t, home, "r-other-repo", other, "active", "2026-01-03T00:00:00Z")
	b1393Run(t, home, "r-api", filepath.Join(seen, "apps", "api"), "active", "2026-01-04T00:00:00Z")
	b1393Run(t, home, "r-ended", seen, "ended", "2026-01-05T00:00:00Z")
	b1393Run(t, home, "r-removed", removed, "active", "2026-01-06T00:00:00Z")
	b1393Run(t, home, "r-broken", broken, "active", "2026-01-07T00:00:00Z")
	b460Git(t, ws, "worktree", "remove", "--force", removed)
	// The folder stays, its git dir does not.
	b452Write(t, filepath.Join(broken, ".git"), "gitdir: "+filepath.Join(other, "gone")+"\n")

	b1393Status(t, ws, b1393Line("r-own", "")+"\n"+b1393Line("r-seen", seen))
	// A project in a subfolder sees only the same subfolder of other checkouts.
	api := filepath.Join(seen, "apps", "api")
	b1393Status(t, filepath.Join(ws, "apps", "api"), b1393Line("r-api", api))
	b1393Status(t, filepath.Join(ws, "apps", "web"), "no active run\n")
}
