package main

import (
	"context"
	"fmt"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/testslot"
	"io"
	"os"
	"os/exec"
	"strconv"
)

func slotKind(all bool) string {
	if all {
		return testslot.Full
	}
	return testslot.Names
}

// runVet refuses an unspecified scope; a non-Go selection is a no-op.
func runVet(o options, pkgs []string, all bool, stdout, stderr io.Writer) int {
	if all {
		fmt.Fprintln(stderr, "cf-gotest: --vet requires selected files")
		return 2
	}
	if len(pkgs) == 0 {
		return 0
	}
	release, err := testslot.AcquireDefault(context.Background(), testslot.Request{Kind: testslot.Changed, Label: "cf-gotest vet"})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer release()
	env, cleanup, err := gates.CleanTestEnv(os.Environ())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer cleanup()
	argv := append([]string{"vet", "-p", strconv.Itoa(o.p)}, pkgs...)
	cmd := exec.Command("go", argv...)
	cmd.Dir, cmd.Env = nativeDir, testslot.HeldEnv(loadCap(goEnv(env), stdout))
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return exitCode(err, stderr)
	}
	return 0
}
