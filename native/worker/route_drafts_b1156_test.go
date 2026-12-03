package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1156TicketVendorExclusions(t *testing.T) {
	for _, c := range []struct {
		name             string
		marker, override bool
		want             string
	}{{"generated", true, false, "services/api/vendor/**"}, {"ordinary-source", false, false, ""}, {"explicit-empty", true, true, ""}} {
		t.Run(c.name, func(t *testing.T) {
			fx := newB488Fix(t)
			file := "services/api/vendor/example/lib.go"
			writeJSON(t, filepath.Join(fx.root, file), "package lib\n")
			if c.marker {
				writeJSON(t, filepath.Join(fx.root, "services/api/vendor/modules.txt"), "# example\n")
			}
			clock := fixedNow
			r := fx.runner(&clock)
			cfg := map[string]any{}
			if c.override {
				cfg["review"] = map[string]any{"exclude": []any{}}
			}
			rule, err := r.exclusion(file, cfg)
			if err != nil || rule != c.want {
				t.Fatalf("ticket exclusion=%q err=%v want=%q", rule, err, c.want)
			}
		})
	}
}

func TestB1156WatchVendorExclusions(t *testing.T) {
	for _, marked := range []bool{true, false} {
		t.Run(map[bool]string{true: "generated", false: "ordinary-source"}[marked], func(t *testing.T) {
			fx := newWatchFix(t)
			fx.start(t)
			files := map[string]string{"src/vendor/example/lib.go": "package lib\n"}
			if marked {
				files["src/vendor/modules.txt"] = "# example\n"
			}
			fx.commit(t, files)
			var now int64 = 1000
			w := fx.watch(&now)
			for _, at := range []int64{1000, 16000} {
				now = at
				if err := w.Tick(nil); err != nil {
					t.Fatal(err)
				}
			}
			tickets, err := filepath.Glob(filepath.Join(QueueDir(fx.root), "*.json"))
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if marked {
				want = 0
			}
			if len(tickets) != want {
				t.Fatalf("watch queued %d files want %d: %v", len(tickets), want, tickets)
			}
			if !marked {
				raw, err := os.ReadFile(tickets[0])
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(raw), `"file":"src/vendor/example/lib.go"`) {
					t.Fatalf("wrong source ticket: %s", raw)
				}
			}
		})
	}
}
