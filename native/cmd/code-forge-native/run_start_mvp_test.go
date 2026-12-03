package main

import (
	"github.com/ricardov03/code-forge/native/mvp"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/state"
)

func TestB840MVPStartFrozen(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newStartFixture(t, "version: 1\nproject:\n  slug: unit\nengine: solo\nproof:\n  tiers:\n    high:\n      paths: [data/**]\ntmp:\n  root: TMPROOT\n")
	code, out, errs := runVerbCall(t, "start", "--cwd", f.repo, "--run", "mvp-start", "--mode", "mvp", "--worker-pid", strconv.Itoa(os.Getpid()))
	if code != 0 || !strings.Contains(out, "mode mvp") {
		t.Fatalf("start=%d %s %s", code, out, errs)
	}
	before, err := state.ReadRun(f.home, "mvp-start")
	if err != nil {
		t.Fatal(err)
	}
	if before.Get("mode") != "mvp" || before.Get("mvp_profile") == nil {
		t.Fatalf("missing profile: %v", before)
	}
	profile := blockObject(before.Get("mvp_profile"))
	for _, key := range []string{"tests", "security", "review"} {
		if profile.Get(key) != true {
			t.Fatalf("%s disabled: %v", key, profile)
		}
	}
	if profile.Get("hand_mutations") != false {
		t.Fatal("hand mutations enabled")
	}
	for _, tc := range []struct{ file, kind, level string }{{"ui/card.go", "light", "L1"}, {"data/row.go", "code", "L2"}} {
		k, l := mvp.Select(before, []string{tc.file}, 30, "code", "L0")
		if k != tc.kind || l != tc.level {
			t.Fatalf("%s: %s %s", tc.file, k, l)
		}
	}
	rows := f.startRows(t, "mvp-start")
	found := false
	for _, r := range rows {
		if r["event"] == "run.mode" && r["mode"] == "mvp" && r["profile"] != nil {
			if !reflect.DeepEqual(r["profile"], runDeepMap(profile)) {
				t.Fatalf("signed profile differs: %v", r)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("missing signed frozen profile")
	}
}
