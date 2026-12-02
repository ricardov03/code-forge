package worker

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestB1042TrivialBatch(t *testing.T) {
	clock := fixedNow
	fx, w, stderr := b497Fixture(t, &clock)
	fx.blocksRecord(t, `,"blocks":{"L":{"base_sha":"e64a56881e75eab80bd5dcda472ab5182c0b9604","owned_files":["a.txt","b.txt"],"kind":"trivial"}}`)
	b545Write("b.txt", "one\ntwo\n")(fx.root)
	w.Cfg = b492Cfg(t, b545Cfg)
	bin, err := filepath.Abs(filepath.Join("testdata", "b545_fake_light.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w.SessionDeps.Bins = map[string]string{"claude": bin}
	ids := []string{fx.ticket(t, "r1", "L", "a.txt", sha(readFile(t, filepath.Join(fx.root, "a.txt")))), fx.ticket(t, "r1", "L", "b.txt", sha(readFile(t, filepath.Join(fx.root, "b.txt"))))}
	for _, id := range ids {
		done, poison, err := w.RunTicket(id)
		if err != nil || done != 1 || poison {
			t.Fatalf("ticket %s: %d %v %v", id, done, poison, err)
		}
	}
	if strings.Count(stderr.String(), "level=L2") != 1 {
		t.Fatalf("trivial must use one batch session: %s", stderr.String())
	}
	got := b497Files(t, fx, ids)
	if !strings.Contains(got, `"lens":"quick"`) || strings.Count(got, `"event":"review.approved"`) != 2 {
		t.Fatalf("missing quick signed approvals: %s", got)
	}
}
