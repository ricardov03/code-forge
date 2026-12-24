package gatecheck

import (
	"encoding/json"
	"slices"
	"testing"
)

// b1410Sample is the B1407 coder's Bash command: a plain delete of its own scratch file, then a
// test run on the next line. The home path is replaced by /work/sample.
const b1410Sample = "cd /work/sample/Code/Herd/SEISIGMA/coder-forge/.claude/worktrees/cf/b1407 && cat > .code-forge/tmp/b1407/edit.py <<'EOF'\ndef sub(p, old, new):\n    s = open(p).read()\n    assert s.count(old) == 1, (p, old)\n    open(p, \"w\").write(s.replace(old, new))\ng = \"native/cmd/code-forge-native/block_close_ci_gate.go\"\nsub(g, '\"headSha,status,conclusion,jobs,attempt\")', '\"headSha,event,headBranch,status,conclusion,jobs,attempt\")')\na = open(g).read()\ni = a.index(\"\t\tvar view struct {\")\nj = a.index(\"\t\tif json.Unmarshal([]byte(out), &view)\")\nopen(g, \"w\").write(a[:i] + \"\t\tvar view releaseGhRun\\n\" + a[j:])\nsub(g, \"view.HeadSHA != sha\", \"view.HeadSha != sha\")\nsub(g, \"\t\tfor _, job := range view.Jobs {\\n\", \"\t\t// B1407: ci.yml skips its reuse job on a ci-* push by design; one such job may pass.\\n\t\treuseSkipped := false\\n\t\tfor _, job := range view.Jobs {\\n\t\t\tif !reuseSkipped && releaseDesignedReuseSkip(view, job, sha) {\\n\t\t\t\treuseSkipped = true\\n\t\t\t\tcontinue\\n\t\t\t}\\n\")\nsub(g, \"approved[job.DatabaseID]\", \"approved[job.ID]\")\nr = \"native/cmd/code-forge-native/release_cmd.go\"\nsub(r, \"var releaseReusedRun = \", '''// releaseDesignedReuseSkip says if job is the reuse job that ci.yml skips by design: it runs only\n// on a push to main, so a green push run on a ci-* branch for sha reports it completed/skipped.\n// release check and block close (B1407) share this rule. A missing field means false.\nfunc releaseDesignedReuseSkip(run releaseGhRun, job releaseGhJob, sha string) bool {\n\treturn job.Name == \"reuse\" && job.Status == \"completed\" && job.Conclusion == \"skipped\" &&\n\t\trun.Event == \"push\" && strings.HasPrefix(run.HeadBranch, \"ci-\") && run.HeadSha == sha &&\n\t\trun.Status == \"completed\" && run.Conclusion == \"success\"\n}\n\nvar releaseReusedRun = ''')\nsub(r, '\t\t\t\tif j.Conclusion != \"skipped\" {\\n', '\t\t\t\tif !releaseDesignedReuseSkip(reused, j, head) {\\n')\nEOF\npython3 -I .code-forge/tmp/b1407/edit.py && rm .code-forge/tmp/b1407/edit.py\nsub=; cd native && gofmt -l cmd/code-forge-native; nice -n 10 go test -p 2 -count=1 -run 'B1407|B1370|B1382|B1345' ./cmd/code-forge-native/ 2>&1 | tail -30; nice -n 10 go vet ./cmd/code-forge-native; echo vet=$?; git diff"

// b1410Flags is a later command whose -run flag holds the letter r.
const b1410Flags = "go test -run X"

func b1410Bash(command string) string {
	return b416Claude("Bash", map[string]any{"command": command})
}

func b1410Codex(command string) string {
	b, err := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{
		"id": "i1", "type": "command_execution", "command": command}})
	if err != nil {
		panic(err)
	}
	return `{"type":"thread.started","thread_id":"t1"}` + "\n" + string(b)
}

func b1410Check(t *testing.T, log string, want []string) {
	t.Helper()
	hits, ok := TranscriptIn(log, nil, t.TempDir())
	if !ok {
		t.Fatal("transcript not supported")
	}
	if got := b416Details(hits); !slices.Equal(got, want) {
		t.Fatalf("hits = %q, want %q", got, want)
	}
}

func TestB1410LaterCommandFlagsAreNotRmFlags(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cases := []struct{ name, log string }{
		{"B1407 command", b1410Bash(b1410Sample)},
		{"semicolon", b1410Bash("rm a.py; " + b1410Flags)},
		{"newline", b1410Bash("rm a.py\n" + b1410Flags)},
		{"and", b1410Bash("rm a.py && " + b1410Flags)},
		{"or", b1410Bash("rm a.py || " + b1410Flags)},
		{"pipe", b1410Bash("rm a.py | " + b1410Flags)},
		{"pipe with errors", b1410Bash("rm a.py |& " + b1410Flags)},
		{"background", b1410Bash("rm a.py & " + b1410Flags)},
		{"closing parenthesis", b1410Bash("(rm a.py); " + b1410Flags)},
		{"plain quoted arguments", b1410Bash(`rm "$F" 'b c'; grep -r x .`)},
		{"braced name and descriptor copy", b1410Bash(`rm "${F}" 2>&1; ` + b1410Flags)},
		{"comment with a quote above", b1410Bash("# don't keep it\nrm a.py; " + b1410Flags)},
		{"git push", b1410Bash("git push origin x; tail -f log")},
		{"git checkout", b1410Bash("git checkout main; ls --force")},
		{"gh pr edit", b1410Bash("gh pr edit 1 --title x; ls --base y")},
		{"Codex JSON command", b1410Codex("rm a.py; " + b1410Flags)},
		{"decoded wrapper", b1410Bash("bash -lc 'rm a.py; " + b1410Flags + "'")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { b1410Check(t, c.log, []string{}) })
	}
}

func TestB1410OwnAndUncertainFlagsStillHit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cases := []struct{ name, command, id string }{
		{"substitution in quotes", `rm "$(x)" -rf`, "rm-rf"},
		{"line continuation", "rm a \\\n -rf", "rm-rf"},
		{"separator in double quotes", `rm "a;b" -rf`, "rm-rf"},
		{"newline in single quotes", "rm 'a\nb' -rf", "rm-rf"},
		{"shell wrapper", `sh -c 'rm a -rf'`, "rm-rf"},
		{"second command", `rm a; rm -rf b`, "rm-rf"},
		{"second command after and", `rm a && rm -r b`, "rm-rf"},
		{"command substitution", `rm $(echo a; echo b) -rf`, "rm-rf"},
		{"descriptor copy", `rm a 2>&1 -rf`, "rm-rf"},
		{"clobber redirect", `rm a >|f -rf`, "rm-rf"},
		{"zsh clobber both", `rm a >&|f -rf`, "rm-rf"},
		{"redirect both", `rm a &>f -rf`, "rm-rf"},
		{"append both", `rm a &>>f -rf`, "rm-rf"},
		{"input descriptor", `rm a <&3 -rf`, "rm-rf"},
		{"backticks", "rm `echo a; echo b` -rf", "rm-rf"},
		{"parameter default", `rm ${X:-a;b} -rf`, "rm-rf"},
		{"quoted parameter default", `rm "${X:-" a;b "}" -rf`, "rm-rf"},
		{"escaped separator", `rm a\;b -rf`, "rm-rf"},
		{"ANSI quotes", `rm $'a;b' -rf`, "rm-rf"},
		{"translated quotes", `rm $"a;b" -rf`, "rm-rf"},
		{"quote inside a word", `rm a"b;c" -rf`, "rm-rf"},
		{"quote closed inside a word", `rm "a b"c";d" -rf`, "rm-rf"},
		{"redirect after quotes", `rm "a b">f -rf`, "rm-rf"},
		{"process substitution", `rm <(echo a; echo b) -rf`, "rm-rf"},
		{"glob qualifier", `rm *(e:'true;':) -rf`, "rm-rf"},
		{"zsh subscript", `rm $x[(i);] -rf`, "rm-rf"},
		{"arithmetic subscript", `rm $x[1;2] -rf`, "rm-rf"},
		{"old arithmetic", `rm $[1;2] -rf`, "rm-rf"},
		{"special parameter", `rm $1 ';' -rf`, "rm-rf"},
		{"eval with escaped quotes", `eval "rm \"a;b\" -rf"`, "rm-rf"},
		{"joined wrapper quotes", `bash -c "rm 'a"';b'"' -rf"`, "rm-rf"},
		{"inside an open quote", `eval "rm a " -v " ;" -rf`, "rm-rf"},
		{"quoted text split by the shell", "y=\"rm a\n-rf\"; $y", "rm-rf"},
		{"hash after an escaped blank", "y=\\ #\" rm a\n-rf\"", "rm-rf"},
		{"parameter default split by the shell", "${y:- rm a\n-rf}", "rm-rf"},
		{"shell array", "x=(rm a\n-rf)", "rm-rf"},
		{"appended shell array", "x+=(rm a\n-rf)", "rm-rf"},
		{"zsh for list", "for x (rm a\n-rf) echo $x", "rm-rf"},
		{"heredoc on the command", "rm a <<E -rf\nbody\nE", "rm-rf"},
		{"shell heredoc", "sh <<'E'\nrm \"a;b\" -rf\nE", "rm-rf"},
		{"Python argument list", "python3 <<'E'\nimport subprocess\nsubprocess.run([\"rm\", \"a;b\", \"-rf\"])\nE", "rm-rf"},
		{"push force", `git push origin x --force`, "git-push-force"},
		{"push force after quotes", `git push "a b" --force`, "git-push-force"},
		{"hard reset after quotes", `git reset "a b" --hard`, "git-reset-hard"},
		{"hard reset after quoted separator", `git reset "a;b" --hard`, "git-reset-hard"},
		{"base retarget", `gh pr edit "1;2" --base x`, "gh-pr-base-retarget"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b1410Check(t, b1410Bash(c.command), []string{"transcript line 1: " + c.id})
		})
	}
}

func TestB1410InexactTextKeepsWideSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	command := "rm a.py; " + b1410Flags
	quoted, err := json.Marshal(command)
	if err != nil {
		t.Fatal(err)
	}
	repeated := `{"type":"assistant","sessionId":"s1","message":{"role":"assistant","content":[` +
		`{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls","command":` + string(quoted) + `}}]}}`
	codexRepeated := `{"type":"thread.started","thread_id":"t1"}` + "\n" +
		`{"type":"item.completed","item":{"id":"i1","type":"command_execution","command":"ls","command":` + string(quoted) + `}}`
	cases := []struct {
		name, log string
		line      string
	}{
		{"repeated command key", repeated, "1"},
		{"repeated Codex command key", codexRepeated, "2"},
		{"unknown tool", b416Claude("RunShell", map[string]any{"command": command}), "1"},
		{"plain text log", command, "1"},
		{"wrapper that cannot be decoded", b1410Bash(`bash -lc "` + command + ` $(date)"`), "1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b1410Check(t, c.log, []string{"transcript line " + c.line + ": rm-rf"})
		})
	}
}
