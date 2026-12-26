package review

import (
	"os"
	"path/filepath"
	"testing"
)

// b1219Repo: the block changes line 2 of app.go, whose last line is line 4;
// old.go (3 lines), empty.go and link.go (a symlink to old.go) are untouched,
// gone.go is deleted. newline: app.go ends with one.
func b1219Repo(t *testing.T, newline bool) (root, base string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	end := ""
	if newline {
		end = "\n"
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b1210Git(t, root, "init", "-q")
	write("app.go", "package app\nvar A = 1\nvar B = 2\nvar C = 3"+end)
	write("old.go", "package app\n\nvar Old = 1\n")
	write("gone.go", "package app\n\nvar Gone = 1\n")
	write("empty.go", "")
	if err := os.Symlink("old.go", filepath.Join(root, "link.go")); err != nil {
		t.Fatal(err)
	}
	b1210Git(t, root, "add", ".")
	b1210Git(t, root, "commit", "-q", "-m", "base")
	base = b1210Git(t, root, "rev-parse", "HEAD")
	write("app.go", "package app\nvar A = 9\nvar B = 2\nvar C = 3"+end)
	if err := os.Remove(filepath.Join(root, "gone.go")); err != nil {
		t.Fatal(err)
	}
	return root, base
}

func TestB1219OutOfRangeStaysWithBlock(t *testing.T) {
	root, base := b1219Repo(t, true)
	for _, tc := range []struct {
		name, file string
		start, end int
	}{
		{"start-and-end-past-the-end", "app.go", 40, 41},
		{"first-line-past-the-end", "app.go", 5, 5},
		{"only-end-past-the-end", "app.go", 3, 5},
		{"untouched-file", "old.go", 4, 4},
		{"empty-file", "empty.go", 1, 1},
		{"deleted-file", "gone.go", 3, 3},
		{"symlink", "link.go", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := b1210Finding("F1", tc.file, tc.start, tc.end, "warning")
			kept, pre := SplitPreExisting(root, base, []any{f})
			if len(kept) != 1 || len(pre) != 0 {
				t.Fatalf("%s:%d-%d: want 1 kept, 0 pre-existing; got %d kept, %d pre-existing", tc.file, tc.start, tc.end, len(kept), len(pre))
			}
			if got := asObject(kept[0]); got.Get("id") != "F1" || got.Get("pre_existing") != nil {
				t.Fatalf("kept finding changed: %v", got)
			}
		})
	}

	t.Run("opens-a-fix-round", func(t *testing.T) {
		// F2 cites the same file's last line: one file, both answers.
		state, rows := b1210Round(t, root, base,
			b1210Finding("F1", "app.go", 5, 5, "critical"), b1210Finding("F2", "app.go", 4, 4, "critical"))
		if open := b1210OpenIDs(state); len(open) != 1 || open[0] != "F1" {
			t.Fatalf("want F1 open, got %v", open)
		}
		if pre := b1210Events(rows, "review.pre_existing"); len(pre) != 1 || pre[0].Get("finding") != "F2" {
			t.Fatalf("want F2 as the one pre-existing row, got %v", pre)
		}
	})
}

func TestB1219LastLineStillPreExisting(t *testing.T) {
	for name, newline := range map[string]bool{"with-newline": true, "without-newline": false} {
		t.Run(name, func(t *testing.T) {
			root, base := b1219Repo(t, newline)
			for _, start := range []int{3, 4} {
				kept, pre := SplitPreExisting(root, base, []any{b1210Finding("F1", "app.go", start, 4, "warning")})
				if len(kept) != 0 || len(pre) != 1 || asObject(pre[0]).Get("pre_existing") != true {
					t.Fatalf("lines %d-4 of 4: want 1 pre-existing; got %d kept, %d pre-existing", start, len(kept), len(pre))
				}
			}
		})
	}
}
