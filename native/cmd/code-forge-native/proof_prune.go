package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/proof"
)

// B1223: a proof export (<workspace>/.code-forge/export/<block>) is a copy of
// the block's base made for one proof. Nothing reads it after the proof step:
// reopen rebuilds it, ledger rows keep only base_sha, restored and untracked,
// and proof restore reads its journal only after a crash mid-proof. So
// `proof export prune` lists the exports of blocks no active run holds and
// the repair-* folders no live proof owns, and --apply deletes them. block
// close deletes the closed block's export unless proof.export.keep_after_close
// is true, and `proof export --remove` takes a closed block with the same
// checks. The folder is keyed by block id only, so a block id open in any
// active run of the workspace keeps its export.

const proofPruneUsage = "usage: code-forge proof export prune [--apply] [--json]\n" +
	"Dry run by default: list the proof exports in .code-forge/export of blocks no active run holds, and leftover repair-* folders, with their size.\n" +
	"--apply deletes the listed folders and prints the total freed. A block open in an active run (reopened or in an attempt too) and an export with a proof journal are kept.\n"

// proofRepairOwner is the file in a repair-* folder that names the pid of
// the proof that made it (B1223); prune keeps the folder while it lives.
const proofRepairOwner = ".owner"

// proofPruneEntry is one folder under .code-forge/export.
type proofPruneEntry struct {
	name, kind, dir string
	bytes           int64
	skip            string // why it is kept ("" = prunable)
	removed         bool
	failed          string
}

// proofBlockEnded is a block status no proof works in any more.
func proofBlockEnded(status any) bool {
	switch status {
	case "closed", "closed_deferred_human", "stopped", "landed":
		return true
	}
	return false
}

// proofPruneLive reads every run record of home: the block ids that are not
// ended in an active run of workspace, each with why. unknown names a run
// record that does not read, so no block export can be proven free.
func proofPruneLive(home, workspace string) (live map[string]string, unknown string) {
	live = map[string]string{}
	runs := filepath.Join(home, ".code-forge", "runs")
	list, err := os.ReadDir(runs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return live, ""
		}
		return live, runs + " does not list (" + err.Error() + ")"
	}
	names := []string{}
	for _, e := range list {
		if strings.HasSuffix(e.Name(), ".json") && !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	want := proof.Real(workspace)
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(runs, name))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return live, "run record " + name + " does not read"
		}
		var record struct {
			Status    any            `json:"status"`
			Workspace any            `json:"workspace"`
			Blocks    map[string]any `json:"blocks"`
		}
		if err := json.Unmarshal(data, &record); err != nil {
			return live, "run record " + name + " does not read"
		}
		ws, _ := record.Workspace.(string)
		if record.Status != "active" || ws == "" || proof.Real(ws) != want {
			continue
		}
		runID := strings.TrimSuffix(name, ".json")
		ids := make([]string, 0, len(record.Blocks))
		for id := range record.Blocks {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			block, _ := record.Blocks[id].(map[string]any)
			status := block["status"]
			if proofBlockEnded(status) {
				continue
			}
			if _, seen := live[id]; !seen {
				live[id] = fmt.Sprintf("block %s is %v in active run %s", id, proofJSText(status), runID)
			}
		}
	}
	return live, ""
}

// proofJournalSkip is why an export with a proof journal stays ("" = none).
func proofJournalSkip(dir, blockID string) string {
	for _, rel := range []string{proofJournalRel, proofJournalRel + ".tmp"} {
		if proofLstat(filepath.Join(dir, rel)) != nil {
			return "its proof journal says a proof is mid-run or needs restore (run code-forge proof restore " + blockID + " --run <run>)"
		}
	}
	return ""
}

// proofBlockExportSkip is why the export of blockID in workspace must stay
// ("" = it may go). It reads the run records now, so a call just before a
// delete sees a block reopened since the listing.
func proofBlockExportSkip(home, workspace, blockID string) string {
	dir, err := proofExportDir(workspace, blockID)
	if err != nil {
		return err.Error()
	}
	live, unknown := proofPruneLive(home, workspace)
	if unknown != "" {
		return unknown + "; cannot tell which blocks it holds"
	}
	if why := live[blockID]; why != "" {
		return why
	}
	return proofJournalSkip(dir, blockID)
}

// proofRepairSkip is why a repair-* folder stays: its owner proof lives.
func proofRepairSkip(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, proofRepairOwner))
	if err != nil {
		return ""
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return ""
	}
	if err := syscall.Kill(pid, 0); err == nil || errors.Is(err, syscall.EPERM) {
		return fmt.Sprintf("the proof that made it is running (pid %d)", pid)
	}
	return ""
}

// proofDirBytes is the size of the regular files under dir; symlinks (the
// link_dirs) are not followed.
func proofDirBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// proofPruneScan lists the folders of <workspace>/.code-forge/export.
func proofPruneScan(home, workspace string) ([]*proofPruneEntry, error) {
	root := filepath.Join(workspace, ".code-forge", "export")
	list, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return []*proofPruneEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	live, unknown := proofPruneLive(home, workspace)
	out := []*proofPruneEntry{}
	for _, e := range list {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		item := &proofPruneEntry{name: e.Name(), kind: "block", dir: dir}
		switch {
		case strings.HasPrefix(e.Name(), "repair-"):
			item.kind = "repair"
			item.skip = proofRepairSkip(dir)
		case !proofBlockID.MatchString(e.Name()):
			continue
		case unknown != "":
			item.skip = unknown + "; cannot tell which blocks it holds"
		case live[e.Name()] != "":
			item.skip = live[e.Name()]
		default:
			item.skip = proofJournalSkip(dir, e.Name())
		}
		item.bytes = proofDirBytes(dir)
		out = append(out, item)
	}
	return out, nil
}

// proofMB is a size for people: B, KB, MB or GB with one decimal.
func proofMB(n int64) string {
	switch {
	case n < 1024:
		return strconv.FormatInt(n, 10) + " B"
	case n < 1<<20:
		return jsToFixed1(float64(n)/(1<<10)) + " KB"
	case n < 1<<30:
		return jsToFixed1(float64(n)/(1<<20)) + " MB"
	}
	return jsToFixed1(float64(n)/(1<<30)) + " GB"
}

// proofPrune serves `proof export prune [--apply] [--json]`.
func proofPrune(args []string) *proofOutcome {
	refuse := func(message string, code int) *proofOutcome {
		return &proofOutcome{stderr: "proof export prune: " + message + "\n", code: code}
	}
	flags, positionals, message := metaParseFlags(args, metaFlagSpec{booleans: []string{"apply", "json"}})
	if message != "" {
		return refuse(message, 2)
	}
	if len(positionals) > 0 {
		return refuse("takes no block id; it checks every folder in .code-forge/export", 2)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return refuse("no home directory", 1)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return refuse(err.Error(), 1)
	}
	workspace := cwd
	if top, err := gitx.RepoTop(cwd); err == nil && strings.TrimSpace(top) != "" {
		workspace = strings.TrimSpace(top)
	}
	workspace = proof.Real(workspace)
	apply, asJSON := flags["apply"] == true, flags["json"] == true
	items, err := proofPruneScan(home, workspace)
	if err != nil {
		return refuse(err.Error(), 1)
	}
	var count, total, freed int64
	failed := false
	for _, item := range items {
		if item.skip != "" {
			continue
		}
		if apply {
			// Check again just before the delete: a block may have been
			// reopened since the listing.
			if item.kind == "block" {
				item.skip = proofBlockExportSkip(home, workspace, item.name)
			} else {
				item.skip = proofRepairSkip(item.dir)
			}
			if item.skip != "" {
				continue
			}
			if err := os.RemoveAll(item.dir); err != nil {
				item.failed, failed = err.Error(), true
				continue
			}
			item.removed, freed = true, freed+item.bytes
		}
		count++
		total += item.bytes
	}
	exportRoot := filepath.Join(workspace, ".code-forge", "export")
	code := 0
	if failed {
		code = 1
	}
	if asJSON {
		folders := []any{}
		for _, item := range items {
			action := "remove"
			switch {
			case item.skip != "":
				action = "keep"
			case item.failed != "":
				action = "failed"
			case item.removed:
				action = "removed"
			}
			reason := any(nil)
			if item.skip != "" {
				reason = item.skip
			} else if item.failed != "" {
				reason = item.failed
			}
			folders = append(folders, ledger.Object{{Key: "name", Value: item.name}, {Key: "kind", Value: item.kind}, {Key: "bytes", Value: float64(item.bytes)}, {Key: "action", Value: action}, {Key: "reason", Value: reason}})
		}
		return &proofOutcome{stdout: proofJSON(ledger.Object{
			{Key: "dir", Value: exportRoot}, {Key: "apply", Value: apply}, {Key: "folders", Value: folders},
			{Key: "count", Value: float64(count)}, {Key: "bytes", Value: float64(total)}, {Key: "freed_bytes", Value: float64(freed)},
		}), code: code}
	}
	var out, errs strings.Builder
	for _, item := range items {
		rel := "export/" + item.name
		switch {
		case item.skip != "":
			fmt.Fprintf(&out, "keep %s: %s\n", rel, item.skip)
		case item.failed != "":
			fmt.Fprintf(&errs, "proof export prune: %s not removed: %s\n", rel, item.failed)
		case item.removed:
			fmt.Fprintf(&out, "removed %s %s\n", rel, proofMB(item.bytes))
		default:
			fmt.Fprintf(&out, "would remove %s %s\n", rel, proofMB(item.bytes))
		}
	}
	if apply {
		fmt.Fprintf(&out, "pruned %d folder(s) in %s: %s freed\n", count, exportRoot, proofMB(freed))
	} else {
		fmt.Fprintf(&out, "dry run: %d folder(s) in %s, %s; run with --apply to delete them\n", count, exportRoot, proofMB(total))
	}
	return &proofOutcome{stdout: out.String(), stderr: errs.String(), code: code}
}

// proofKeepAfterClose is proof.export.keep_after_close of the workspace
// config. A config that does not load keeps the export.
func proofKeepAfterClose(workspace string) bool {
	cfg, refusal, handover := proofConfigAt(workspace)
	if refusal != "" || handover != 0 {
		return true
	}
	keep, _ := jsObject(jsObject(cfg["proof"])["export"])["keep_after_close"].(bool)
	return keep
}

// closeRemoveExport deletes a closed block's export (B1223) unless
// proof.export.keep_after_close is true or the export must stay. It never
// fails the close: a folder it cannot delete is a warning.
func closeRemoveExport(home, workspace, blockID string) (line, warn string) {
	if workspace == "" || proofKeepAfterClose(workspace) {
		return "", ""
	}
	dir, err := proofExportDir(workspace, blockID)
	if err != nil || proofLstat(dir) == nil {
		return "", ""
	}
	if why := proofBlockExportSkip(home, workspace, blockID); why != "" {
		return "", fmt.Sprintf("block %s: proof export kept at %s: %s\n", blockID, dir, why)
	}
	size := proofDirBytes(dir)
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Sprintf("block %s: proof export NOT removed at %s: %s — delete it with code-forge proof export prune --apply\n", blockID, dir, err.Error())
	}
	return fmt.Sprintf("block %s proof export removed: %s (%s; set proof.export.keep_after_close: true to keep it)\n", blockID, dir, proofMB(size)), ""
}
