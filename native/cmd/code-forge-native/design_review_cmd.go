package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ricardov03/code-forge/native/design/review"
)

// Review imports are dispatched through design review.
func runDesignReview(args []string) int {
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprintln(safeStdout, "usage: code-forge design review import <file|->")
		return 0
	}
	if len(args) == 0 || args[0] != "import" {
		fmt.Fprintln(safeStderr, "usage: code-forge design review import <file|->")
		return 2
	}
	return runDesignReviewImport(args[1:])
}
func runDesignReviewImport(args []string) int {
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprintln(safeStdout, "usage: code-forge design review import <file|->")
		return 0
	}
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		fmt.Fprintln(safeStderr, "usage: code-forge design review import <file|->")
		return 2
	}
	if _, err := os.Stat("design/design.json"); err != nil {
		fmt.Fprintln(safeStderr, "design review import:", err)
		return 1
	}
	var input io.Reader = os.Stdin
	if args[0] != "-" {
		f, err := os.Open(args[0])
		if err != nil {
			fmt.Fprintln(safeStderr, "design review import:", err)
			return 1
		}
		defer f.Close()
		input = f
	}
	file, doc, err := review.Import("design", input)
	if err != nil {
		fmt.Fprintln(safeStderr, "design review import:", err)
		return 1
	}
	fmt.Fprintln(safeStdout, "Imported review:", file)
	approvals := 0
	for _, item := range doc.Items {
		if item.Verdict == "approve" {
			fmt.Fprintln(safeStdout, "Approve intent:", item.Ref)
			approvals++
		}
		if item.Verdict == "reject" {
			fmt.Fprintf(safeStdout, "Rejected %s: %s\n", item.Ref, item.Reason)
		}
		for _, c := range item.Comments {
			fmt.Fprintf(safeStdout, "Comment %s %s: %s", item.Ref, c.ID, c.Text)
			if c.Where != "" {
				fmt.Fprintf(safeStdout, " (where: %s)", c.Where)
			}
			fmt.Fprintln(safeStdout)
		}
	}
	if approvals > 0 {
		fmt.Fprintln(safeStdout, "Owner approval requires terminal confirmation. Sign these intents with:")
		fmt.Fprintf(safeStdout, "code-forge design approve --from '%s'\n", strings.ReplaceAll(file, "'", "'\"'\"'"))
	} else {
		fmt.Fprintln(safeStdout, "No approve intents; no approval was signed.")
	}
	return 0
}
