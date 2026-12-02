package contextpack

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/memory"
	"github.com/ricardov03/code-forge/native/state"
)

// memorySections is the sole additive assembly hook. It reserves room before
// the existing trimming pass, so memory cannot displace hand-written context
// or increase a pack beyond the existing cap. Disabled means no reads or writes.
func memorySections(root, run, id string, entry ledger.Object, cfg map[string]any, sections []section, header, maxLines int, result *Result) ([]section, error) {
	if !memory.Enabled(cfg) {
		return sections, nil
	}
	budget, err := memory.BudgetLines(cfg)
	if err != nil {
		return nil, err
	}
	age, err := memory.AgeAfterRuns(cfg)
	if err != nil {
		return nil, err
	}
	result.memoryRoot = root
	result.memoryAge = age
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// Direct Assemble callers need no run record. The CLI has one and learns
	// from confirmed history automatically before picking for the next block.
	if _, err := state.ReadRun(home, run); err == nil {
		if _, err := memory.CaptureRun(root, home, run, config.MaskSecrets); err != nil {
			return nil, err
		}
	} else {
		var missing *state.Error
		if !errors.As(err, &missing) || missing.Code != "no-run" {
			return nil, err
		}
	}
	lessons, err := memory.Open(root).Lessons()
	if err != nil {
		return nil, err
	}
	if len(lessons) > 0 || cfg["memory"] != nil {
		identity, err := json.Marshal([]any{cfg["memory"], lessons})
		if err != nil {
			return nil, err
		}
		result.memoryIdentity = fmt.Sprintf("%x", sha256.Sum256(identity))
	}
	remaining := maxLines - header
	for _, s := range sections {
		remaining -= 1 + len(s.body)
		if strings.HasPrefix(s.heading, "## lessons:") {
			budget -= len(s.body)
		}
	}
	limit := min(budget, remaining-1)
	if limit <= 0 {
		return sections, nil
	}
	files := []string{}
	for _, key := range []string{"owned_files", "test_files"} {
		a, _ := entry.Get(key).([]any)
		for _, v := range a {
			if s, ok := v.(string); ok {
				files = append(files, s)
			}
		}
	}
	picked, err := memory.Open(root).Pick(memory.Query{Files: files, Lines: limit})
	if err != nil {
		return nil, err
	}
	if len(picked) == 0 {
		return sections, nil
	}
	body := []string{}
	for _, l := range picked {
		body = append(body, "- ["+l.ID+"] "+l.Text)
		result.memoryLessons = append(result.memoryLessons, l.ID)
	}
	return append(sections, section{heading: "## lessons: memory", body: body}), nil
}

// Called only after successful pack publication, so audit never claims a
// failed or merely assembled pack was delivered. No metadata means disabled.
func recordMemoryPack(run, id string, r Result) error {
	if r.memoryRoot == "" {
		return nil
	}
	_, err := memory.Open(r.memoryRoot).RecordPack(memory.PackUsage{Run: run, Block: id, Tokens: r.Tokens, SHA256: r.SHA256, Lessons: r.memoryLessons}, r.memoryAge)
	return err
}
