// Package memory defines the local, optional lesson module. Implementations do
// not need a database, a model provider, or network access.
package memory

// Store makes lesson reads and read-modify-write transactions replaceable.
// Update must hold an exclusive lock and publish the complete result atomically.
type Store interface {
	Lessons() ([]Lesson, error)
	Update(func([]Lesson) ([]Lesson, error)) error
}

// Capture consumes confirmed events supplied by a trusted ledger adapter.
type Capture interface{ Capture([]Event) (int, error) }

// Pick selects relevant lessons without changing their provenance.
type Pick interface{ Pick(Query) ([]Lesson, error) }

// Audit reports usage and optionally ages generated lessons.
type Audit interface {
	Audit(AuditRequest) (AuditReport, error)
}

type Event struct {
	ID, Run, Block, Kind, Key, Text, Evidence, Created string
	Files, Tags                                        []string
	Confirmed                                          bool
	Seen                                               int
}
type Query struct {
	Files []string
	Text  string
	Lines int
}
type AuditRequest struct {
	AgeAfterRuns int
	Apply        bool
}
type PackUsage struct {
	Run     string   `json:"run"`
	Block   string   `json:"block"`
	Tokens  int      `json:"tokens"`
	Lessons []string `json:"lessons"`
}
type AuditReport struct {
	Packs []PackUsage `json:"packs"`
	Aged  []string    `json:"aged"`
}

// Enabled defaults on, including when the section has not been configured.
func Enabled(cfg map[string]any) bool {
	m, _ := cfg["memory"].(map[string]any)
	return m["enabled"] != false
}
