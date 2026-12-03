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
		tombs, err := s.tombstones()
		if err != nil {
			return nil, err
		}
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
			eventID := fmt.Sprintf("%x", sha256.Sum256([]byte(e.Run+":"+e.ID)))
			seen := 1
			if e.Kind == "papercut" {
				seen = e.Seen
			}
			i, ok := index[id]
			if !ok {
				tomb := tombs[id]
				if seen <= tomb.Occurrences[eventID] {
					continue
				}
				counters := map[string]int{}
				for key, n := range tomb.Occurrences {
					counters[key] = n
				}
				i = len(lessons)
				index[id] = i
				lessons = append(lessons, Lesson{Generated: true, ID: id, Text: e.Text, SourceEvent: e.Kind, Created: e.Created, Hits: tomb.Hits, Occurrences: counters})
			}
			l := &lessons[i]
			if l.Handwritten {
				continue
			}
			if l.Occurrences == nil {
				l.Occurrences = map[string]int{}
			}

			if seen <= l.Occurrences[eventID] {
				continue
			}
			if e.Kind == "papercut" {
				p := Provenance{Run: e.Run, Block: e.Block, Fingerprint: e.Key}
				found := false
				for _, old := range l.Provenance {
					if old == p {
						found = true
					}
				}
				if !found {
					l.Provenance = append(l.Provenance, p)
				}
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
