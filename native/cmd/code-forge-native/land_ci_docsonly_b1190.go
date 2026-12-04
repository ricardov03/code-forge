package main

import (
	"errors"

	"github.com/ricardov03/code-forge/native/docsonly"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/releasecheck"
)

// B1190: a tip (or base) with no CI run yet, or with runs still going and
// none red, passes the CI gate when every commit since its nearest ancestor
// with a green CI run changes docs files only (docsonly.IsDocsPath). The
// note names the green base and the docs files; ok is false when the old
// rule (a green run of the exact sha) applies.
func landCIDocsOnly(land map[string]any, main, sha, what string) (note string, ok bool) {
	git := func(args ...string) (string, error) { return gitx.Run(main, args...) }
	probe := func(parent string) (docsonly.State, string, error) {
		runs, running, red, err := landCIPoll(land, main, parent)
		switch {
		case err != "":
			return docsonly.None, "", errors.New(err)
		case len(red) > 0:
			return docsonly.Red, red[0].Name + ": " + red[0].Conclusion, nil
		case len(runs) == 0 || len(running) > 0:
			return docsonly.None, "no green run", nil
		}
		return docsonly.Green, "green", nil
	}
	found := docsonly.FindChecked(git, probe, sha, releasecheck.DocsChecks)
	if found.Base == "" {
		return "", false
	}
	return "ci: " + found.Note(what+" "+landCIShort(sha)), true
}
