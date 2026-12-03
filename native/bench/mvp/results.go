package mvp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Summary rates use only valid scored attempts. Voids and driver errors remain
// visible in Attempted and Runs; they cannot inflate the success denominator.
type Summary struct {
	Attempted     int      `json:"attempted"`
	Valid         int      `json:"valid"`
	Passed        int      `json:"passed"`
	FirstPassRate *float64 `json:"first_pass_rate"`
}

type Document struct {
	SchemaVersion int      `json:"schema_version"`
	Version       string   `json:"version"`
	RecordedAt    string   `json:"recorded_at"`
	Driver        string   `json:"driver"`
	Runs          []Result `json:"runs"`
	Summary       Summary  `json:"summary"`
}

func NewDocument(version, driver string, runs []Result) (Document, error) {
	d := Document{SchemaVersion: 1, Version: version, RecordedAt: time.Now().UTC().Format(time.RFC3339Nano), Driver: driver, Runs: runs}
	if !releaseVersion.MatchString(version) || driver == "" || len(runs) == 0 {
		return d, fmt.Errorf("version, driver and at least one result are required")
	}
	d.Summary.Attempted = len(runs)
	first := 0
	for _, r := range runs {
		if r.Outcome == "passed" || r.Outcome == "failed" {
			d.Summary.Valid++
			if r.Outcome == "passed" {
				d.Summary.Passed++
			}
			if r.FirstPass {
				first++
			}
		}
	}
	if d.Summary.Valid > 0 {
		rate := float64(first) / float64(d.Summary.Valid)
		d.Summary.FirstPassRate = &rate
	}
	return d, nil
}

// Write installs a complete version file atomically and never replaces evidence.
func Write(path string, d Document) error {
	if !releaseVersion.MatchString(d.Version) || filepath.Base(path) != d.Version+".json" {
		return fmt.Errorf("results filename must be <version>.json")
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".bench-mvp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}
