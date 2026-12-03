package main

import (
	"fmt"
	"github.com/ricardov03/code-forge/native/design/gallery"
	"os"
	"path/filepath"
)

// Registration in designSubs is performed by the design dispatcher owner.
func runDesignBuild(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(safeStderr, "usage: code-forge design build")
		return 2
	}
	p, err := gallery.Build(filepath.Join("design"))
	if err != nil {
		fmt.Fprintln(safeStderr, "design build:", err)
		return 1
	}
	fmt.Fprintln(safeStdout, p)
	return 0
}

var designGalleryOpener gallery.Opener = gallery.SystemOpen

func runDesignOpen(args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(safeStderr, "usage: code-forge design open [<screen>]")
		return 2
	}
	screen := ""
	if len(args) == 1 {
		screen = args[0]
	}
	if _, err := os.Stat("design/design.json"); err != nil {
		fmt.Fprintln(safeStderr, "design open:", err)
		return 1
	}
	if err := gallery.Open("design", screen, designGalleryOpener); err != nil {
		fmt.Fprintln(safeStderr, "design open:", err)
		return 1
	}
	return 0
}
