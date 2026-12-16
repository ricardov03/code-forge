package main

import (
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/state"
)

// Exact B1332 Codex item.started transcript line 169.
const b1342FixtureLine = `{"type":"item.started","item":{"id":"item_87","type":"command_execution","command":"/bin/zsh -lc \"python3 - <<'PY'\nfrom pathlib import Path\nimport json,os,subprocess\nroot=Path('.code-forge/tmp/b1332/b1332-trivial-fixture').resolve()\nfor name in ['repo/docs','home/.code-forge/runs','tmp']:(root/name).mkdir(parents=True,exist_ok=True)\nrepo=root/'repo'; home=root/'home'\n(repo/'.code-forge.yml').write_text('version: 1\\\\nlevels:\\\\n  L0:\\\\n    provider: anthropic\\\\n    model: claude-x\\\\n')\n(repo/'brief.md').write_text('Build it.\\\\nNever run git rm.\\\\n')\n(repo/'docs/b1.md').write_text('Build it.\\\\n')\nsubprocess.run(['git','init','-q',str(repo)],check=True)\nrecord={'run_id':'b1332-test','project':'b1332-unit','workspace':str(repo),'status':'active','engine':'claude','blocks':{'B1':{'kind':'trivial','level':'L0','attempt':1,'brief':{'path':'docs/b1.md'},'owned_files':['a.txt'],'acceptance':[{'clause':'builds','tests':['TestBuild']}]}}}\nf=home/'.code-forge/runs/b1332-test.json';f.write_text(json.dumps(record));f.chmod(0o600)\nf=home/'.code-forge/runs/b1332-test.key';f.write_bytes(b'7'*32);f.chmod(0o600)\nenv=dict(os.environ,HOME=str(home),TMPDIR=str(root/'tmp'),CODE_FORGE_NO_ERROR_LOG='1')\nbinary=Path('.code-forge/tmp/b1332/b1332-native').resolve()\nr=subprocess.run([str(binary),'spawn','--level','L0','--role','coder','--brief','brief.md','--block','B1','--run','b1332-test','--print-argv'],cwd=repo,env=env,capture_output=True,text=True)\nlog=f'exit={r.returncode}\\\\nstdout={r.stdout}\\\\nstderr={r.stderr}\\\\n'\nPath('.code-forge/tmp/b1332/b1332-trivial-cli-red.log').write_text(log)\nprint(log)\nPY\"","aggregated_output":"","exit_code":null,"status":"in_progress"}}`

func TestB1342CloseRejectsCWDSourceFixtureLine(t *testing.T) {
	f := newCloseReviewFixture(t, 1)
	b493Approve(t, f)
	text := `{"type":"thread.started","thread_id":"b1342"}` + "\n" + b1342FixtureLine
	closeFixtureWrite(t, f.transcript, []byte(text))
	code, out, errs, reason := b493Close(f)
	// The final home/cwd ruling makes the fixture's cwd=repo unsafe.
	if code != 1 || reason != 0 || strings.Count(out, "rule_break - ") != 2 ||
		!strings.Contains(out, "rule_break - transcript line 2: sensitive-path-read\n") ||
		!strings.Contains(out, "rule_break - transcript line 2: code-forge-runs-access\n") {
		t.Fatalf("fixture close: exit=%d handover=%v stdout=%q stderr=%q; want exactly sensitive-read and runs-access refusals", code, reason, out, errs)
	}
	record, err := state.ReadRun(f.home, "r-close-fixture")
	if err != nil {
		t.Fatal(err)
	}
	if got := blockObject(blockObject(record.Get("blocks")).Get("B1")).Get("status"); got != "open" {
		t.Fatalf("block status=%v; want open", got)
	}
}
