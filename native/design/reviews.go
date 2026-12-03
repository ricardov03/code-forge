package design

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/design/review"
)

// Review types and validation come from the shared interchange contract.
type Review = review.Review
type ReviewItem = review.Item
type Comment = review.Comment

func ReadReview(root, file string) (*Review, error) {
	target, err := Resolve(root, file)
	if err != nil {
		return nil, err
	}
	doc, err := review.Load(target)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	for i, item := range doc.Items {
		expected := ""
		if strings.HasPrefix(item.Ref, "direction:") {
			id := strings.TrimPrefix(item.Ref, "direction:")
			if IDPattern.MatchString(id) {
				expected = "directions/" + id + "/index.html"
			}
		} else if id, n, err := ParseScreenRef(item.Ref); err == nil {
			expected = fmt.Sprintf("screens/%s/v%d.html", id, n)
		}
		if expected == "" || item.File != expected {
			return nil, fmt.Errorf("%s.items[%d]: ref and file do not match", file, i)
		}

	}
	return &doc, nil
}

func gitOutput(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	return cmd.Output()
}

// ReviewedProblems compares a review's versions with the commit which first
// added that review. Pending review files use HEAD as their baseline. An
// untracked version has no evidence of its reviewed bytes and fails closed.
func ReviewedProblems(root string) []Problem {
	problems := []Problem{}
	entries, err := os.ReadDir(filepath.Join(root, "reviews"))
	if os.IsNotExist(err) {
		return problems
	}
	if err != nil {
		return []Problem{{Code: "review", File: "reviews", Message: err.Error()}}
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		file := "reviews/" + entry.Name()
		review, err := ReadReview(root, file)
		if err != nil {
			problems = append(problems, Problem{Code: "review", File: file, Message: err.Error()})
			continue
		}
		prefixData, err := gitOutput(root, "rev-parse", "--show-prefix")
		if err != nil {
			problems = append(problems, Problem{Code: "review-baseline", File: file, Message: "reviewed versions need a committed Git baseline"})
			continue
		}
		prefix := strings.TrimSpace(string(prefixData))
		history, err := gitOutput(root, "log", "--diff-filter=A", "--format=%H", "--", file)
		if err != nil {
			problems = append(problems, Problem{Code: "review-baseline", File: file, Message: err.Error()})
			continue
		}
		commit := "HEAD"
		if lines := strings.Fields(string(history)); len(lines) > 0 {
			commit = lines[len(lines)-1]
		}
		for _, item := range review.Items {
			target, err := Resolve(root, item.File)
			if err != nil {
				problems = append(problems, Problem{Code: "review-immutable", File: item.File, Message: err.Error()})
				continue
			}
			now, err := os.ReadFile(target)
			if err != nil {
				problems = append(problems, Problem{Code: "review-immutable", File: item.File, Message: err.Error()})
				continue
			}
			before, err := gitOutput(root, "show", commit+":"+prefix+item.File)
			if err != nil {
				problems = append(problems, Problem{Code: "review-baseline", File: item.File, Message: "reviewed version has no committed baseline"})
			} else if string(before) != string(now) {
				problems = append(problems, Problem{Code: "review-immutable", File: item.File, Message: "reviewed version changed; create a new version"})
			}
		}
	}
	return problems
}
