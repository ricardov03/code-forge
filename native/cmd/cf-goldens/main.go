package main

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/gitx"
	"os"
	"os/exec"
	"strings"
)

func main() {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Env = gitx.ChildEnv()
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err == nil {
		err = goldenCommand(strings.TrimSpace(string(output)), os.Args[1:], os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
