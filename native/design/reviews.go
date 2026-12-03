package design

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Review mirrors the shared gallery export contract. No snapshot fields are
// added to it: review immutability is measured against Git history.
type Review struct {
	Kind    string       `json:"kind"`
	Version int          `json:"version"`
	Who     string       `json:"who"`
	Created string       `json:"created"`
	Items   []ReviewItem `json:"items"`
}
type ReviewItem struct {
	Ref      string    `json:"ref"`
	File     string    `json:"file"`
	Verdict  string    `json:"verdict"`
	Reason   string    `json:"reason,omitempty"`
	Comments []Comment `json:"comments"`
}
type Comment struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Where string `json:"where,omitempty"`
}

func ReadReview(root, file string) (*Review, error) {
	var review Review
	if err := ReadJSON(root, file, &review); err != nil {
		return nil, err
	}
	created, err := time.Parse(time.RFC3339, review.Created)
	if review.Kind != "code-forge.design-review" || review.Version != 1 || strings.TrimSpace(review.Who) == "" || err != nil || created.Location() != time.UTC || review.Items == nil {
		return nil, fmt.Errorf("%s: kind, version, who, UTC created and items required", file)
	}
	seen := map[string]bool{}
	for i, item := range review.Items {
		if item.Comments == nil {
			return nil, fmt.Errorf("%s.items[%d].comments: array required", file, i)
		}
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
		if item.Verdict != "approve" && item.Verdict != "reject" && item.Verdict != "none" || item.Verdict == "reject" && strings.TrimSpace(item.Reason) == "" {
			return nil, fmt.Errorf("%s.items[%d].verdict/reason: invalid verdict or missing rejection reason", file, i)
		}
		for _, c := range item.Comments {
			if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Text) == "" || seen[c.ID] {
				return nil, fmt.Errorf("%s.items[%d].comments: unique ids and nonempty text required", file, i)
			}
			seen[c.ID] = true
		}
	}
	return &review, nil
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
