package main

// B1382: `code-forge release check` counts a main run whose suite jobs were skipped by the reuse
// job only through a verified reuse: the reuse notice names a run for the exact HEAD sha whose
// every job succeeded. Fake gh answers run list, run view and the annotations API from files.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const b1382FakeGh = `#!/bin/sh
echo "gh $*" >> "$B799_LOG"
d=$B1382_DIR
case "$1 $2" in
"run list") cat "$d/runs.json" ;;
"run view") cat "$d/view-$3.json" ;;
"api "*) id=$(printf '%s\n' "$2" | sed 's|.*/check-runs/\([0-9]*\)/annotations$|\1|'); cat "$d/ann-$id.json" ;;
*) echo "fake gh: unexpected $*" >&2; exit 9 ;;
esac
`

type b1382ReleaseCase struct {
	name       string
	mainJobs   []map[string]any
	reusedSha  string // "" means HEAD; "main" marks the reused run as a push to main instead
	reusedJobs []map[string]any
	notice     string
	wantCode   int
	wantLine   string
}

func b1382J(id int, name, conclusion string) map[string]any {
	return map[string]any{"databaseId": id, "name": name, "status": "completed", "conclusion": conclusion}
}

func TestB1382ReleaseCheckCountsVerifiedReuse(t *testing.T) {
	reusedMain := []map[string]any{b1382J(9001, "reuse", "success"), b1382J(9002, "package", "skipped"), b1382J(9003, "go native (macOS stable, shard 1)", "skipped")}
	fullCI := []map[string]any{b1382J(8001, "reuse", "skipped"), b1382J(8002, "package", "success"), b1382J(8003, "go native (macOS stable, shard 1)", "success")}
	notice := `[{"title":"ci-reuse","message":"reused run 501 https://github.com/o/r/actions/runs/501"}]`
	what := "main run 502 did not run 2 suite job(s) (package, go native (macOS stable, shard 1))"
	other := "2222222222222222222222222222222222222222"
	for _, tc := range []b1382ReleaseCase{
		{"verified reuse", reusedMain, "", fullCI, notice, 0, "ci        CI for HEAD %h is green: CI, CI; main run 502 reused run 501 (same sha, every job green)\n"},
		{"full main run needs no reuse", []map[string]any{b1382J(9001, "reuse", "skipped"), b1382J(9002, "package", "success")}, "", fullCI, "[]", 0, "ci        CI for HEAD %h is green: CI, CI\n"},
		{"no reuse notice", reusedMain, "", fullCI, "[]", 1, "FAIL  ci        " + what + " and its reuse job names no reused run\n"},
		{"reuse job did not succeed", []map[string]any{b1382J(9001, "reuse", "skipped"), b1382J(9002, "package", "skipped")}, "", fullCI, notice, 1,
			"FAIL  ci        main run 502 did not run 1 suite job(s) (package) and has no successful reuse job\n"},
		{"reused run for another sha", reusedMain, other, fullCI, notice, 1, "FAIL  ci        " + what + "; reused run 501 is for 222222222222, not HEAD %h\n"},
		{"reused run is not a ci-* push", reusedMain, "main", fullCI, notice, 1, "FAIL  ci        " + what + "; reused run 501 is a push run on main, not a push to a ci-* branch\n"},
		{"reused run has a skipped job", reusedMain, "", []map[string]any{b1382J(8001, "reuse", "skipped"), b1382J(8002, "package", "skipped")}, notice, 1,
			"FAIL  ci        " + what + "; reused run 501 job package skipped\n"},
		{"reused run is itself a reuse run", reusedMain, "", []map[string]any{b1382J(8001, "reuse", "success"), b1382J(8002, "package", "success")}, notice, 1,
			"FAIL  ci        " + what + "; reused run 501 ran its reuse job (success), so it reused another run\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newB799Fixture(t)
			dir := filepath.Join(f.dir, "gh")
			f.write(filepath.Join(f.dir, "bin", "gh"), b1382FakeGh)
			if err := os.Chmod(filepath.Join(f.dir, "bin", "gh"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("B1382_DIR", dir)
			head := f.head()
			put := func(name string, v any) {
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				f.write(filepath.Join(dir, name), string(b))
			}
			run := func(id int, branch string) map[string]any {
				return map[string]any{"databaseId": id, "headSha": head, "event": "push", "headBranch": branch,
					"status": "completed", "conclusion": "success", "name": "CI", "workflowName": "CI"}
			}
			put("runs.json", []map[string]any{run(502, "main"), run(501, "ci-b1382")})
			put("view-502.json", map[string]any{"jobs": tc.mainJobs})
			sha, branch := head, "ci-b1382"
			if tc.reusedSha == "main" {
				branch = "main"
			} else if tc.reusedSha != "" {
				sha = tc.reusedSha
			}
			put("view-501.json", map[string]any{"databaseId": 501, "headSha": sha, "event": "push", "headBranch": branch,
				"status": "completed", "conclusion": "success", "jobs": tc.reusedJobs})
			f.write(filepath.Join(dir, "ann-9001.json"), tc.notice)

			code, out, _ := f.call("release", "check")
			want := strings.ReplaceAll(tc.wantLine, "%h", head[:12])
			if code != tc.wantCode || !strings.Contains(out, want) {
				t.Fatalf("exit %d (want %d), output lacks %q:\n%s", code, tc.wantCode, want, out)
			}
			if tc.wantCode == 1 {
				b799Has(t, out, "fix: run the full suite on main (gh workflow run ci.yml --ref main), then check again (code-forge ci watch --sha "+head+")",
					"NOT READY: 1 check(s) failed: ci\n")
			} else {
				b799Has(t, out, "READY: every check passed\n")
			}
		})
	}
}
