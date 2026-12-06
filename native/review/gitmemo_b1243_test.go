package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// b1243Git puts a logging git wrapper first on PATH and returns the log path.
// Every git the review code runs from now on is one line: its argv.
func b1243Git(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "git.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// b1243Calls counts the logged git calls equal to argv, then clears the log.
func b1243Calls(t *testing.T, log, argv string) int {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if line == argv {
			n++
		}
	}
	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return n
}

// b1243Run runs git in repo with the review env (no global config).
func b1243Run(t *testing.T, repo string, ok []int, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = repo
	cmd.Env = reviewGitEnv()
	out, err := cmd.Output()
	if err != nil {
		code := -1
		if e, isExit := err.(*exec.ExitError); isExit {
			code = e.ExitCode()
		}
		for _, c := range ok {
			if c == code {
				return string(out)
			}
		}
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func b1243Head(t *testing.T, repo string) string {
	t.Helper()
	return strings.TrimSpace(b1243Run(t, repo, nil, "rev-parse", "HEAD"))
}

func b1243Write(t *testing.T, repo, file, text string) {
	t.Helper()
	full := filepath.Join(repo, file)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func b1243Diff(t *testing.T, repo, file, base string) *FileDiff {
	t.Helper()
	d, err := ReadFileDiff(repo, file, base)
	if err != nil {
		t.Fatalf("ReadFileDiff(%s, %s): %v", file, base, err)
	}
	return d
}

const b1243Moved = `func Moved(values []int) int {
	total := 0
	for _, value := range values {
		total += value * 2
	}
	return total + len(values)
}
`

// b1243Snapshot is everything prepare built for one file that reaches a
// reviewer or decides the review: the diff, the packets, the early result,
// the result head and the moved-code section.
func b1243Snapshot(t *testing.T, in Input) []any {
	t.Helper()
	p, err := prepare(in)
	if err != nil {
		t.Fatalf("prepare(%s): %v", in.File, err)
	}
	packets := []Packet{}
	for _, pk := range p.packets {
		packets = append(packets, *pk)
	}
	return []any{*p.diff, packets, p.early, p.head, p.extras.movedOf(nil)}
}

// Clause 2: the packets of every file of a block with new, changed and moved
// code are byte-identical when the git reads are not shared (a config
// include makes a repository unshareable), shared on a cold store and shared
// on a warm one; and the warm build reads no peer diff, index listing or
// file diff from git again.
func TestB1243PacketsSameWithSharing(t *testing.T) {
	useRepoLenses(t)
	repo := buildRepo(t, fixture{
		Commit: map[string]string{
			"a.go":     "package a\n\n" + b1243Moved + "\nfunc Kept() int { return 1 }\n",
			"c.go":     "package a\n\nfunc C() string { return \"c\" }\n",
			"doc.md":   "# Doc\n\nText.\n",
			"other.go": "package a\n\nfunc Other() int { return 2 }\n",
		},
		After: map[string]string{
			"a.go":   "package a\n\nfunc Kept() int { return 1 }\n",
			"c.go":   "package a\n\nfunc C() string { return \"changed\" + Other2() }\n\nfunc Other2() string { return \"x\" }\n",
			"n.go":   "package a\n\n" + b1243Moved,
			"doc.md": "# Doc\n\nText, changed.\n",
		},
	})
	base := b1243Head(t, repo)
	files := []string{"a.go", "c.go", "doc.md", "n.go"}
	cfg := map[string]any{"provider": "claude", "levels": map[string]any{"L2": map[string]any{"provider": "claude", "model": "m2"}}}
	build := func() map[string][]any {
		out := map[string][]any{}
		for _, f := range files {
			out[f] = b1243Snapshot(t, Input{RepoRoot: repo, File: f, Base: base, Cfg: cfg, WorkDir: t.TempDir(), Peers: files, HasPeerDiffs: true, ChangedFiles: files})
		}
		return out
	}
	log := b1243Git(t)
	sharedKinds := func() int {
		data, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		n := 0
		for _, line := range strings.Split(string(data), "\n") {
			if line == "ls-files -z" || strings.HasPrefix(line, "ls-files -z -- ") || strings.Contains(line, "--no-index -- /dev/null ") ||
				strings.HasPrefix(line, "diff --no-color --no-ext-diff "+base+" -- ") || strings.Contains(line, " --no-renames "+base+" -- ") {
				n++
			}
		}
		if err := os.WriteFile(log, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return n
	}

	config := filepath.Join(repo, ".git", "config")
	plain, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "empty.inc"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(append([]byte{}, plain...), "[include]\n\tpath = empty.inc\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	sharedKinds()
	unshared := build()
	unsharedReads := sharedKinds()
	second := build()
	secondReads := sharedKinds()
	if err := os.WriteFile(config, plain, 0o644); err != nil {
		t.Fatal(err)
	}
	cold := build()
	coldReads := sharedKinds()
	warm := build()
	warmReads := sharedKinds()

	for _, f := range []string{"a.go", "n.go"} {
		if moved, _ := unshared[f][4].(string); !strings.Contains(moved, mvHead) {
			t.Fatalf("the fixture must carry a moved-code section for %s; got %q", f, moved)
		}
	}
	for _, f := range files {
		for name, got := range map[string][]any{"unshared again": second[f], "shared cold": cold[f], "shared warm": warm[f]} {
			if !reflect.DeepEqual(unshared[f], got) {
				t.Errorf("%s: the %s build differs from the unshared build\nunshared: %#v\n%s: %#v", f, name, unshared[f], name, got)
			}
		}
	}
	if unsharedReads == 0 || secondReads != unsharedReads {
		t.Fatalf("an unshareable repository must read git each build: first %d reads, second %d", unsharedReads, secondReads)
	}
	if coldReads == 0 {
		t.Fatalf("the cold shared build read no peer diff, index listing or file diff from git: the store was not cold")
	}
	if warmReads != 0 {
		t.Fatalf("the warm build read git %d times for peer diffs, index listings or file diffs; the unshared build read %d, want 0", warmReads, unsharedReads)
	}
}

// Clause 3: a changed file content (same size) and a changed file mode miss
// the shared diff: each read equals what git says now.
func TestB1243ChangedFileMisses(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// changed\n"}})
	base := b1243Head(t, repo)
	log := b1243Git(t)
	argv := "diff --no-color --no-ext-diff " + base + " -- a.go"
	first := b1243Diff(t, repo, "a.go", base)
	b1243Calls(t, log, argv)
	again := b1243Diff(t, repo, "a.go", base)
	if n := b1243Calls(t, log, argv); n != 0 || !reflect.DeepEqual(first, again) {
		t.Fatalf("an unchanged file must reuse the shared diff: %d git diff calls (want 0), same result %v", n, reflect.DeepEqual(first, again))
	}
	b1243Write(t, repo, "a.go", "package a\n// chAnged\n")
	edited := b1243Diff(t, repo, "a.go", base)
	if n := b1243Calls(t, log, argv); n != 1 {
		t.Fatalf("changed content ran git diff %d times, want 1", n)
	}
	if want := b1243Run(t, repo, nil, "diff", "--no-color", "--no-ext-diff", base, "--", "a.go"); edited.DiffText != want || !strings.Contains(edited.DiffText, "+// chAnged") {
		t.Fatalf("changed content gave a stale diff:\n%s\nwant:\n%s", edited.DiffText, want)
	}
	if err := os.Chmod(filepath.Join(repo, "a.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	moded := b1243Diff(t, repo, "a.go", base)
	if want := b1243Run(t, repo, nil, "diff", "--no-color", "--no-ext-diff", base, "--", "a.go"); moded.DiffText != want || !strings.Contains(moded.DiffText, "new mode 100755") {
		t.Fatalf("a changed mode gave a stale diff:\n%s\nwant:\n%s", moded.DiffText, want)
	}
}

// Clause 3: another base sha misses the shared diff; a base that is not a
// full sha (HEAD) is never shared.
func TestB1243ChangedBaseMisses(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// two\n"}})
	first := b1243Head(t, repo)
	b1243Run(t, repo, nil, "commit", "-q", "-am", "two")
	second := b1243Head(t, repo)
	b1243Write(t, repo, "a.go", "package a\n// two\n// three\n")
	log := b1243Git(t)
	argv := func(base string) string { return "diff --no-color --no-ext-diff " + base + " -- a.go" }
	one := b1243Diff(t, repo, "a.go", first)
	b1243Diff(t, repo, "a.go", first)
	if n := b1243Calls(t, log, argv(first)); n != 1 {
		t.Fatalf("two reads at one base sha ran git diff %d times, want 1", n)
	}
	two := b1243Diff(t, repo, "a.go", second)
	if n := b1243Calls(t, log, argv(second)); n != 1 {
		t.Fatalf("a new base sha ran git diff %d times, want 1", n)
	}
	if want := b1243Run(t, repo, nil, "diff", "--no-color", "--no-ext-diff", second, "--", "a.go"); two.DiffText != want || two.DiffText == one.DiffText {
		t.Fatalf("the second base gave a stale diff:\n%s\nwant:\n%s", two.DiffText, want)
	}
	b1243Diff(t, repo, "a.go", "HEAD")
	b1243Diff(t, repo, "a.go", "HEAD")
	if n := b1243Calls(t, log, argv("HEAD")); n != 2 {
		t.Fatalf("two reads at base HEAD ran git diff %d times, want 2 (a ref is never shared)", n)
	}
}

// Clause 3: a changed index misses the shared reads: a new file that is
// then staged turns from kind new into kind tracked with git's diff.
func TestB1243ChangedIndexMisses(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "package a\n"}, After: map[string]string{"n.go": "package a\n\nconst N = 1\n"}})
	base := b1243Head(t, repo)
	log := b1243Git(t)
	listed := "ls-files -z -- n.go"
	fresh := b1243Diff(t, repo, "n.go", base)
	b1243Calls(t, log, listed)
	again := b1243Diff(t, repo, "n.go", base)
	if n := b1243Calls(t, log, listed); n != 0 || fresh.Kind != "new" || again.Kind != "new" {
		t.Fatalf("an unchanged index must reuse the shared listing: %d ls-files calls (want 0), kinds %s and %s (want new)", n, fresh.Kind, again.Kind)
	}
	b1243Run(t, repo, nil, "add", "--", "n.go")
	staged := b1243Diff(t, repo, "n.go", base)
	if n := b1243Calls(t, log, listed); n != 1 {
		t.Fatalf("a changed index ran ls-files %d times, want 1", n)
	}
	if want := b1243Run(t, repo, nil, "diff", "--no-color", "--no-ext-diff", base, "--", "n.go"); staged.Kind != "tracked" || staged.DiffText != want {
		t.Fatalf("a staged file read as kind %s with diff:\n%s\nwant kind tracked and:\n%s", staged.Kind, staged.DiffText, want)
	}
}

// Clause 3: the peer reads of moved-code detection (ls-tree at the base sha
// and check-ignore of the untracked peers) run once for a repeated ticket,
// and a new ignore rule for a peer misses the shared check-ignore.
func TestB1243ChangedIgnoreMisses(t *testing.T) {
	repo := buildRepo(t, fixture{Commit: map[string]string{"a.go": "package a\n"}, After: map[string]string{"a.go": "package a\n// a\n"}})
	base := b1243Head(t, repo)
	b1243Write(t, repo, "n.go", "package a\n\nfunc moved() int {\n\treturn 1\n}\n")
	log := b1243Git(t)
	peers := func() []string {
		got, err := readPeerDiffs(repo, base, "a.go", []string{"a.go", "n.go"})
		if err != nil {
			t.Fatal(err)
		}
		files := []string{}
		for _, p := range got {
			files = append(files, p.file)
		}
		return files
	}
	tree := "-c core.quotePath=false ls-tree -r -z --name-only " + base + " -- a.go n.go"
	ignore := "check-ignore -z --stdin"
	first := peers()
	if n := b1243Calls(t, log, tree); n != 1 {
		t.Fatalf("the first peer read ran %q %d times, want 1", tree, n)
	}
	b1243Write(t, repo, "x.txt", "unrelated\n")
	again := peers()
	if !reflect.DeepEqual(first, []string{"n.go"}) || !reflect.DeepEqual(again, first) {
		t.Fatalf("peers = %v then %v, want [n.go] twice", first, again)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), tree+"\n") + strings.Count(string(data), ignore+"\n"); n != 0 {
		t.Fatalf("a repeated ticket ran %d peer ls-tree/check-ignore calls, want 0\n%s", n, data)
	}
	b1243Calls(t, log, ignore)
	b1243Write(t, repo, ".gitignore", "n.go\n")
	ignored := peers()
	if n := b1243Calls(t, log, ignore); n != 1 {
		t.Fatalf("a new .gitignore ran check-ignore %d times, want 1", n)
	}
	if len(ignored) != 0 {
		t.Fatalf("an ignored peer is still read: %v", ignored)
	}
}

// Fix round 1: the moved-code peer reads that list paths (ls-tree at the
// base, the tracked peer diff and check-ignore of the untracked peers) run
// once per block snapshot, not once per ticket: every ticket of a 4-file
// block asks the same block-wide question and keeps its own peers. Each
// ticket's peer diffs equal the ones read with sharing off.
func TestB1243PeerListsOncePerBlock(t *testing.T) {
	repo := buildRepo(t, fixture{
		Commit: map[string]string{"a.go": "package a\n\n" + b1243Moved, "b.go": "package a\n\nfunc B() int { return 2 }\n"},
		After: map[string]string{
			"a.go": "package a\n",
			"b.go": "package a\n\nfunc B() int { return 3 }\n",
			"n.go": "package a\n\n" + b1243Moved,
			"m.go": "package a\n\nfunc M() int { return 4 }\n",
		},
	})
	base := b1243Head(t, repo)
	files := []string{"a.go", "b.go", "m.go", "n.go"}
	block := func() map[string][]mvPeerDiff {
		out := map[string][]mvPeerDiff{}
		for _, f := range files {
			got, err := readPeerDiffs(repo, base, f, files)
			if err != nil {
				t.Fatalf("readPeerDiffs(%s): %v", f, err)
			}
			out[f] = got
		}
		return out
	}
	config := filepath.Join(repo, ".git", "config")
	plain, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "empty.inc"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(append([]byte{}, plain...), "[include]\n\tpath = empty.inc\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	unshared := block()
	if err := os.WriteFile(config, plain, 0o644); err != nil {
		t.Fatal(err)
	}
	log := b1243Git(t)
	shared := block()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "-c core.quotePath=false ls-tree -r -z --name-only "+base+" -- "):
			count["ls-tree"]++
		case strings.HasPrefix(line, "-c core.quotePath=false -c diff.noprefix=false") && strings.Contains(line, " --no-renames "+base+" -- "):
			count["tracked diff"]++
		case line == "check-ignore -z --stdin":
			count["check-ignore"]++
		}
	}
	for _, kind := range []string{"ls-tree", "tracked diff", "check-ignore"} {
		if count[kind] != 1 {
			t.Errorf("4 tickets of one block ran the peer %s %d times, want 1\n%s", kind, count[kind], data)
		}
	}
	for _, f := range files {
		if !reflect.DeepEqual(unshared[f], shared[f]) {
			t.Errorf("%s: shared peer diffs differ from unshared\nunshared: %#v\nshared: %#v", f, unshared[f], shared[f])
		}
		for _, p := range shared[f] {
			if p.file == f {
				t.Errorf("%s: its own file came back as a peer", f)
			}
		}
	}
	if len(unshared["a.go"]) != 3 {
		t.Fatalf("a.go must read 3 peer diffs (b.go tracked, m.go and n.go new); got %#v", unshared["a.go"])
	}
}

// Fix round 2: once a block is known, each ticket's own ls-files and diff
// come from one block-wide `ls-files -z -- <block>` and one
// `diff --no-renames <base> -- <block>`, each run once per block snapshot.
// Six tickets of a block of staged changes used to run six of each (the
// block is known here from the unshared build, so no ticket reads its own
// file). Every ticket's packets equal the ones built with sharing off.
func TestB1243PacketReadsOncePerBlock(t *testing.T) {
	useRepoLenses(t)
	commit, after := map[string]string{}, map[string]string{}
	files := []string{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		f := "src/" + n + ".go"
		files = append(files, f)
		commit[f] = "package src\n\nfunc " + strings.ToUpper(n) + "() int { return 1 }\n"
		after[f] = "package src\n\nfunc " + strings.ToUpper(n) + "() int { return 2 }\n"
	}
	repo := buildRepo(t, fixture{Commit: commit, After: after})
	base := b1243Head(t, repo)
	b1243Run(t, repo, nil, append([]string{"add", "--"}, files...)...)
	cfg := map[string]any{"provider": "claude", "levels": map[string]any{"L2": map[string]any{"provider": "claude", "model": "m2"}}}
	build := func() map[string][]any {
		out := map[string][]any{}
		for _, f := range files {
			out[f] = b1243Snapshot(t, Input{RepoRoot: repo, File: f, Base: base, Cfg: cfg, WorkDir: t.TempDir(), Peers: files, HasPeerDiffs: true, ChangedFiles: files})
		}
		return out
	}
	config := filepath.Join(repo, ".git", "config")
	plain, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "empty.inc"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(append([]byte{}, plain...), "[include]\n\tpath = empty.inc\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	unshared := build()
	if err := os.WriteFile(config, plain, 0o644); err != nil {
		t.Fatal(err)
	}
	log := b1243Git(t)
	shared := build()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(files, " ")
	blockList, blockDiff := "ls-files -z -- "+joined, "diff --no-color --no-ext-diff --no-renames "+base+" -- "+joined
	count := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case line == blockList:
			count["block ls-files"]++
		case line == blockDiff:
			count["block diff"]++
		case strings.HasPrefix(line, "ls-files -z -- "):
			count["own ls-files"]++
		case strings.HasPrefix(line, "diff --no-color --no-ext-diff "+base+" -- "):
			count["own diff"]++
		}
	}
	want := map[string]int{"block ls-files": 1, "block diff": 1}
	if !reflect.DeepEqual(count, want) {
		t.Errorf("6 tickets of one block ran %v, want %v\n%s", count, want, data)
	}
	for _, f := range files {
		if diff := unshared[f][0].(FileDiff); diff.Kind != "tracked" || !strings.Contains(diff.DiffText, "+func ") {
			t.Fatalf("%s: the fixture must give a tracked change; got kind %q diff %q", f, diff.Kind, diff.DiffText)
		}
		if !reflect.DeepEqual(unshared[f], shared[f]) {
			t.Errorf("%s: shared packets differ from unshared\nunshared: %#v\nshared: %#v", f, unshared[f], shared[f])
		}
	}
}
