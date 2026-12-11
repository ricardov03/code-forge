package main

import (
	"strings"
	"testing"
)

func TestB1307PlanDiffNoStaleContext(t *testing.T) {
	t.Run("dry-run platform pins", func(t *testing.T) {
		f := newFixture(t, fixtureOpts{native: true})
		r := f.runGo(parityCase{args: []string{"release", "minor", "--dry-run", "--date", date}})
		if r.code != 0 {
			t.Fatalf("dry run exit %d\n%s\n%s", r.code, r.stdout, r.stderr)
		}
		for _, file := range []struct{ name, indent string }{
			{"package.json", "    "},
			{"npm-shrinkwrap.json", "        "},
		} {
			_, section, ok := strings.Cut(r.stdout, "\n"+file.name+": ")
			if !ok {
				t.Fatalf("missing %s plan\n%s", file.name, r.stdout)
			}
			_, section, _ = strings.Cut(section, "\n")
			var lines []string
			for _, line := range strings.Split(section, "\n") {
				if !strings.HasPrefix(line, "    ") {
					break
				}
				lines = append(lines, line)
			}
			diff := strings.Join(lines, "\n") + "\n"
			want := "      " + strings.TrimSuffix(file.indent, "  ") + "\"optionalDependencies\": {\n"
			for i, target := range []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64"} {
				comma := ","
				if i == 3 {
					comma = ""
				}
				old := file.indent + "\"@example/pkg-" + target + "\": \"0.21.0\"" + comma
				next := strings.Replace(old, "0.21.0", "0.22.0", 1)
				if got := strings.Count(diff, old+"\n"); got != 1 {
					t.Errorf("%s old pin %s appears %d times; want once, only as a deletion\n%s", file.name, target, got, diff)
				}
				want += "    - " + old + "\n    + " + next + "\n"
			}
			if got := strings.Count(diff, want); got != 1 {
				t.Errorf("%s adjacent changes appear %d times; want one unchanged context line followed by each deletion/addition once\nwant:\n%s\ngot:\n%s", file.name, got, want, diff)
			}
		}
	})
	t.Run("boundaries and separated changes", func(t *testing.T) {
		for _, tc := range []struct{ name, before, after, want string }{
			{"first line", "old1\nold2\ntail", "new1\nnew2\ntail", "- old1\n+ new1\n- old2\n+ new2"},
			{"separated", "head\nold1\nmiddle\nold2", "head\nnew1\nmiddle\nnew2", "  head\n- old1\n+ new1\n  middle\n- old2\n+ new2"},
			{"unchanged", "head\ntail", "head\ntail", ""},
		} {
			if got := strings.Join(lineDiff(tc.before, tc.after, 3), "\n"); got != tc.want {
				t.Errorf("%s diff = %q; want %q", tc.name, got, tc.want)
			}
		}
	})
}
