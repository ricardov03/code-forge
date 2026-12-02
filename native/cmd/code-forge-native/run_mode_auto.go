package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/ricardov03/code-forge/native/ledger"
)

// Explicit owner flags are checked before reading a task or calling S1.
func runModeChoice(cfg map[string]any, flags runFlags, workspace string) (ledger.Object, bool) {
	if mode, ok := flags.values["mode"]; ok {
		return ledger.Object{{Key: "mode", Value: mode}}, false
	}
	facts := ledger.Object{}
	path, hasTask := flags.values["task"]
	if hasTask {
		file, err := os.Open(runResolve(workspace, path))
		if err != nil {
			return ledger.Object{{Key: "mode", Value: "plan"}, {Key: "reason", Value: "classification failed: could not read task brief"}}, true
		}
		// A large input is refused to plan rather than silently truncated for S1.
		data, readErr := io.ReadAll(io.LimitReader(file, 65537))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || len(data) > 65536 {
			return ledger.Object{{Key: "mode", Value: "plan"}, {Key: "reason", Value: "classification failed: task brief unreadable or over 64 KiB"}}, true
		}
		facts.Set("task", string(data))
		paths := []any{}
		for _, token := range strings.FieldsFunc(string(data), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-", r)
		}) {
			if strings.Contains(token, "/") {
				paths = append(paths, token)
			}
		}
		facts.Set("paths", paths)
		decision := modeClassify(cfg, facts, false)
		decision.Set("task_sha", fmt.Sprintf("%x", sha256.Sum256(data)))
		decision.Set("source", "s1+rules")
		return decision, true
	}
	decision := modeClassify(cfg, facts, false)
	decision.Set("source", "s1+rules")
	return decision, true
}
