// Package archdoc reads the short, versioned architecture decision tables.
package archdoc

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

const DefaultFile = "docs/architecture.md"
const MaxLines = 80

type Decision struct {
	Forbid       []string `json:"forbid,omitempty"`
	ID           string   `json:"id"`
	Area         string   `json:"area"`
	Decision     string   `json:"decision"`
	Choice       string   `json:"choice"`
	Date         string   `json:"date"`
	Status       string   `json:"status"`
	SupersededBy string   `json:"superseded_by"`
	Why          string   `json:"why"`
	DoNotRevisit bool     `json:"do_not_revisit"`
	Line         int      `json:"line"`
}

var idPattern = regexp.MustCompile(`^A[1-9][0-9]*$`)

func Read(path string) ([]Decision, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("line 1: %s missing; run code-forge architect", path)
		}
		return nil, err
	}
	return Parse(string(data))
}

// Cells supports escaped pipes, so choices can contain Markdown and regexes.
func Cells(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return nil
	}
	var cells []string
	var cell strings.Builder
	escaped := false
	for _, r := range strings.TrimPrefix(line, "|") {
		if escaped {
			if r != '|' {
				cell.WriteRune('\\')
			}
			cell.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == '|' {
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		} else {
			cell.WriteRune(r)
		}
	}
	if escaped {
		cell.WriteRune('\\')
	}
	if cell.Len() > 0 {
		cells = append(cells, strings.TrimSpace(cell.String()))
	}
	return cells
}

func Parse(text string) ([]Decision, error) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > MaxLines {
		return nil, fmt.Errorf("line 81: architecture exceeds 80-line limit")
	}
	rows := []Decision{}
	seen := map[string]bool{}
	area := ""
	commands := false
	var header []string
	fail := func(line int, s string) ([]Decision, error) { return nil, fmt.Errorf("line %d: %s", line, s) }
	for i, line := range lines {
		if strings.HasPrefix(line, "## ") {
			area = strings.TrimSpace(line[3:])
			commands = commands || area == "Commands"
			header = nil
			continue
		}
		cells := Cells(line)
		if len(cells) == 0 {
			continue
		}
		if strings.EqualFold(cells[0], "id") {
			header = cells
			continue
		}
		if strings.Trim(cells[0], "-: ") == "" {
			continue
		}
		if len(header) == 0 {
			return fail(i+1, "decision table needs an id header")
		}
		if len(cells) != len(header) {
			return fail(i+1, "decision row does not match header")
		}
		fields := map[string]string{}
		for j, key := range header {
			fields[strings.ToLower(key)] = cells[j]
		}
		id := fields["id"]
		if !idPattern.MatchString(id) {
			return fail(i+1, "invalid decision id "+id)
		}
		if seen[id] {
			return fail(i+1, "duplicate id "+id)
		}
		seen[id] = true
		for _, key := range []string{"decision", "choice", "date", "status", "why", "revisit"} {
			if fields[key] == "" {
				return fail(i+1, "missing "+key)
			}
		}
		if _, err := time.Parse("2006-01-02", fields["date"]); err != nil {
			return fail(i+1, "invalid date")
		}
		if fields["revisit"] != "yes" && fields["revisit"] != "no" {
			return fail(i+1, "revisit must be yes or no")
		}
		d := Decision{ID: id, Area: area, Decision: fields["decision"], Choice: fields["choice"], Date: fields["date"], Status: fields["status"], Why: fields["why"], DoNotRevisit: fields["revisit"] == "no", Line: i + 1}
		if strings.HasPrefix(d.Status, "superseded by ") {
			d.SupersededBy = strings.TrimPrefix(d.Status, "superseded by ")
			d.Status = "superseded"
			if !idPattern.MatchString(d.SupersededBy) {
				return fail(i+1, "superseded needs valid by Ax")
			}
		} else if d.Status != "accepted" {
			return fail(i+1, "unknown status; use accepted or superseded by Ax")
		}
		if value := fields["forbid"]; value != "" {
			for _, pattern := range strings.Split(value, ";") {
				pattern = strings.TrimSpace(pattern)
				if pattern == "" {
					continue
				}
				if _, err := regexp.Compile("(?i)" + pattern); err != nil {
					return fail(i+1, "invalid forbid pattern")
				}
				d.Forbid = append(d.Forbid, pattern)
			}
		}
		rows = append(rows, d)
	}
	if !commands {
		return fail(len(lines), "missing ## Commands section")
	}
	if len(rows) == 0 {
		return fail(1, "no architecture decisions")
	}
	byID := map[string]Decision{}
	for _, d := range rows {
		byID[d.ID] = d
	}
	for _, d := range rows {
		if d.SupersededBy != "" {
			if !seen[d.SupersededBy] || d.SupersededBy == d.ID {
				return fail(d.Line, "invalid superseded by "+d.SupersededBy)
			}
			visited := map[string]bool{d.ID: true}
			for next := d.SupersededBy; next != ""; next = byID[next].SupersededBy {
				if visited[next] {
					return fail(d.Line, "supersession cycle")
				}
				visited[next] = true
			}
		}
	}
	return rows, nil
}
