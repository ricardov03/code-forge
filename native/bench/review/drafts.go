package reviewbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"io"
	"strings"
	"syscall"
	"time"
)

// Draft is a triage candidate, never a scored frozen case. Expected findings and
// the defect's reproduction still need confirmation before manual promotion.
type Draft struct {
	Version     int            `json:"version"`
	Status      string         `json:"status"`
	Source      string         `json:"source"`
	Run         string         `json:"run"`
	Block       string         `json:"block"`
	File        string         `json:"file"`
	ContentHash string         `json:"content_hash"`
	Evidence    map[string]any `json:"evidence"`
	Template    Case           `json:"template"`
}

func draftSourceSafe(file string) bool {
	clean := filepath.ToSlash(filepath.Clean(file))
	if file == "" || filepath.IsAbs(file) || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	for _, part := range strings.Split(clean, "/") {
		p := strings.ToLower(part)
		if p == ".git" || p == "drafts" || strings.HasPrefix(p, ".env") || strings.Contains(p, "credential") || strings.HasPrefix(p, "id_rsa") || strings.HasPrefix(p, "id_ed25519") || strings.HasSuffix(p, ".pem") || strings.HasSuffix(p, ".key") || strings.HasSuffix(p, ".p12") {
			return false
		}
	}
	return true
}
func draftRunSafe(run string) bool {
	return run != "" && run != "." && run != ".." && !strings.ContainsAny(run, "/\\\x00")
}

func draftDirectory(root, run string) (string, error) {
	if !draftRunSafe(run) {
		return "", fmt.Errorf("invalid reviewer draft run")
	}
	// Refuse redirected parents rather than writing outside the project.
	dir := root
	for _, part := range []string{".code-forge", "bench", "review", "drafts", run} {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			if err = os.Mkdir(dir, 0755); err != nil && !os.IsExist(err) {
				return "", err
			}
			info, err = os.Lstat(dir)
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("reviewer draft directory is not a real directory")
		}
	}
	return dir, nil
}
func draftTime(v any) time.Time {
	s, _ := v.(string)
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}
func draftText(v any) string { s, _ := v.(string); return s }

// CaptureDrafts accepts trusted ledger observations from a worker refresh. Git
// revert outcomes may lack a run, so match the latest prior approval by file and
// optional block; red gates must match the approval's run and block exactly.
func CaptureDrafts(root string, rows []any) (int, error) {
	byFile := map[string][]map[string]any{}
	byBlock := map[string][]map[string]any{}
	for _, raw := range rows {
		r, ok := raw.(map[string]any)
		if ok && r["event"] == "review.approved" && draftSourceSafe(draftText(r["file"])) && !draftTime(r["ts"]).IsZero() {
			byFile[draftText(r["file"])] = append(byFile[draftText(r["file"])], r)
			key := draftText(r["run"]) + "\x00" + draftText(r["block"])
			byBlock[key] = append(byBlock[key], r)
		}
	}
	count := 0
	for _, raw := range rows {
		event, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		source := draftText(event["event"])
		reverted := (source == "outcome" || source == "review.reverted") && event["outcome"] == "reverted"
		red := source == "gate.red" || source == "gate.done" && event["all_ok"] == false
		if !reverted && !red {
			continue
		}
		cutoff := draftTime(event["ts"])
		if reverted && event["committed_at"] != nil {
			cutoff = draftTime(event["committed_at"])
		}
		if cutoff.IsZero() {
			continue
		}
		latest := map[string]map[string]any{}
		candidates := byFile[draftText(event["file"])]
		if red {
			candidates = byBlock[draftText(event["run"])+"\x00"+draftText(event["block"])]
		}
		for _, a := range candidates {
			file := draftText(a["file"])
			at := draftTime(a["ts"])
			if at.After(cutoff) {
				continue
			}
			if reverted {
				if a["file"] != event["file"] || event["block"] != nil && a["block"] != event["block"] {
					continue
				}
				if event["run"] != nil && a["run"] != event["run"] {
					continue
				}
			} else if event["run"] == nil || event["block"] == nil || a["run"] != event["run"] || a["block"] != event["block"] {
				continue
			}
			if prior := latest[file]; prior == nil || draftTime(prior["ts"]).Before(at) {
				latest[file] = a
			}
		}
		for file, a := range latest {
			evidence := map[string]any{"event": source, "commit": event["commit"], "gate": event["gate"], "tree": event["tree"], "ts": event["ts"], "committed_at": event["committed_at"]}
			identity := []any{source, a["run"], a["block"], file, a["content_hash"], event["commit"], event["gate"], event["tree"]}
			if !reverted {
				identity = append(identity, event["ts"])
			}
			rawID, err := json.Marshal(identity)
			if err != nil {
				return count, err
			}
			sum := sha256.Sum256(rawID)
			id := hex.EncodeToString(sum[:])
			d := Draft{Version: 1, Status: "draft", Source: source, Run: draftText(a["run"]), Block: draftText(a["block"]), File: file, ContentHash: draftText(a["content_hash"]), Evidence: evidence, Template: Case{ID: id, Difficulty: "hard", Origin: "escaped-review-draft", Context: "Confirm the escaped defect and reconstruct its original patch before promotion.", File: file, Expected: []Finding{}}}
			dir, err := draftDirectory(root, d.Run)
			if err != nil {
				return count, err
			}
			raw, err := json.MarshalIndent(d, "", "  ")
			if err != nil {
				return count, err
			}
			raw = append(raw, '\n')
			f, err := os.OpenFile(filepath.Join(dir, id+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if os.IsExist(err) {
				continue
			}
			if err != nil {
				return count, err
			}
			_, writeErr := f.Write(raw)
			closeErr := f.Close()
			if writeErr != nil {
				_ = os.Remove(f.Name())
				return count, writeErr
			}
			if closeErr != nil {
				_ = os.Remove(f.Name())
				return count, closeErr
			}
			count++
		}
	}
	return count, nil
}

// LoadDrafts reads triage candidates from ignored run state and the legacy
// tracked directory. It never adds them to the frozen scoring corpus.
// An empty run lists all runs; a nonempty run filters both locations.
func LoadDrafts(root, run string) ([]Draft, error) {
	if run != "" && !draftRunSafe(run) {
		return nil, fmt.Errorf("invalid reviewer draft run")
	}
	drafts := []Draft{}
	seen := map[string]bool{}
	var readDir func(string, string) error
	readDir = func(rel, expectedRun string) error {
		dir := root
		for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
			dir = filepath.Join(dir, part)
			info, err := os.Lstat(dir)
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("reviewer draft directory is not a real directory")
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			f, err := os.OpenFile(filepath.Join(dir, entry.Name()), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			info, statErr := f.Stat()
			if statErr != nil || !info.Mode().IsRegular() {
				_ = f.Close()
				return fmt.Errorf("reviewer draft is not a regular file")
			}
			raw, readErr := io.ReadAll(f)
			closeErr := f.Close()
			if readErr != nil {
				return readErr
			}
			if closeErr != nil {
				return closeErr
			}
			var d Draft
			if err = json.Unmarshal(raw, &d); err != nil {
				return err
			}
			if d.Version != 1 || d.Status != "draft" || d.Run != "" && !draftRunSafe(d.Run) || expectedRun != "" && d.Run != expectedRun {
				return fmt.Errorf("invalid reviewer draft %s", entry.Name())
			}
			if run != "" && d.Run != run {
				continue
			}
			key := d.Run + "\x00" + entry.Name()
			if !seen[key] {
				drafts = append(drafts, d)
				seen[key] = true
			}
		}
		return nil
	}
	base := filepath.Join(".code-forge", "bench", "review", "drafts")
	if run != "" {
		if err := readDir(filepath.Join(base, run), run); err != nil {
			return nil, err
		}
	} else {
		// Check each parent before enumerating run directories.
		dir := root
		missing := false
		for _, part := range strings.Split(filepath.ToSlash(base), "/") {
			dir = filepath.Join(dir, part)
			info, err := os.Lstat(dir)
			if os.IsNotExist(err) {
				missing = true
				break
			}
			if err != nil {
				return nil, err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("reviewer draft directory is not a real directory")
			}
		}
		if !missing {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				if !draftRunSafe(entry.Name()) {
					continue
				}
				if err := readDir(filepath.Join(base, entry.Name()), entry.Name()); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := readDir(filepath.Join("bench", "review", "drafts"), ""); err != nil {
		return nil, err
	}
	return drafts, nil
}
