package memory

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"sort"
)

// A tombstone retains only event counters, never lesson text or evidence.
// Without it the next ledger replay would resurrect an aged lesson.
type tombstone struct {
	ID          string         `json:"id"`
	Hits        int            `json:"hits"`
	Occurrences map[string]int `json:"occurrences"`
}

func (s *JSONStore) tombstones() (map[string]tombstone, error) {
	file, err := s.path("aged.jsonl")
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return map[string]tombstone{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]tombstone{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 8<<20)
	for scanner.Scan() {
		var t tombstone
		if err := json.Unmarshal(scanner.Bytes(), &t); err != nil {
			return nil, err
		}
		out[t.ID] = t
	}
	return out, scanner.Err()
}

// Caller holds the lesson transaction lock; publishing tombstones before the
// pruned store makes an interrupted write safe to retry.
func (s *JSONStore) rememberAged(lessons []Lesson, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	tombs, err := s.tombstones()
	if err != nil {
		return err
	}
	for _, l := range lessons {
		if contains(ids, l.ID) {
			tombs[l.ID] = tombstone{ID: l.ID, Hits: l.Hits, Occurrences: l.Occurrences}
		}
	}
	keys := []string{}
	for id := range tombs {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, id := range keys {
		if err := enc.Encode(tombs[id]); err != nil {
			return err
		}
	}
	return s.write("aged.jsonl", buf.Bytes())
}
