package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestB1162ReportReadRowsDirectoryOperation(t *testing.T) {
	for _, tc := range []struct {
		name, op string
		listing  bool
	}{
		{"directory listing", "scandir", true},
		{"ledger file read", "read", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "fixture.jsonl")
			if tc.listing {
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				dir = path // Listing a regular file fails without relying on permissions.
			} else if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			_, _, err := reportReadRows(dir, "fixture")
			var pe *os.PathError
			if !errors.As(err, &pe) || pe.Op != tc.op || pe.Path != path {
				t.Fatalf("read error = %v; want %s %q", err, tc.op, path)
			}
			want := "EISDIR: illegal operation on a directory, read"
			if tc.listing {
				want = "ENOTDIR: not a directory, scandir '" + path + "'"
			}
			if got := rpIOMessage(err, ""); got != want {
				t.Fatalf("report error = %q; want %q", got, want)
			}
		})
	}
}
