package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1398ReadRecordHead(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".code-forge", "runs"), 0700); err != nil {
		t.Fatal(err)
	}
	big := `"body":"` + strings.Repeat("x", 70*1024) + `"`
	both := RecordHead{Status: "active", Workspace: "/w", HasStatus: true, HasWorkspace: true}
	// record "" writes no file.
	cases := []struct {
		name, id, record string
		want             RecordHead
	}{
		{"both keys", "r-both", `{"workspace":"/w","status":"active"}`, both},
		{"lone surrogate workspace", "r-surrogate", `{"workspace":"/w/\ud800","status":"active"}`, RecordHead{Status: "active", HasStatus: true}},
		{"keys past 64 KB", "r-big", `{` + big + `,"workspace":"/w","status":"active"}`, RecordHead{}},
		{"nested keys", "r-nested", `{"note":{"status":"ended","workspace":"/n"},"list":[{"status":"ended"}]}`, RecordHead{}},
		{"ended stops the read", "r-ended", `{"status":"ended",broken`, RecordHead{Status: "ended", HasStatus: true}},
		{"invalid run id", "Bad.ID", `{"workspace":"/w","status":"active"}`, RecordHead{}},
		{"missing file", "r-missing", "", RecordHead{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.record != "" {
				path := filepath.Join(home, ".code-forge", "runs", c.id+".json")
				if err := os.WriteFile(path, []byte(c.record), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := RecordParses()
			if got := ReadRecordHead(home, c.id); got != c.want {
				t.Errorf("head = %+v, want %+v", got, c.want)
			}
			if parses := RecordParses() - before; parses != 0 {
				t.Errorf("full record parses = %d, want 0", parses)
			}
		})
	}
}
