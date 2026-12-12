package contextpack

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/whatsnew"
)

var whatsNewHeading = regexp.MustCompile(`^# what's new in code-forge (\S+) → (\S+)$`)

// appendWhatsNew shares update notes with linked block worktrees and leaves
// absent or empty notes out of the existing section and budget pipeline.
func appendWhatsNew(root string, sections []section) ([]section, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if st, err := os.Lstat(filepath.Join(root, ".git")); err == nil && st.Mode().IsRegular() {
		common, err := gitx.Run(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return nil, fmt.Errorf("context what's-new: %w", err)
		}
		root = filepath.Dir(strings.TrimSpace(common))
	}
	file := filepath.Join(root, ".code-forge", "whats-new.md")
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return sections, nil
	}
	if err != nil {
		return nil, fmt.Errorf("context what's-new: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return sections, nil
	}
	// The notes format reserves line 1 for metadata even when unrecognized:
	// use a generic heading then, but still exclude line 1 from the body.
	first, body, _ := strings.Cut(string(data), "\n")
	heading := "## what's new in code-forge"
	if match := whatsNewHeading.FindStringSubmatch(strings.TrimSuffix(first, "\r")); match != nil {
		heading += " " + match[1] + " → " + match[2]
	}
	return append(sections, section{heading: heading, body: split(whatsnew.Cap(body, file))}), nil
}
