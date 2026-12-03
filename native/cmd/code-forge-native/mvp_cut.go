package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/mvp"
)

const mvpCutUsage = "usage: code-forge mvp cut --plan <plan> [--hours 24] [--coders 4] [--out plans/<slug>/mvp-scope.md] [--json]\n"

func init() { mvpSubs["cut"] = runMVPCut }
func runMVPCut(args []string) int {
	fail := func(err error) int { fmt.Fprintln(safeStderr, "mvp cut:", err); return 1 }
	usage := func() int { fmt.Fprint(safeStderr, mvpCutUsage); return 2 }
	values := map[string]string{"--hours": "24", "--coders": "4"}
	asJSON := false
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if len(args) == 1 && metaIsHelp(a) {
			fmt.Fprint(safeStdout, mvpCutUsage)
			return 0
		}
		if seen[a] {
			return usage()
		}
		seen[a] = true
		if a == "--json" {
			asJSON = true
			continue
		}
		switch a {
		case "--plan", "--hours", "--coders", "--out":
		default:
			return usage()
		}
		i++
		if i >= len(args) || strings.HasPrefix(args[i], "--") {
			return usage()
		}
		values[a] = args[i]
	}
	if values["--plan"] == "" {
		return usage()
	}
	hours, err := strconv.ParseFloat(values["--hours"], 64)
	if err != nil {
		return usage()
	}
	coders, err := strconv.Atoi(values["--coders"])
	if err != nil {
		return usage()
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	root := config.ProjectRootFor(cwd)
	cfg, _, err := config.LoadOrdered(root)
	if err != nil {
		return fail(err)
	}
	slug := planSlugFor(cfg, root)
	planPath := values["--plan"]
	if !filepath.IsAbs(planPath) {
		planPath = filepath.Join(cwd, planPath)
	}
	data, err := os.ReadFile(planPath)
	if err != nil {
		return fail(err)
	}
	parsed, _, _ := parsePlan(string(data))
	blocks := []mvp.Block{}
	for _, b := range parsed {
		blocks = append(blocks, mvp.Block{ID: b.id, Story: b.story, Activity: b.activity, Moscow: b.moscow, Lines: int(b.lines), DependsOn: b.dependsOn})
	}
	// Read only the selected project's history, never other runs' state files.
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err)
	}
	rows, err := ledger.ReadAllRows(filepath.Join(home, ".code-forge", "ledger"), slug)
	if err != nil {
		return fail(err)
	}
	objects := []ledger.Object{}
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			objects = append(objects, ledger.ObjectFromMap(m))
		}
	}
	designSHA := ""
	if _, err := os.Stat(filepath.Join(root, "design")); err == nil {
		designSHA, err = design.InputHash(filepath.Join(root, "design"))
		if err != nil {
			return fail(err)
		}
	}
	rel, err := filepath.Rel(root, planPath)
	if err != nil {
		return fail(err)
	}
	scope, err := mvp.Cut(blocks, mvp.SamplesFromLedger(objects), mvp.CutOptions{Plan: filepath.ToSlash(rel), PlanSHA: fmt.Sprintf("%x", sha256.Sum256(data)), DesignSHA: designSHA, Hours: hours, Coders: coders})
	if err != nil {
		return fail(err)
	}
	out := values["--out"]
	if out == "" {
		out = filepath.Join(root, "plans", slug, "mvp-scope.md")
	} else if !filepath.IsAbs(out) {
		out = filepath.Join(cwd, out)
	}
	if err = mvp.WriteScope(out, scope); err != nil {
		return fail(err)
	}
	if asJSON {
		data, _ := scope.JSON()
		fmt.Fprint(safeStdout, string(data))
	} else {
		fmt.Fprint(safeStdout, scope.Markdown())
	}
	return 0
}
