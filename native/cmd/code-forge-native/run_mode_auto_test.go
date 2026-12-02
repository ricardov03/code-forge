package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/jev"
)

func TestB1052CustomerBriefsAutoMode(t *testing.T) {
	for _, tc := range []struct {
		name, brief, want string
		contained         bool
	}{
		{"tiny bug", "# Cart total regression\nAn empty cart returns null. Make Cart.Total return zero and continue summing populated carts. Change cart.go and cart_test.go. TestCartTotal checks zero, one and several items. No API changes or external steps. The brief and git diff contain all decisions.", "brief", true},
		{"feature", "# Export customer activity\nAdd asynchronous CSV exports from the activity dashboard with object storage and emailed download links. Decide the queue, retention policy and cancellation behavior. The design and cross-service rollout are still unresolved.", "plan", false},
		{"migration", "# Tenant ledger migration\nMove the ledger from account IDs to tenant IDs. Backfill existing rows, deploy dual reads, compare totals, then remove the old column. Coordinate deployment and retain a rollback window.", "plan", true},
		{"configured high path", "# Correct totals\nChange internal/critical/total.go and its test to return zero for an empty list. TestTotal verifies empty and populated lists. The change is understood and resumable from its diff.", "plan", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RUN_ID", "")
			f := newStartFixture(t, "project:\n  slug: unit\nengine: harness\ntmp:\n  root: TMPROOT\nproof:\n  tiers:\n    high:\n      paths: ['internal/critical/**']\n")
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				calls++
				if !strings.Contains(string(body), strings.Split(tc.brief, "\n")[0]) {
					t.Errorf("request lacks brief: %s", body)
				}
				contained := "1"
				if !tc.contained {
					contained = "0"
				}
				io.WriteString(w, `{"answers":{"risk":{"type":"score","score":0,"probabilities":{"0":1}},"understood":{"type":"noul","noul":1},"contained":{"type":"noul","noul":`+contained+`},"resumable_from_diff":{"type":"noul","noul":1}}}`)
			}))
			defer srv.Close()
			old := b550JevOpts
			b550JevOpts = jev.Opts{URL: srv.URL}
			defer func() { b550JevOpts = old }()
			t.Setenv("CODE_FORGE_KEY_JEV", "test-key")
			b460Write(t, filepath.Join(f.repo, "task.md"), tc.brief)
			code, out, errs := runVerbCall(t, "start", "--cwd", f.repo, "--run", "auto", "--task", "task.md", "--worker-pid", strconv.Itoa(os.Getpid()))
			if code != 0 || errs != "" || !strings.Contains(out, "mode "+tc.want) || !strings.Contains(out, "auto:") {
				t.Fatalf("start = %d %q %q", code, out, errs)
			}
			record := f.read(t, "auto")
			decision, _ := record["mode_auto"].(map[string]any)
			if record["mode"] != tc.want || decision["mode"] != tc.want || decision["reason"] == nil || calls != 1 {
				t.Fatalf("record=%#v calls=%d", record, calls)
			}
			hash, _ := decision["task_sha"].(string)
			if len(hash) != 64 || decision["task"] != nil {
				t.Fatalf("task evidence = %#v", decision)
			}
			found := false
			for _, row := range f.startRows(t, "auto") {
				if row["event"] == "run.mode_auto" {
					found = true
					if row["mode"] != tc.want || row["reason"] != decision["reason"] {
						t.Fatalf("signed decision=%#v", row)
					}
				}
			}
			if !found {
				t.Fatal("missing signed run.mode_auto")
			}
		})
	}
}

func TestB1052OwnerFlagsAndFallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		mode string
		auto bool
	}{
		{"brief alias", []string{"--brief", "--task", "missing.md"}, "brief", false},
		{"plan alias", []string{"--plan", "--task", "missing.md"}, "plan", false},
		{"legacy brief", []string{"--mode", "brief", "--task", "missing.md"}, "brief", false},
		{"legacy plan", []string{"--mode", "plan", "--task", "missing.md"}, "plan", false},
		{"no task", nil, "plan", true},
		{"unreadable task", []string{"--task", "missing.md"}, "plan", true},
		{"no S1 key", []string{"--task", "task.md"}, "plan", true},
		{"oversize task", []string{"--task", "large.md"}, "plan", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RUN_ID", "")
			t.Setenv("CODE_FORGE_KEY_JEV", "")
			f := newStartFixture(t, "project:\n  slug: unit\ntmp:\n  root: TMPROOT\n")
			b460Write(t, filepath.Join(f.repo, "task.md"), "Fix the zero item cart total. TestCartTotal verifies zero.")
			b460Write(t, filepath.Join(f.repo, "large.md"), strings.Repeat("x", 65537))
			args := append([]string{"start", "--cwd", f.repo, "--run", "owner", "--worker-pid", strconv.Itoa(os.Getpid())}, tc.args...)
			code, out, errs := runVerbCall(t, args...)
			if code != 0 || errs != "" {
				t.Fatalf("start=%d %q %q", code, out, errs)
			}
			rec := f.read(t, "owner")
			if rec["mode"] != tc.mode || (rec["mode_auto"] != nil) != tc.auto || strings.Contains(out, "auto:") != tc.auto {
				t.Fatalf("record=%#v output=%q", rec, out)
			}
			for _, row := range f.startRows(t, "owner") {
				if !tc.auto && row["event"] == "run.mode_auto" {
					t.Fatal("owner decision recorded as auto")
				}
			}
		})
	}
}

func TestB1052ConflictingModeFlags(t *testing.T) {
	flags, err := runParseFlags([]string{"--brief"}, false)
	if err != nil || flags.values["mode"] != "brief" {
		t.Fatalf("valid owner flag rejected: %v %#v", err, flags)
	}
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, args := range [][]string{{"--brief", "--plan"}, {"--mode", "plan", "--brief"}, {"--brief", "--mode", "plan"}, {"--brief=yes"}, {"--plan", "--reattach", "--run", "r"}, {"--task", "a", "--reattach", "--run", "r"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			newRunFixture(t)
			code, _, _ := runVerbCall(t, append([]string{"start"}, args...)...)
			if code != 2 {
				t.Fatalf("args=%v code=%d; want usage refusal", args, code)
			}
		})
	}
}
