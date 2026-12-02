package memory

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
)

var _ Capture = (*JSONStore)(nil)

// Capture accepts only confirmed evidence, keeps one lesson per semantic key,
// and remembers event counters so replay and cumulative papercut snapshots do
// not inflate hits. No raw transcript, stderr or model output is retained.
func (s *JSONStore) Capture(events []Event) (int, error) {
	events = append([]Event{}, events...)
	sort.Slice(events, func(i, j int) bool {
		if events[i].Created != events[j].Created {
			return events[i].Created < events[j].Created
		}
		return events[i].ID < events[j].ID
	})
	changed := 0
	err := s.Update(func(lessons []Lesson) ([]Lesson, error) {
		index := map[string]int{}
		for i, l := range lessons {
			index[l.ID] = i
		}
		for _, e := range events {
			if !e.Confirmed || strings.TrimSpace(e.Evidence) == "" || e.ID == "" || e.Key == "" || e.Kind == "papercut" && e.Seen < 2 {
				continue
			}
			switch e.Kind {
			case "review", "gate", "waiver", "flaky", "papercut":
			default:
				continue
			}
			id := fmt.Sprintf("L-%x", sha256.Sum256([]byte(e.Kind+":"+e.Key)))[:18]
			i, ok := index[id]
			if !ok {
				i = len(lessons)
				index[id] = i
				lessons = append(lessons, Lesson{ID: id, Text: e.Text, SourceEvent: e.Kind, Created: e.Created, Occurrences: map[string]int{}})
			}
			l := &lessons[i]
			if l.Handwritten {
				continue
			}
			if l.Occurrences == nil {
				l.Occurrences = map[string]int{}
			}
			eventID := fmt.Sprintf("%x", sha256.Sum256([]byte(e.Run+":"+e.ID)))
			seen := 1
			if e.Kind == "papercut" {
				seen = e.Seen
			}
			if seen <= l.Occurrences[eventID] {
				continue
			}
			l.Hits += seen - l.Occurrences[eventID]
			l.Occurrences[eventID] = seen
			l.Files = cleanList(append(l.Files, e.Files...))
			l.Tags = cleanList(append(l.Tags, e.Tags...))
			changed++
		}
		return lessons, nil
	})
	return changed, err
}
