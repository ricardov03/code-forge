package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/redgreen"
	"github.com/ricardov03/code-forge/native/testslot"
)

// One slot covers stub preparation and both sides, including dependency export
// data needed to infer a new variable's type. Nothing compiles outside it.
func redgreenSides(base, tip, pkg string, names []string, temp string) (redgreen.Result, bool, redgreen.Result, *redgreen.Stubs, string) {
	invalid := redgreen.Result{Invalid: "error"}
	release, err := testslot.AcquireDefault(context.Background(), testslot.Request{Kind: testslot.Names, Label: "cf-redgreen"})
	if err != nil {
		return invalid, false, invalid, nil, err.Error()
	}
	defer release()
	build, err := os.MkdirTemp(temp, "compiled-")
	if err != nil {
		return invalid, false, invalid, nil, err.Error()
	}
	defer os.RemoveAll(build)
	stubs, err := redgreen.Prepare(base, tip, pkg)
	stubError := ""
	if err != nil {
		if err.Error() != "no added API used by the test" {
			stubError = err.Error()
		}
	} else {
		defer stubs.Cleanup()
	}
	baseResult, clean := redgreenGoResultIn(base, pkg, names, filepath.Join(build, "base.test"))
	tipResult, _ := redgreenGoResultIn(tip, pkg, names, filepath.Join(build, "tip.test"))
	return baseResult, clean, tipResult, stubs, stubError
}

// redgreenGoResult supports direct runner checks as well as the proof loop.
func redgreenGoResult(dir, pkg string, names []string) (redgreen.Result, bool) {
	release, err := testslot.AcquireDefault(context.Background(), testslot.Request{Kind: testslot.Names, Label: "cf-redgreen"})
	if err != nil {
		return redgreen.Result{Invalid: "error"}, false
	}
	defer release()
	build, err := os.MkdirTemp("", "cf-redgreen-build-")
	if err != nil {
		return redgreen.Result{Invalid: "error"}, false
	}
	defer os.RemoveAll(build)
	return redgreenGoResultIn(dir, pkg, names, filepath.Join(build, "pkg.test"))
}

// Compile once without an implicit vet pass. test2json runs the resulting test
// binary by name from its package directory, preserving Go's event classifier.
func redgreenGoResultIn(dir, pkg string, names []string, binary string) (redgreen.Result, bool) {
	env, cleanup, err := gates.CleanTestEnv(os.Environ())
	if err != nil {
		return redgreen.Result{Invalid: "error"}, false
	}
	defer cleanup()
	if err := os.MkdirAll(filepath.Join(dir, ".code-forge"), 0700); err != nil {
		return redgreen.Result{Invalid: "error"}, false
	}
	home, err := os.MkdirTemp(filepath.Join(dir, ".code-forge"), "redgreen-home-")
	if err != nil {
		return redgreen.Result{Invalid: "error"}, false
	}
	defer os.RemoveAll(home)
	child := []string{}
	for _, kv := range env {
		if !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "CODE_FORGE_RUN_ID=") {
			child = append(child, kv)
		}
	}
	child = redgreen.GoEnv(testslot.HeldEnv(append(child, "HOME="+home)))
	build := exec.Command("go", "test", "-c", "-vet=off", "-trimpath", "-p", "2", "-o", binary, pkg)
	build.Dir, build.Env = dir, child
	if err := build.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			return redgreen.Result{Invalid: "compile"}, false
		}
		return redgreen.Result{Invalid: "error"}, false
	}
	cmd := exec.Command("go", "tool", "test2json", "-t", "-p", pkg, binary, "-test.v=test2json", "-test.count=1", "-test.timeout=75m", "-test.run=^("+strings.Join(names, "|")+")$")
	cmd.Dir = filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(pkg, "./")))
	cmd.Env = child
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err = cmd.Run()
	_, exited := err.(*exec.ExitError)
	return redgreen.Read(out.String(), stderr.String(), names, err != nil && !exited), err == nil
}
