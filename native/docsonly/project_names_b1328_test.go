package docsonly

import (
	"bytes"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Keep the former pattern independent of the implementation, and keep its names split.
var b1328Names = []string{"condo" + "mera", "finance" + "360"}
var b1328Pattern = regexp.MustCompile("(?i)" + strings.Join(b1328Names, "|"))

func TestB1328ProjectNameHitsMatchesPattern(t *testing.T) {
	a, b := b1328Names[0], b1328Names[1]
	cases := []struct {
		text string
		want int
	}{
		{"", 0},
		{"neutral example library", 0},
		{a, 1},
		{b, 1},
		{strings.ToUpper(a) + " " + strings.ToUpper(b), 2},
		{a + b + a, 3},
		{strings.Repeat(b, 4), 4},
		{"prefix" + a + "suffix", 1},
		{a[:len(a)-1], 0},
		{a[:3] + " " + a[3:], 0},
		{a[:3] + "界" + a[3:], 0},
		{strings.ReplaceAll(b, "i", "\u0130"), 0}, // ToLower would introduce a false hit.
		{strings.ReplaceAll(b, "i", "\u0131"), 0},
		{"é界\u017f" + a + "\u212a" + b + "😀", 2},
		{"\xff\xfe" + a + "\x00" + b, 2},
	}
	for i, tc := range cases {
		oracle := len(b1328Pattern.FindAllStringIndex(tc.text, -1))
		if oracle != tc.want {
			t.Fatalf("table case %d: oracle=%d, want=%d", i, oracle, tc.want)
		}
		if got := ProjectNameHits([]byte(tc.text)); got != oracle {
			t.Errorf("table case %d: hits=%d, oracle=%d", i, got, oracle)
		}
	}
	if got := ProjectNameHits(nil); got != 0 {
		t.Errorf("nil: hits=%d, want=0", got)
	}

	rng := rand.New(rand.NewSource(1328))
	separators := []string{"", " ", "é", "界", "\u017f", "\u212a", "\u0130", "\u0131", "\xff", "\x00"}
	total := 0
	for i := 0; i < 400; i++ {
		var text strings.Builder
		for j := 0; j < 24; j++ {
			name := []byte(b1328Names[rng.Intn(len(b1328Names))])
			for k, c := range name {
				if c >= 'a' && c <= 'z' && rng.Intn(2) == 0 {
					name[k] = c - ('a' - 'A')
				}
			}
			if rng.Intn(3) == 0 {
				cut := 1 + rng.Intn(len(name)-1)
				text.Write(name[:cut])
				text.WriteString(separators[1+rng.Intn(len(separators)-1)])
				text.Write(name[cut:])
			} else {
				text.Write(name)
			}
			text.WriteString(separators[rng.Intn(len(separators))])
		}
		body := text.String()
		want := len(b1328Pattern.FindAllStringIndex(body, -1))
		total += want
		if got := ProjectNameHits([]byte(body)); got != want {
			t.Fatalf("generated case %d: hits=%d, oracle=%d", i, got, want)
		}
	}
	if total == 0 {
		t.Fatal("generated cases did not exercise any hits")
	}
	t.Logf("matched oracle on %d table cases and 400 generated cases (%d generated hits)", len(cases), total)
}

func TestB1328ProjectNameHitsFaster(t *testing.T) {
	// Mixed case and Unicode exercise normalization, with no excluded name.
	text := bytes.Repeat([]byte("A neutral EXAMPLE library with numbers 0123456789 and é界.\n"), 65536)
	best := func(count func([]byte) int) time.Duration {
		t.Helper()
		var fastest time.Duration
		for i := 0; i < 3; i++ {
			start := time.Now()
			hits := count(text)
			elapsed := time.Since(start)
			if hits != 0 {
				t.Fatalf("no-hit fixture: hits=%d, want=0", hits)
			}
			if i == 0 || elapsed < fastest {
				fastest = elapsed
			}
		}
		return fastest
	}
	old := best(func(text []byte) int { return len(b1328Pattern.FindAllIndex(text, -1)) })
	current := best(ProjectNameHits)
	t.Logf("bytes=%d old=%s new=%s speedup=%.2fx (best of 3 each)", len(text), old, current, float64(old)/float64(current))
	if current*3 > old {
		t.Fatalf("matcher must be at least 3x faster: new*3=%s > old=%s", current*3, old)
	}
}
