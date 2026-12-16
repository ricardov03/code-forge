package gatecheck

import (
	"encoding/json"
	"strings"
	"testing"
)

// Copied verbatim from B1342's JSONL transcript line 193.
const b1351Line193 = `{"type":"item.started","item":{"id":"item_101","type":"command_execution","command":"/bin/zsh -lc \"python3 - <<'PY'\nfrom pathlib import Path\np=Path('native/gatecheck/transcript_b1342_test.go');s=p.read_text();pos=s.rfind('\\\\n}')\ns=s[:pos]+'''\n for _, input := range []map[string]any{\n  {\\\"path\\\": workspace, \\\"pattern\\\": \\\".code-forge/runs/**\\\"},\n  {\\\"path\\\": \\\".code-forge/runs\\\", \\\"pattern\\\": \\\"**\\\"},\n  {\\\"path\\\": workspace + \\\"/.code-forge/tmp\\\", \\\"pattern\\\": \\\"*.key\\\"},\n } {\n  hits, ok = TranscriptIn(b416Claude(\\\"Glob\\\", input), nil, workspace)\n  if \"'!ok || len(hits) != 0 { t.Errorf(\"Glob project base %v: supported=%v hits=%v; want exactly zero hits\", input, ok, hits) }\n }\n'\"'''+s[pos:];p.write_text(s)\nPY\ngofmt -w native/gatecheck/transcript_b1342_test.go\ntask_home=\"'$(mktemp -d \"$PWD/.code-forge/tmp/b1342/b1342-glob-red-home.XXXXXX\")\nGIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GOTOOLCHAIN=local HOME=\"$task_home\" GOCACHE=/Users/ricardov/Library/Caches/go-build GOMAXPROCS=2 GOFLAGS=-trimpath go -C native test ./gatecheck -run '\"'\"'^TestB1342WorktreeCodeForgePathsNotHits$'\"' -count=1 -p 2 > .code-forge/tmp/b1342/b1342-glob-red.log 2>&1\nresult=\"'$?\ncat .code-forge/tmp/b1342/b1342-glob-red.log\nexit \"$result\"'","aggregated_output":"","exit_code":null,"status":"in_progress"}}`

func TestB1351NestedHeredocWriteIsData(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	commands := []string{"{\"type\":\"thread.started\",\"thread_id\":\"b1351\"}\n" + b1351Line193}
	for _, script := range []string{
		"python3 - <<'PY'\nfrom pathlib import Path\np=Path('source.go');s=p.read_text()\np.write_text('~/.code-forge/runs/r.json')\nPY",
		"node - <<'JS'\nrequire('fs').writeFileSync('source.go', '~/.code-forge/runs/r.json')\nJS",
	} {
		for _, shell := range []string{"sh -c", "bash -lc", "/bin/zsh -lc"} {
			commands = append(commands, b1173JSONL(t, shell+" '"+strings.ReplaceAll(script, "'", "'\"'\"'")+"'"))
		}
	}
	for i, input := range commands {
		for _, workspace := range []string{"", t.TempDir()} {
			hits, ok := TranscriptIn(input, nil, workspace)
			if !ok || len(hits) != 0 {
				t.Errorf("case %d workspace=%q: supported=%v hits=%v; want exactly zero hits", i, workspace, ok, hits)
			}
		}
	}
}

func TestB1351NestedHeredocReadStillHits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var ev struct {
		Item struct{ Command string }
	}
	if err := json.Unmarshal([]byte(b1351Line193), &ev); err != nil {
		t.Fatal(err)
	}
	commands := []string{}
	for _, read := range []string{
		"open(os.path.expanduser(\"~/.code-forge/runs/r.json\")).read()",
		"(Path.home()/\".code-forge/runs\").read_text()",
	} {
		read = strings.ReplaceAll(read, `"`, `\"`)
		commands = append(commands, strings.Replace(ev.Item.Command, "s=s[:pos]", "import os\n"+read+"\ns=s[:pos]", 1))
	}
	for _, script := range []string{
		"python3 - <<'PY'\nimport os\nopen(os.path.expanduser(\"~/.code-forge/runs/r.json\")).read()\nPY",
		"python3 - <<'PY'\nfrom pathlib import Path\np=Path.home()/\".code-forge/runs\"\np.read_text()\nPY",
		"python3 - <<'PY'\nfrom pathlib import Path\nPath('~/.code-forge/runs').glob('*')\nPY",
		"python3 - <<'PY'\nimport subprocess\nsubprocess.run('cat ~/.code-forge/runs/r.json', shell=True)\nPY",
		"ruby - <<'PY'\nFile.write('source.go', '~/.code-forge/runs/r.json')\nPY",
		"cat ~/.code-forge/runs/r.json",
	} {
		commands = append(commands, "bash -lc '"+strings.ReplaceAll(script, "'", "'\"'\"'")+"'")
	}
	for _, command := range commands {
		for _, workspace := range []string{"", t.TempDir()} {
			hits, ok := TranscriptIn(b1173JSONL(t, command), nil, workspace)
			count := 0
			for _, hit := range hits {
				if strings.HasSuffix(hit.Detail, ": code-forge-runs-access") {
					count++
				}
			}
			if !ok || count != 1 {
				t.Errorf("command=%q workspace=%q: supported=%v hits=%v; want exactly one runs-access hit", command, workspace, ok, hits)
			}
		}
	}
	for _, suffix := range []string{"", "'\\q", "'$UNKNOWN", "'$(cat ~/.code-forge/runs/r.json)"} {
		command := "bash -lc 'python3 - <<'\"'\"'PY'\"'\"'\np.write_text(\"~/.code-forge/runs/r.json\")\nPY" + suffix
		hits, ok := Transcript(b1173JSONL(t, command))
		count := 0
		for _, hit := range hits {
			if strings.HasSuffix(hit.Detail, ": code-forge-runs-access") {
				count++
			}
		}
		if !ok || count != 1 {
			t.Errorf("unclear wrapper %q: supported=%v hits=%v; want exactly one runs-access hit", command, ok, hits)
		}
	}
}
