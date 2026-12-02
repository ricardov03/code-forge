package memory

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"

	"github.com/ricardov03/code-forge/native/filelock"
)

const DefaultAgeAfterRuns = 20

var _ Audit = (*JSONStore)(nil)

func AgeAfterRuns(cfg map[string]any) (int, error) {
	m, _ := cfg["memory"].(map[string]any)
	v, ok := m["age_after_runs"]
	if !ok {
		return DefaultAgeAfterRuns, nil
	}
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || n < 1 || math.Trunc(n) != n || n >= float64(math.MaxInt) {
		return 0, fmt.Errorf("memory.age_after_runs must be a positive integer")
	}
	return int(n), nil
}
func (s *JSONStore) packs() ([]PackUsage, error) {
	file, err := s.path("packs.jsonl")
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return []PackUsage{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []PackUsage{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 8<<20)
	for scanner.Scan() {
		var p PackUsage
		if err := json.Unmarshal(scanner.Bytes(), &p); err != nil {
			return nil, fmt.Errorf("memory: invalid pack usage: %w", err)
		}
		if p.Run == "" || p.Block == "" || p.Tokens < 0 {
			return nil, fmt.Errorf("memory: invalid pack usage fields")
		}
		p.Lessons = cleanList(p.Lessons)
		p.Available = cleanList(p.Available)
		out = append(out, p)
	}
	return out, scanner.Err()
}
func contains(list []string, id string) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}
func auditView(lessons []Lesson, packs []PackUsage, age int) AuditReport {
	report := AuditReport{Packs: packs, Lessons: []LessonUsage{}, Aged: []string{}}
	if age <= 0 {
		age = DefaultAgeAfterRuns
	}
	for _, l := range lessons {
		introduced := false
		baseline := ""
		idle := map[string]bool{}
		hits := map[string]bool{}
		for _, p := range packs {
			if !introduced && contains(p.Available, l.ID) {
				introduced = true
				baseline = p.Run
			}
			if contains(p.Lessons, l.ID) {
				introduced = true
				baseline = p.Run
				idle = map[string]bool{}
				hits[p.Run] = true
			} else if introduced && p.Run != baseline {
				idle[p.Run] = true
			}
		}
		protected := !l.Generated || l.Handwritten || l.SourceEvent == "handwritten"
		report.Lessons = append(report.Lessons, LessonUsage{ID: l.ID, Hits: len(hits), IdleRuns: len(idle), Protected: protected})
		if !protected && len(idle) >= age {
			report.Aged = append(report.Aged, l.ID)
		}
	}
	sort.Strings(report.Aged)
	return report
}
func prune(lessons []Lesson, ids []string) []Lesson {
	out := []Lesson{}
	for _, l := range lessons {
		if !contains(ids, l.ID) {
			out = append(out, l)
		}
	}
	return out
}

// RecordPack journals successful publication and ages generated lessons under
// the store transaction lock. Immediate replay does not append or inflate hits.
// Arrival order, rather than run-name sorting, defines distinct later runs.
func (s *JSONStore) RecordPack(p PackUsage, age int) (AuditReport, error) {
	report := AuditReport{}
	if p.Run == "" || p.Block == "" || p.Tokens < 0 || p.SHA256 == "" {
		return report, fmt.Errorf("memory: invalid published pack")
	}
	err := s.Update(func(lessons []Lesson) ([]Lesson, error) {
		packs, err := s.packs()
		if err != nil {
			return nil, err
		}
		p.Lessons = cleanList(p.Lessons)
		p.Available = []string{}
		for _, l := range lessons {
			p.Available = append(p.Available, l.ID)
		}
		for _, id := range p.Lessons {
			if !contains(p.Available, id) {
				return nil, fmt.Errorf("memory: published lesson %s no longer exists", id)
			}
		}
		if len(packs) == 0 || !samePack(packs[len(packs)-1], p) {
			packs = append(packs, p)
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			for _, entry := range packs {
				if err := enc.Encode(entry); err != nil {
					return nil, err
				}
			}
			if err := s.write("packs.jsonl", buf.Bytes()); err != nil {
				return nil, err
			}
		}
		report = auditView(lessons, packs, age)
		if err := s.rememberAged(lessons, report.Aged); err != nil {
			return nil, err
		}
		return prune(lessons, report.Aged), nil
	})
	return report, err
}

// Audit is read-only unless Apply is requested. Only explicitly generated
// records age; handwritten records and external context.lessons are untouched.
func (s *JSONStore) Audit(req AuditRequest) (AuditReport, error) {
	report := AuditReport{}
	if req.Apply {
		err := s.Update(func(lessons []Lesson) ([]Lesson, error) {
			packs, err := s.packs()
			if err != nil {
				return nil, err
			}
			report = auditView(lessons, packs, req.AgeAfterRuns)
			if err := s.rememberAged(lessons, report.Aged); err != nil {
				return nil, err
			}
			return prune(lessons, report.Aged), nil
		})
		return report, err
	}
	file, err := s.path("lessons.jsonl")
	if err != nil {
		return report, err
	}
	err = filelock.WithLock("memory:"+file, func() error {
		lessons, err := s.Lessons()
		if err != nil {
			return err
		}
		packs, err := s.packs()
		if err != nil {
			return err
		}
		report = auditView(lessons, packs, req.AgeAfterRuns)
		return nil
	}, filelock.Options{})
	return report, err
}

func samePack(a, b PackUsage) bool {
	return a.Run == b.Run && a.Block == b.Block && a.SHA256 == b.SHA256 && a.Tokens == b.Tokens && reflect.DeepEqual(a.Lessons, b.Lessons)
}
