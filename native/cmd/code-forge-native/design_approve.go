package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ricardov03/code-forge/native/autopilot"
	"github.com/ricardov03/code-forge/native/blockclose"
	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

const designApproveUsage = "usage: code-forge design approve <screen>@v<n>... | --from <review> [--note <text>]\n"
const designApproveScope = "design:approve"

func init() { designSubs["approve"] = runDesignApprove }

func runDesignApprove(args []string) int {
	fail := func(err error) int { fmt.Fprintln(safeStderr, "design approve:", err); return 1 }
	usage := func(message string) int {
		if message != "" {
			fmt.Fprintln(safeStderr, "design approve:", message)
		}
		fmt.Fprint(safeStderr, designApproveUsage)
		return 2
	}
	for _, arg := range args {
		if arg == "--yes" || strings.HasPrefix(arg, "--yes=") {
			return usage("there is no --yes; the owner must confirm at a terminal")
		}
	}
	if len(args) == 1 && metaIsHelp(args[0]) {
		fmt.Fprint(safeStdout, designApproveUsage)
		return 0
	}
	refs := []string{}
	from, note := "", ""
	haveNote := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--from":
			if from != "" || i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return usage("--from requires one review file")
			}
			i++
			from = args[i]
		case "--note":
			if haveNote || i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return usage("--note requires text")
			}
			i++
			note = args[i]
			haveNote = true
		default:
			if strings.HasPrefix(args[i], "-") {
				return usage("unknown flag " + args[i])
			}
			refs = append(refs, args[i])
		}
	}
	if from != "" && len(refs) > 0 || from == "" && len(refs) == 0 {
		return usage("choose screen references or --from <review>")
	}
	if !autopilotIsTTY() {
		return usage("the owner must confirm at a terminal; nothing was written")
	}
	root, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return fail(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err)
	}
	cfg, _, err := config.LoadOrdered(root)
	if err != nil {
		return fail(err)
	}
	slug := outcomeSlugFor(cfg, root)
	if !outcomeSlugPattern.MatchString(slug) {
		return fail(fmt.Errorf("invalid project slug"))
	}
	run, err := outcomeLatestRun(home, slug)
	if err != nil {
		return fail(err)
	}
	if context := os.Getenv("CODE_FORGE_RUN_ID"); context != "" && context != run {
		return fail(fmt.Errorf("current run differs from the project's outcome-record run"))
	}
	guard := func() error { return designApproveGuard(home, run, root) }
	if err := guard(); err != nil {
		return fail(err)
	}
	if _, err := blockclose.ReadKey(home, run); err != nil {
		return fail(err)
	}
	if from != "" {
		path, err := filepath.Abs(from)
		if err != nil {
			return fail(err)
		}
		review, err := design.ReadReview(filepath.Dir(path), filepath.Base(path))
		if err != nil {
			return fail(err)
		}
		for _, item := range review.Items {
			if item.Verdict == "approve" {
				refs = append(refs, item.Ref)
			}
		}
	}
	designRoot := filepath.Join(root, "design")
	if info, err := os.Lstat(filepath.Join(designRoot, "outcome.json")); err == nil && (!info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
		return fail(fmt.Errorf("outcome.json must be a regular file, not a symlink"))
	}
	plan, err := design.PlanApproval(designRoot, refs, note)
	if err != nil {
		return fail(err)
	}
	preview, _ := json.Marshal(plan)
	fmt.Fprintf(safeStdout, "Approve %s\n", strings.Join(plan.Refs, ", "))
	for _, file := range plan.Outcome.Files {
		fmt.Fprintf(safeStdout, "%s  %q\n", file.SHA256, file.Path)
	}
	if len(plan.Cleared) > 0 {
		fmt.Fprintf(safeStdout, "Clear stale approvals: %s\n", strings.Join(plan.Cleared, ", "))
	}
	answer, err := autopilotConfirmPiped("Approve these exact design files as owner? This signs the design outcome.")
	if err != nil || answer != humanask.Confirmed {
		return fail(fmt.Errorf("cancelled; nothing was written"))
	}
	err = state.WithRunLock(home, run, func() error {
		if !autopilotIsTTY() {
			return fmt.Errorf("terminal disconnected; nothing was written")
		}
		if err := guard(); err != nil {
			return err
		}
		lock := filepath.Join(designRoot, ".approve.lock")
		if err := os.Mkdir(lock, 0o700); err != nil {
			return fmt.Errorf("design approval lock: %w", err)
		}
		defer os.Remove(lock)
		current, err := design.PlanApproval(designRoot, refs, note)
		if err != nil {
			return err
		}
		now, _ := json.Marshal(current)
		if !bytes.Equal(preview, now) {
			return fmt.Errorf("design files or approvals changed during confirmation; inspect and approve again")
		}
		return designPublishApproval(home, run, slug, root, current)
	})
	if err != nil {
		return fail(err)
	}
	fmt.Fprintln(safeStdout, "design approved and recorded")
	return 0
}

func designApproveGuard(home, run, root string) error {
	record, err := state.ReadRun(home, run)
	if err != nil {
		return err
	}
	if record.Get("status") != "active" {
		return fmt.Errorf("run %s is not active", run)
	}
	workspace, ok := record.Get("workspace").(string)
	if !ok {
		return fmt.Errorf("run workspace is missing")
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil || workspace != root {
		return fmt.Errorf("run workspace differs from this project")
	}
	if grant := record.Get("autopilot"); grant != nil {
		g, ok := grant.(ledger.Object)
		if !ok {
			return fmt.Errorf("cannot verify %s grant boundary", designApproveScope)
		}
		status, err := autopilot.GrantStateNode(g, time.Now())
		if err != nil {
			return fmt.Errorf("cannot verify %s grant boundary: %w", designApproveScope, err)
		}
		if status == "active" {
			return fmt.Errorf("%s is a fixed deny scope; approval is refused while an autopilot grant is active on run %s", designApproveScope, run)
		}
	}
	if autopilotFixedDeny.Get(designApproveScope) == nil {
		return fmt.Errorf("fixed deny scope %s is missing", designApproveScope)
	}
	return nil
}

func designPublishApproval(home, run, slug, root string, plan *design.ApprovalPlan) error {
	file := filepath.Join(root, "design/outcome.json")
	old, readErr := os.ReadFile(file)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	if info, err := os.Lstat(file); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("outcome.json changed to a non-regular file")
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".outcome-")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	data, err := json.MarshalIndent(plan.Outcome, "", "  ")
	if err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err = tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	seal, _, ok := prepareOutcome([]string{"seal", name, "--root", root})
	if !ok {
		return fmt.Errorf("outcome seal is unavailable")
	}
	var stdout, stderr bytes.Buffer
	if code := seal(&stdout, &stderr); code != 0 {
		return fmt.Errorf("outcome seal: %s", strings.TrimSpace(stderr.String()))
	}
	sealed, problem, ok := loadOutcomeFile(name)
	if !ok || problem != "" {
		return fmt.Errorf("outcome seal: %s", problem)
	}
	files := outcomeFiles(sealed)
	if len(files) != len(plan.Outcome.Files) {
		return fmt.Errorf("sealed files changed")
	}
	for i, entry := range files {
		if entry.Get("path") != plan.Outcome.Files[i].Path || entry.Get("sha256") != plan.Outcome.Files[i].SHA256 {
			return fmt.Errorf("design files changed while sealing; inspect and approve again")
		}
	}
	data, err = os.ReadFile(name)
	if err != nil {
		return err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := os.Rename(name, file); err != nil {
		return err
	}
	_, _, err = outcomeRecordLocked(home, run, slug, "design", sealed, hash)
	if err != nil {
		// A signing failure restores the previous lock instead of leaving an
		// apparently approved outcome with no outcome.recorded evidence.
		if os.IsNotExist(readErr) {
			if restoreErr := os.Remove(file); restoreErr != nil {
				return fmt.Errorf("record failed: %v; restore failed: %w", err, restoreErr)
			}
		} else if restoreErr := os.WriteFile(file, old, 0o600); restoreErr != nil {
			return fmt.Errorf("record failed: %v; restore failed: %w", err, restoreErr)
		}
		return err
	}
	return nil
}
