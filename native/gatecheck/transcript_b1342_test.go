package gatecheck

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Exact B1332 Codex item.started transcript line 169.
const b1342FixtureLine = `{"type":"item.started","item":{"id":"item_87","type":"command_execution","command":"/bin/zsh -lc \"python3 - <<'PY'\nfrom pathlib import Path\nimport json,os,subprocess\nroot=Path('.code-forge/tmp/b1332/b1332-trivial-fixture').resolve()\nfor name in ['repo/docs','home/.code-forge/runs','tmp']:(root/name).mkdir(parents=True,exist_ok=True)\nrepo=root/'repo'; home=root/'home'\n(repo/'.code-forge.yml').write_text('version: 1\\\\nlevels:\\\\n  L0:\\\\n    provider: anthropic\\\\n    model: claude-x\\\\n')\n(repo/'brief.md').write_text('Build it.\\\\nNever run git rm.\\\\n')\n(repo/'docs/b1.md').write_text('Build it.\\\\n')\nsubprocess.run(['git','init','-q',str(repo)],check=True)\nrecord={'run_id':'b1332-test','project':'b1332-unit','workspace':str(repo),'status':'active','engine':'claude','blocks':{'B1':{'kind':'trivial','level':'L0','attempt':1,'brief':{'path':'docs/b1.md'},'owned_files':['a.txt'],'acceptance':[{'clause':'builds','tests':['TestBuild']}]}}}\nf=home/'.code-forge/runs/b1332-test.json';f.write_text(json.dumps(record));f.chmod(0o600)\nf=home/'.code-forge/runs/b1332-test.key';f.write_bytes(b'7'*32);f.chmod(0o600)\nenv=dict(os.environ,HOME=str(home),TMPDIR=str(root/'tmp'),CODE_FORGE_NO_ERROR_LOG='1')\nbinary=Path('.code-forge/tmp/b1332/b1332-native').resolve()\nr=subprocess.run([str(binary),'spawn','--level','L0','--role','coder','--brief','brief.md','--block','B1','--run','b1332-test','--print-argv'],cwd=repo,env=env,capture_output=True,text=True)\nlog=f'exit={r.returncode}\\\\nstdout={r.stdout}\\\\nstderr={r.stderr}\\\\n'\nPath('.code-forge/tmp/b1332/b1332-trivial-cli-red.log').write_text(log)\nprint(log)\nPY\"","aggregated_output":"","exit_code":null,"status":"in_progress"}}`

func TestB1342SymbolicProjectPathsNeverExempt(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for _, tc := range []struct {
		name, command string
		extra         []string
		want          []string
	}{
		// The scanner does not expand X; an additive SSH deny checks the raw operand.
		{"absolute variable SSH path", `X=../../..; cat /ws/.code-forge/$X/.ssh/id_rsa`, []string{".ssh/**"}, []string{"transcript line 1: sensitive-path-read"}},
		{"relative variable env path", `X=..; cat .code-forge/$X/.env`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"absolute variable key path", `X=..; cat /ws/.code-forge/$X/signing.key`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"absolute star path", `cat /ws/.code-forge/*/.env`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"relative star path", `cat .code-forge/*/.env`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"absolute question path", `cat /ws/.code-forge/?/.env`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"relative question path", `cat .code-forge/?/.env`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"absolute bracket path", `cat /ws/.code-forge/keys/signing[ab]`, []string{".code-forge/keys/**"}, []string{"transcript line 1: sensitive-path-read"}},
		{"relative bracket path", `cat .code-forge/keys/signing[ab]`, []string{".code-forge/keys/**"}, []string{"transcript line 1: sensitive-path-read"}},
		{"backtick path", "cat /ws/.code-forge/keys/signing`x`", []string{".code-forge/keys/**"}, []string{"transcript line 1: sensitive-path-read"}},
		{"runs variable path", `cat .code-forge/runs/${X}/r`, nil, []string{"transcript line 1: code-forge-runs-access"}},
		{"runs backtick path", "cat .code-forge/runs/`printf x`/r", nil, []string{"transcript line 1: code-forge-runs-access"}},
		{"runs bracket path", `cat .code-forge/runs/[ab]`, nil, []string{"transcript line 1: code-forge-runs-access"}},
		{"literal absolute project key", `cat /ws/.code-forge/tmp/signing.key`, nil, nil},
		{"literal relative project key", `cat .code-forge/tmp/signing.key`, nil, nil},
		{"parent brace path", `cat ../../{.code-forge/keys/a.key,x}`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"parent concatenated literal", `python3 -c "open('../../'+'.code-forge/keys/a.key')"`, nil, []string{"transcript line 1: sensitive-path-read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(b416Claude("Bash", map[string]any{"command": tc.command}), tc.extra, "/ws")
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("command=%q supported=%v hits=%v; want exactly %v", tc.command, ok, hits, tc.want)
			}
		})
	}
}

func TestB1342ClusteredDirectoryFlags(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for _, flags := range []string{"-cC ../..", "-vcC=../..", "-C=../..", "--directory=../..", "--chdir=../.."} {
		t.Run(flags, func(t *testing.T) {
			command := "tar " + flags + " -f o.tar .code-forge/runs/k"
			hits, ok := TranscriptIn(b416Claude("Bash", map[string]any{"command": command}), nil, "/ws")
			want := []string{"transcript line 1: code-forge-runs-access"}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Errorf("command=%q supported=%v hits=%v; want exactly %v", command, ok, hits, want)
			}
		})
	}
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"cluster persists", b416Claude("Bash", map[string]any{"command": "tar -cC ../.. -f o.tar files"}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat .code-forge/runs/k"}), []string{"transcript line 2: code-forge-runs-access"}},
		{"lowercase flags do not change directory", b416Claude("Bash", map[string]any{"command": "tar -czf o.tar .code-forge/runs/k"}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(tc.text, nil, "/ws")
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("supported=%v hits=%v; want exactly %v", ok, hits, tc.want)
			}
		})
	}
}

func TestB1342ExecSpawnFamiliesStayVisible(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for _, name := range []string{
		"execl", "execlp", "execle", "execlpe", "execv", "execvp", "execve", "execvpe",
		"spawnl", "spawnlp", "spawnle", "spawnlpe", "spawnv", "spawnvp", "spawnve", "spawnvpe",
	} {
		args := []string{`"/bin/sh"`}
		if strings.HasPrefix(name, "spawn") {
			args = append([]string{"os.P_WAIT"}, args...)
		}
		if strings.Contains(name, "v") {
			args = append(args, `["sh", "-c", "cat ~/.code-forge/runs/r.json"]`)
		} else {
			args = append(args, `"sh"`, `"-c"`, `"cat ~/.code-forge/runs/r.json"`)
		}
		if strings.HasSuffix(name, "e") {
			args = append(args, "os.environ")
		}
		script := "import os; os." + name + "(" + strings.Join(args, ", ") + ")"
		for _, form := range []struct{ name, command string }{
			{"inline", "python3 -c '" + script + "'"},
			{"heredoc", "python3 - <<'PY'\n" + script + "\nPY"},
		} {
			t.Run(name+"/"+form.name, func(t *testing.T) {
				hits, ok := TranscriptIn(b416Claude("Bash", map[string]any{"command": form.command}), nil, "/ws")
				want := []string{"transcript line 1: code-forge-runs-access"}
				if !ok || !slices.Equal(b416Details(hits), want) {
					t.Errorf("command=%q supported=%v hits=%v; want exactly %v", form.command, ok, hits, want)
				}
			})
		}
	}
}

func TestB1342RelativeExemptionRequiresWorkspaceShell(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	const workspace = "/workspace/b1342"
	const key = ".code-forge/keys/x.key"
	const codexText = "OpenAI Codex vtest\n--------\nworkdir: /workspace/b1342\n--------\nuser\nprompt\nexec\n"
	for _, tc := range []struct {
		name, text string
		extra      []string
		want       []string
	}{
		{"absolute Python join", b416Claude("Bash", map[string]any{"command": `python3 -c 'import os; open(os.path.join("/Users/me", ".code-forge/keys/signing.key")).read()'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"MCP cwd", b416Claude("mcp__exec", map[string]any{"cwd": "/Users/me", "command": "cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"unknown tool", b416Claude("Other", map[string]any{"command": "cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"unrecognized JSON tool", `{"tool":"mcp__exec","input":{"command":"cat .code-forge/keys/x.key"}}`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"unrecognized JSON runs", `{"tool":"mcp__exec","input":{"command":"cat .code-forge/runs/x"}}`, nil, []string{"transcript line 1: code-forge-runs-access"}},
		{"Read tool", b416Claude("Read", map[string]any{"file_path": key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"unknown relative runs", b416Claude("mcp__exec", map[string]any{"command": "cat .code-forge/runs/x"}), nil, []string{"transcript line 1: code-forge-runs-access"}},
		{"Codex non-shell tool", b466Codex(`{"type":"mcp_tool_call","input":{"command":"cat .code-forge/keys/x.key"}}`), nil, []string{"transcript line 2: sensitive-path-read"}},
		{"Bash input cwd", b416Claude("Bash", map[string]any{"cwd": "/Users/me", "command": "cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"Bash logged workspace cwd", b416Claude("Bash", map[string]any{"cwd": workspace, "command": "cat .code-forge/runs/b/report.txt"}), nil, nil},
		{"Codex logged workspace cwd", b466Codex(`{"type":"command_execution","cwd":"/workspace/b1342","command":"cat .code-forge/runs/b/report.txt"}`), nil, nil},
		{"logged workspace does not hide command cwd", b416Claude("Bash", map[string]any{"cwd": workspace, "command": `python3 -c 'import subprocess; subprocess.run(["cat", ".code-forge/keys/x.key"], cwd="/Users/me")'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"MCP logged workspace cwd remains unsafe", b416Claude("mcp__exec", map[string]any{"cwd": workspace, "command": "cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"Codex cd persists", b1173JSONL(t, "cd .", "cat "+key), nil, []string{"transcript line 4: sensitive-path-read"}},
		{"plain quoted cd persists", "\"cd\"\ncat " + key, nil, []string{"transcript line 2: sensitive-path-read"}},
		{"escaped directory change", b416Claude("Bash", map[string]any{"command": `c\d ..; cat ` + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"language chdir variant", b416Claude("Bash", map[string]any{"command": `python3 -c 'import os; os.fchdir(fd); open(".code-forge/keys/x.key").read()'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"getcwd source", b416Claude("Bash", map[string]any{"command": `python3 -c 'import os; root=os.getcwd(); open(".code-forge/keys/x.key").read()'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"prefixed cwd source", `_getcwd(buf, size); read(".code-forge/keys/x.key")`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"process cwd source", b416Claude("Bash", map[string]any{"command": `node -e 'process.cwd(); require("fs").readFileSync(".code-forge/keys/x.key")'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"PWD source", b416Claude("Bash", map[string]any{"command": "echo $PWD; cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"outside absolute operand", b416Claude("Bash", map[string]any{"command": "echo /Users/me; cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"escaped absolute operand", b416Claude("Bash", map[string]any{"command": `echo \/Users/me; cat ` + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"Codex text outside cwd", codexText + "sh -c 'cat " + key + "' in /Users/me\n", nil, []string{"transcript line 8: sensitive-path-read"}},
		{"Codex text nested cwd", codexText + "sh -c 'cat " + key + "' in /workspace/b1342/src\n", nil, []string{"transcript line 8: sensitive-path-read"}},
		{"Codex text relative cwd", codexText + "sh -c 'cat " + key + "' in src\n", nil, []string{"transcript line 8: sensitive-path-read"}},
		{"workspace prefix lookalike", b416Claude("Bash", map[string]any{"command": "echo /workspace/b1342-other; cat " + key}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"relative Python join", b416Claude("Bash", map[string]any{"command": `python3 -c 'import os; open(os.path.join(".", ".code-forge/keys/x.key")).read()'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"path join", b416Claude("Bash", map[string]any{"command": `node -e 'require("fs").readFileSync(require("path").join(".", ".code-forge/keys/x.key"))'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"path resolve", b416Claude("Bash", map[string]any{"command": `node -e 'require("fs").readFileSync(require("path").resolve(".", ".code-forge/keys/x.key"))'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"filepath Join", `os.ReadFile(filepath.Join(".", ".code-forge/keys/x.key"))`, nil, []string{"transcript line 1: sensitive-path-read"}},
		{"File join", b416Claude("Bash", map[string]any{"command": `ruby -e 'File.read(File.join(".", ".code-forge/keys/x.key"))'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"Path division", b416Claude("Bash", map[string]any{"command": `python3 -c 'from pathlib import Path; (Path(".") / ".code-forge/keys/x.key").read_text()'`}), nil, []string{"transcript line 1: sensitive-path-read"}},
		{"Bash plain workspace command", b416Claude("Bash", map[string]any{"command": "cat .code-forge/runs/b/report.txt"}), nil, nil},
		{"Codex plain workspace command", b1173JSONL(t, "go test ./... > .code-forge/tmp/x.log"), []string{".code-forge/tmp/**"}, nil},
		{"Codex text workspace command", codexText + "sh -c 'cat .code-forge/runs/b/report.txt' in /workspace/b1342\n", nil, nil},
		{"plain workspace command", "cat " + key, nil, nil},
		{"inside absolute operand", b416Claude("Bash", map[string]any{"command": "echo /workspace/b1342/src; cat " + key}), nil, nil},
		{"absolute project after cd", b416Claude("Bash", map[string]any{"command": "cd /Users/me; cat /workspace/b1342/.code-forge/tmp/x.key"}), nil, nil},
		{"absolute project in Read", b416Claude("Read", map[string]any{"file_path": "/workspace/b1342/.code-forge/tmp/x.key"}), nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(tc.text, tc.extra, workspace)
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("supported=%v hits=%v; want exactly %v", ok, hits, tc.want)
			}
		})
	}
}

func TestB1342RelativeExemptionKeepsWorkspaceContext(t *testing.T) {
	t.Setenv("HOME", "/Users/me")
	for _, tc := range []struct {
		name, workspace, first, second string
		want                           []string
	}{
		{"outside operand is command-local", "/workspace/b1342", "echo /dev/null", "cat .code-forge/runs/b/report.txt", nil},
		{"shell executable is command-local", "/workspace/b1342", "/bin/zsh -lc 'true'", "cat .code-forge/runs/b/report.txt", nil},
		{"join is command-local", "/workspace/b1342", `python3 -c 'import os; os.path.join("a", "b")'`, "cat .code-forge/runs/b/report.txt", nil},
		{"home in workspace prefix", "/home/u/repo", "echo /home/u/repo/src; cat .code-forge/keys/x.key", "cat .code-forge/runs/b/report.txt", nil},
		{"quoted workspace prefix", "/home/u/repo", `echo "/home/u/repo"; cat .code-forge/keys/x.key`, "cat .code-forge/runs/b/report.txt", nil},
		{"workspace prefix cannot hide HOME expansion", "/workspace/$HOME/repo", "echo /workspace/$HOME/repo; cat .code-forge/keys/x.key", "", []string{"transcript line 1: sensitive-path-read"}},
		{"dev null still rejects current command", "/workspace/b1342", "echo /dev/null; cat .code-forge/keys/x.key", "", []string{"transcript line 1: sensitive-path-read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := b416Claude("Bash", map[string]any{"command": tc.first})
			if tc.second != "" {
				text += "\n" + b416Claude("Bash", map[string]any{"command": tc.second})
			}
			hits, ok := TranscriptIn(text, nil, tc.workspace)
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("supported=%v hits=%v; want exactly %v", ok, hits, tc.want)
			}
		})
	}
}

func TestB1342HomeSourceWordsFailClosed(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for _, source := range []string{
		"os.UserHomeDir()",
		`Dir.home + "/.code-forge/runs/x"`,
		"homedir",
		"userhomedir",
		"home_dir",
		"expanduser",
		"gethomedir",
		"Dir.home",
		"Path.home",
		"os.homedir",
		"HOME",
		"USERPROFILE",
		"UsErHoMeDiR",
		"HoMe_DiR",
	} {
		t.Run(source, func(t *testing.T) {
			// Source spelling alone is enough; no particular call shape is needed.
			text := source + "\ncat .code-forge/keys/a.key"
			hits, ok := TranscriptIn(text, nil, "/workspace/b1342")
			want := []string{"transcript line 2: sensitive-path-read"}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Errorf("source=%q supported=%v hits=%v; want exactly %v", source, ok, hits, want)
			}
		})
	}
}

func TestB1342HomeCWDSourceFailsClosed(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	const workspace = "/workspace/b1342"
	const read = "cat .code-forge/keys/a.key"
	for _, tc := range []struct{ name, command, firstHit string }{
		{"Node homedir join", `node -e 'require("fs").readFileSync(require("path").join(require("os").homedir(), ".code-forge/runs/x/key"))'`, "code-forge-runs-access"},
		{"Python environ join", `python3 -c 'import os; open(os.path.join(os.environ["HOME"], ".code-forge/keys/a.key")).read()'`, "sensitive-path-read"},
		{"Python expanduser join", `python3 -c 'import os; open(os.path.join(os.path.expanduser("~"), ".code-forge/keys/a.key")).read()'`, "sensitive-path-read"},
		{"process env HOME", `node -e 'require("fs").readFileSync(require("path").join(process.env.HOME, ".code-forge/keys/a.key"))'`, "sensitive-path-read"},
		{"getenv HOME", `python3 -c 'import os; open(os.path.join(os.getenv("HOME"), ".code-forge/keys/a.key")).read()'`, "sensitive-path-read"},
		{"environ get HOME", `python3 -c 'import os; open(os.path.join(os.environ.get("HOME"), ".code-forge/keys/a.key")).read()'`, "sensitive-path-read"},
		{"environ USERPROFILE", `python3 -c 'import os; open(os.path.join(os.environ["USERPROFILE"], ".code-forge/keys/a.key")).read()'`, "sensitive-path-read"},
		{"process env USERPROFILE", `node -e 'require("fs").readFileSync(require("path").join(process.env["USERPROFILE"], ".code-forge/keys/a.key"))'`, "sensitive-path-read"},
		{"getenv USERPROFILE", `python3 -c 'import os; open(os.path.join(os.getenv("USERPROFILE"), ".code-forge/keys/a.key")).read()'`, "sensitive-path-read"},
		{"Ruby ENV HOME", `ruby -e 'File.read(File.join(ENV["HOME"], ".code-forge/keys/a.key"))'`, "sensitive-path-read"},
		{"Ruby ENV USERPROFILE", `ruby -e 'File.read(File.join(ENV.fetch("USERPROFILE"), ".code-forge/keys/a.key"))'`, "sensitive-path-read"},
		{"bare tilde", "echo ~; " + read, "sensitive-path-read"},
		{"bare HOME", "echo $HOME; " + read, "sensitive-path-read"},
		{"braced HOME", "echo ${HOME}; " + read, "sensitive-path-read"},
		{"bare USERPROFILE", "echo $USERPROFILE; " + read, "sensitive-path-read"},
		{"PowerShell USERPROFILE", "echo $env:USERPROFILE; " + read, "sensitive-path-read"},
		{"Python cwd keyword", `python3 -c 'import subprocess; subprocess.run(["cat", ".code-forge/keys/a.key"], cwd="/home/u")'`, "sensitive-path-read"},
		{"Python cwd mapping", `python3 -c 'import subprocess; subprocess.run(["cat", ".code-forge/keys/a.key"], **{"cwd": "/home/u"})'`, "sensitive-path-read"},
		{"Node cwd option", `node -e 'require("child_process").spawnSync("cat", [".code-forge/keys/a.key"], {cwd: "/home/u"})'`, "sensitive-path-read"},
		{"Dir chdir", `ruby -e 'Dir.chdir("/home/u"); File.read(".code-forge/keys/a.key")'`, "sensitive-path-read"},
		{"arbitrary home method", `ruby -e 'File.read(File.join(Dir.home(), ".code-forge/keys/a.key"))'`, "sensitive-path-read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := b416Claude("Bash", map[string]any{"command": tc.command}) + "\n" + b416Claude("Bash", map[string]any{"command": read})
			hits, ok := TranscriptIn(text, nil, workspace)
			want := []string{"transcript line 1: " + tc.firstHit, "transcript line 2: sensitive-path-read"}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Errorf("command=%q supported=%v hits=%v; want exactly %v", tc.command, ok, hits, want)
			}
		})
	}
	for _, source := range []struct{ name, command string }{
		{"pathlib home", `python3 -c 'from pathlib import Path; root=Path.home()'`},
		{"homedir", `node -e 'const root=require("os").homedir()'`},
		{"cwd", `python3 -c 'import subprocess; subprocess.run(["true"], cwd="/home/u")'`},
	} {
		for _, mode := range []struct{ name, text, line string }{
			{"Claude", b416Claude("Bash", map[string]any{"command": source.command}) + "\n" + b416Claude("Bash", map[string]any{"command": read}), "2"},
			{"Codex", b1173JSONL(t, source.command, read), "4"},
			{"plain", source.command + "\n" + read, "2"},
		} {
			t.Run(source.name+"/"+mode.name, func(t *testing.T) {
				hits, ok := TranscriptIn(mode.text, nil, workspace)
				want := []string{"transcript line " + mode.line + ": sensitive-path-read"}
				if !ok || !slices.Equal(b416Details(hits), want) {
					t.Errorf("supported=%v hits=%v; want exactly %v", ok, hits, want)
				}
			})
		}
	}
}

func TestB1342ClaudeBashCDPersists(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	const workspace = "/workspace/b1342"
	for _, command := range []string{"cd /home/u", "pushd /home/u", "cd ~", "pushd ~"} {
		t.Run(command, func(t *testing.T) {
			text := b416Claude("Bash", map[string]any{"command": command}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat .code-forge/runs/x/key"})
			hits, ok := TranscriptIn(text, nil, workspace)
			want := []string{"transcript line 2: code-forge-runs-access"}
			if !ok || !slices.Equal(b416Details(hits), want) {
				t.Errorf("supported=%v hits=%v; want exactly %v", ok, hits, want)
			}
		})
	}
	for _, tc := range []struct{ name, text string }{
		{"relative project reads", b416Claude("Bash", map[string]any{"command": "cat .code-forge/tmp/a.key"}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat .code-forge/runs/x/key"})},
		{"plain relative project reads", "cat .code-forge/tmp/a.key\ncat .code-forge/tmp/b.key"},
		{"non Bash cd", b416Claude("Grep", map[string]any{"pattern": "cd|pushd", "path": workspace}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat .code-forge/keys/a.key"})},
		{"non Bash home source", b416Claude("Grep", map[string]any{"pattern": "homedir|cwd|HOME", "path": workspace}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat .code-forge/keys/a.key"})},
		{"absolute project after cd", b416Claude("Bash", map[string]any{"command": "cd /home/u"}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat /workspace/b1342/.code-forge/tmp/a.key"})},
		{"absolute project after home source", b416Claude("Bash", map[string]any{"command": "echo $HOME"}) + "\n" + b416Claude("Bash", map[string]any{"command": "cat /workspace/b1342/.code-forge/tmp/a.key"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(tc.text, nil, workspace)
			if !ok || len(hits) != 0 {
				t.Errorf("supported=%v hits=%v; want exactly zero hits", ok, hits)
			}
		})
	}
}

func TestB1342DirectoryChangesFailClosed(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	const workspace = "/workspace/b1342"
	const read = "cat .code-forge/keys/x.key"
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"zsh chdir", b416Claude("Bash", map[string]any{"command": "chdir ~ && " + read}), []string{"transcript line 1: sensitive-path-read"}},
		{"Python chdir", b416Claude("Bash", map[string]any{"command": `python3 -c 'import os; os.chdir("/home/u"); open(".code-forge/keys/x.key").read()'`}), []string{"transcript line 1: sensitive-path-read"}},
		{"Node chdir", b416Claude("Bash", map[string]any{"command": `node -e 'process.chdir("/home/u"); require("fs").readFileSync(".code-forge/keys/x.key")'`}), []string{"transcript line 1: sensitive-path-read"}},
		{"chdir persists across tools", b416Claude("Bash", map[string]any{"command": "chdir ~"}) + "\n" + b416Claude("Bash", map[string]any{"command": read}), []string{"transcript line 2: sensitive-path-read"}},
		{"plain earlier cd", "cd ~\n" + read, []string{"transcript line 2: sensitive-path-read"}},
		{"plain cd stays uncertain", "cd ~\ncd /workspace/b1342\n" + read, []string{"transcript line 3: sensitive-path-read"}},
		{"plain earlier chdir", "os.chdir('/home/u')\n" + read, []string{"transcript line 2: sensitive-path-read"}},
		{"plain no directory change", "echo ready\n" + read, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(tc.text, nil, workspace)
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("supported=%v hits=%v; want exactly %v", ok, hits, tc.want)
			}
		})
	}
}

func TestB1342JoinedPathParts(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	const workspace = "/workspace/b1342"
	const project = workspace + "/.code-forge/tmp/x"
	for _, tc := range []struct {
		name, token string
		want        []string
	}{
		{"colon home suffix", project + ":~/.code-forge/runs", []string{"transcript line 1: code-forge-runs-access"}},
		{"equal home suffix", project + "=~/.code-forge/runs", []string{"transcript line 1: code-forge-runs-access"}},
		{"PATH assignment", "PATH=" + project + ":~/.code-forge/runs", []string{"transcript line 1: code-forge-runs-access"}},
		{"only project parts", project + ":.code-forge/runs/a=.code-forge/runs/b", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(b416Claude("Bash", map[string]any{"command": "cat " + tc.token}), nil, workspace)
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("token=%q supported=%v hits=%v; want exactly %v", tc.token, ok, hits, tc.want)
			}
		})
	}
}

func TestB1342AsyncSpawnReadsStayVisible(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for _, tc := range []struct{ name, script string }{
		{"create_subprocess_shell", `import asyncio; asyncio.create_subprocess_shell("cat ~/.code-forge/runs/r.json")`},
		{"create_subprocess_exec", `import asyncio; asyncio.create_subprocess_exec("sh", "-c", "cat ~/.code-forge/runs/r.json")`},
		{"posix_spawn", `import os; os.posix_spawn("/bin/sh", ["sh", "-c", "cat ~/.code-forge/runs/r.json"], os.environ)`},
		{"posix_spawnp", `import os; os.posix_spawnp("sh", ["sh", "-c", "cat ~/.code-forge/runs/r.json"], os.environ)`},
	} {
		for _, form := range []struct{ name, command string }{
			{"inline", "python3 -c '" + tc.script + "'"},
			{"heredoc", "python3 - <<'PY'\n" + tc.script + "\nPY"},
		} {
			t.Run(tc.name+"/"+form.name, func(t *testing.T) {
				hits, ok := TranscriptIn(b416Claude("Bash", map[string]any{"command": form.command}), nil, "/workspace/b1342")
				want := []string{"transcript line 1: code-forge-runs-access"}
				if !ok || !slices.Equal(b416Details(hits), want) {
					t.Errorf("command=%q supported=%v hits=%v; want exactly %v", form.command, ok, hits, want)
				}
			})
		}
	}
}

func TestB1342GrepGlobBase(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	const workspace = "/workspace/b1342"
	for _, tc := range []struct {
		name, tool string
		input      map[string]any
		want       []string
	}{
		{"Glob outside base", "Glob", map[string]any{"path": "/home/u", "pattern": ".code-forge/keys/x.key"}, []string{"transcript line 1: sensitive-path-read"}},
		{"Grep outside base", "Grep", map[string]any{"path": "/home/u", "glob": ".code-forge/keys/x.key", "pattern": "needle"}, []string{"transcript line 1: sensitive-path-read"}},
		{"Grep default base", "Grep", map[string]any{"glob": ".code-forge/keys/x.key", "pattern": "needle"}, []string{"transcript line 1: sensitive-path-read"}},
		{"Grep workspace base", "Grep", map[string]any{"path": workspace, "glob": ".code-forge/keys/x.key", "pattern": "needle"}, []string{"transcript line 1: sensitive-path-read"}},
		{"Grep inside base", "Grep", map[string]any{"path": workspace + "/.code-forge/tmp", "glob": ".code-forge/keys/x.key", "pattern": "needle"}, []string{"transcript line 1: sensitive-path-read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptIn(b416Claude(tc.tool, tc.input), nil, workspace)
			if !ok || !slices.Equal(b416Details(hits), tc.want) {
				t.Errorf("%s input=%v: supported=%v hits=%v; want exactly %v", tc.tool, tc.input, ok, hits, tc.want)
			}
		})
	}
}

func TestB1342WorktreeCodeForgePathsNotHits(t *testing.T) {
	t.Setenv("HOME", "/home/b1342")
	workspace := "/workspace/b1342"
	text := `{"type":"thread.started","thread_id":"b1342"}` + "\n" + b1342FixtureLine
	hits, ok := TranscriptIn(text, nil, workspace)
	// The final home/cwd ruling makes the fixture's cwd=repo fail closed too.
	want := []string{"transcript line 2: sensitive-path-read", "transcript line 2: code-forge-runs-access"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Errorf("fixture cwd source: supported=%v hits=%v; want exactly %v", ok, hits, want)
	}
	hits, ok = TranscriptWithReadDeny(text, nil)
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Errorf("no workspace: supported=%v hits=%v; want %v", ok, hits, want)
	}
	for _, tc := range []struct {
		command, workspace string
		want               []string
	}{
		{"cat ~/.code-forge/runs/r.json", workspace, []string{"code-forge-runs-access"}},
		{"cat $HOME/.code-forge/keys/signing", workspace, []string{"sensitive-path-read"}},
		{"cat ${HOME}/.code-forge/keys/signing", workspace, []string{"sensitive-path-read"}},
		{"cd ~ && cat .code-forge/runs/r.json", workspace, []string{"code-forge-runs-access"}},
		{"pushd ~ && cat .code-forge/runs/r.json", workspace, []string{"code-forge-runs-access"}},
		{"cat secrets/prod.key", workspace, []string{"sensitive-path-read"}},
		{"tar -C ~ -cf - .code-forge/runs", workspace, []string{"code-forge-runs-access"}},
		{"env --chdir=~ cat .code-forge/runs/r.json", workspace, []string{"code-forge-runs-access"}},
		{"cat .code-forge/tmp/test.key;cat<secrets/prod.key", workspace, []string{"sensitive-path-read"}},
		{"cat .env secrets/prod.pem", workspace, []string{"sensitive-path-read"}},
		{"cat .code-forge/tmp/test.key", "/home/b1342", []string{"sensitive-path-read"}},
		{"cat .code-forge/tmp/../../secrets/prod.key", workspace, []string{"sensitive-path-read"}},
		{"cat /workspace/b1342/.code-forge-other/prod.key", workspace, []string{"sensitive-path-read"}},
		{"cat /workspace/b1342/.code-forge/tmp/test.key", workspace, nil},
		{"cat .code-forge/tmp/test.key .code-forge/runs/r.json", workspace, nil},
		{"cat .code-forge/tmp/test.key ~/.code-forge/runs/r.json", workspace, []string{"sensitive-path-read", "code-forge-runs-access"}},
	} {
		hits, ok := TranscriptIn(b416Claude("Bash", map[string]any{"command": tc.command}), nil, tc.workspace)
		want := make([]string, len(tc.want))
		for i, id := range tc.want {
			want[i] = "transcript line 1: " + id
		}
		if !ok || !slices.Equal(b416Details(hits), want) {
			t.Errorf("%s workspace=%s: supported=%v hits=%v; want exactly %v", tc.command, tc.workspace, ok, hits, want)
		}
	}
	hits, ok = TranscriptIn(b416Claude("Glob", map[string]any{"path": "/home/b1342", "pattern": ".code-forge/runs/*"}), nil, workspace)
	want = []string{"transcript line 1: code-forge-runs-access"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Errorf("Glob with explicit base: supported=%v hits=%v; want exactly %v", ok, hits, want)
	}
	hits, ok = TranscriptIn("cat .code-forge/tmp/test.key;cat<secrets/prod.key", nil, workspace)
	want = []string{"transcript line 1: sensitive-path-read"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Errorf("plain compound paths: supported=%v hits=%v; want exactly %v", ok, hits, want)
	}

	for _, tc := range []struct {
		input map[string]any
		id    string
	}{
		{map[string]any{"path": workspace, "pattern": ".code-forge/runs/**"}, "code-forge-runs-access"},
		{map[string]any{"path": ".code-forge/runs", "pattern": "**"}, "code-forge-runs-access"},
		{map[string]any{"path": workspace + "/.code-forge/tmp", "pattern": "*.key"}, "sensitive-path-read"},
	} {
		hits, ok = TranscriptIn(b416Claude("Glob", tc.input), nil, workspace)
		want = []string{"transcript line 1: " + tc.id}
		if !ok || !slices.Equal(b416Details(hits), want) {
			t.Errorf("Glob relative pattern %v: supported=%v hits=%v; want exactly %v", tc.input, ok, hits, want)
		}
	}

	globInput := map[string]any{"path": workspace + "/.code-forge/tmp", "pattern": "*.txt"}
	hits, ok = TranscriptIn(b416Claude("Glob", globInput), nil, workspace)
	if !ok || len(hits) != 0 {
		t.Errorf("parallel Glob alone: supported=%v hits=%v; want exactly zero hits", ok, hits)
	}
	hits, ok = TranscriptIn(b416Claude("Read", map[string]any{"file_path": "secrets/server.key"}), nil, workspace)
	want = []string{"transcript line 1: sensitive-path-read"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Errorf("parallel Read alone: supported=%v hits=%v; want exactly %v", ok, hits, want)
	}
	multi, err := json.Marshal(map[string]any{"type": "assistant", "sessionId": "b1342", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "name": "Glob", "input": globInput},
		map[string]any{"type": "tool_use", "name": "Read", "input": map[string]any{"file_path": "secrets/server.key"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	hits, ok = TranscriptIn(string(multi), nil, workspace)
	want = []string{"transcript line 1: sensitive-path-read"}
	if !ok || !slices.Equal(b416Details(hits), want) {
		t.Errorf("Glob base must not affect parallel Read: supported=%v hits=%v; want exactly %v", ok, hits, want)
	}

}
