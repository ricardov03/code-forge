package memory

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strings"
	"unicode"
)

const DefaultBudgetLines = 40

var _ Pick = (*JSONStore)(nil)

func BudgetLines(cfg map[string]any) (int, error) {
	m, _ := cfg["memory"].(map[string]any)
	v, ok := m["budget_lines"]
	if !ok {
		return DefaultBudgetLines, nil
	}
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || math.Trunc(n) != n || n >= float64(math.MaxInt) {
		return 0, fmt.Errorf("memory.budget_lines must be a nonnegative integer")
	}
	return int(n), nil
}
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// glob supports path.Match segments plus ** as zero or more whole directories.
func glob(pattern, file string) bool {
	pattern = strings.TrimPrefix(pattern, "./")
	file = strings.TrimPrefix(file, "./")
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(file, pattern)
	}
	p, f := strings.Split(pattern, "/"), strings.Split(file, "/")
	type pair struct{ i, j int }
	memo := map[pair]bool{}
	seen := map[pair]bool{}
	var match func(int, int) bool
	match = func(i, j int) bool {
		k := pair{i, j}
		if seen[k] {
			return memo[k]
		}
		seen[k] = true
		ok := false
		if i == len(p) {
			ok = j == len(f)
		} else if p[i] == "**" {
			ok = match(i+1, j) || j < len(f) && match(i, j+1)
		} else if j < len(f) {
			part, err := path.Match(p[i], f[j])
			ok = err == nil && part && match(i+1, j+1)
		}
		memo[k] = ok
		return ok
	}
	return match(0, 0)
}

// Pick uses BM25 (k1=1.2, b=.75), plus a path/glob match bonus of 4.
// Equal scores sort by ID. One lesson occupies one line of the caller's budget.
func (s *JSONStore) Pick(q Query) ([]Lesson, error) {
	if q.Lines <= 0 {
		return []Lesson{}, nil
	}
	lessons, err := s.Lessons()
	if err != nil {
		return nil, err
	}
	if len(lessons) == 0 {
		return lessons, nil
	}
	query := cleanList(tokens(q.Text + " " + strings.Join(q.Files, " ")))
	docs := make([]map[string]int, len(lessons))
	lengths := make([]int, len(lessons))
	df := map[string]int{}
	avg := 0.0
	for i, l := range lessons {
		docs[i] = map[string]int{}
		words := tokens(l.Text + " " + strings.Join(l.Tags, " ") + " " + strings.Join(l.Files, " "))
		lengths[i] = len(words)
		avg += float64(len(words))
		for _, w := range words {
			docs[i][w]++
		}
		for w := range docs[i] {
			df[w]++
		}
	}
	avg /= float64(len(lessons))
	if avg == 0 {
		avg = 1
	}
	type scored struct {
		lesson Lesson
		score  float64
	}
	ranked := []scored{}
	for i, l := range lessons {
		score := 0.0
		for _, w := range query {
			tf := float64(docs[i][w])
			if tf == 0 {
				continue
			}
			idf := math.Log(1 + (float64(len(lessons)-df[w])+.5)/(float64(df[w])+.5))
			score += idf * tf * 2.2 / (tf + 1.2*(.25+.75*float64(lengths[i])/avg))
		}
		matched := false
		for _, pattern := range l.Files {
			for _, file := range q.Files {
				if glob(pattern, file) {
					matched = true
				}
			}
		}
		if matched {
			score += 4
		}
		if score > 0 {
			ranked = append(ranked, scored{l, score})
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score == ranked[j].score {
			return ranked[i].lesson.ID < ranked[j].lesson.ID
		}
		return ranked[i].score > ranked[j].score
	})
	out := []Lesson{}
	for _, r := range ranked {
		if len(out) >= q.Lines {
			break
		}
		out = append(out, r.lesson)
	}
	return out, nil
}
