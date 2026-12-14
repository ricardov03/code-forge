// Package docsonly lets a CI gate accept a commit with no green CI run of its own when every commit
// since the nearest ancestor with a green CI run touches documentation only (B1190). A docs stamp,
// a README fix or a changelog line then costs no full CI wait before a release or a land.
//
// The documentation set is a fixed allow-list (IsDocsPath). Any other file, a red run on the way
// back, a gh error, the root commit or MaxDepth commits without a green run each refuse, and the
// caller keeps its old rule: a green run for the exact commit.
package docsonly

import (
	"fmt"
	"sort"
	"strings"
)

// MaxDepth is how many commits Find walks back from the commit under check.
const MaxDepth = 20

// edgeSegments are path parts that make any file inside them non-docs, even a .md: tests and
// fixtures read these, and vendored or installed trees are code.
var edgeSegments = map[string]bool{
	"testdata": true, "fixtures": true, "__fixtures__": true, "__snapshots__": true, "golden": true, "goldens": true,
	"vendor": true, "node_modules": true,
}

// IsDocsPath reports whether a repository path (slash separated, relative to the repository root)
// is documentation that no build, test or CI check reads as code:
//   - any file under docs/ except docs/reference/ (generated pages and JSON that CI checks
//     with config-doc --check and gen-commands-doc --check, and that tests read);
//   - a .md file at the repository root (README.md, CHANGELOG.md, ...);
//   - a .md file under skill/ except skill/scripts/.
//
// A path with a testdata, fixtures, golden, vendor or node_modules part is never docs. Everything
// else (native/, test/, scripts/, .github/, schema/, examples/, bin/, package.json, a skill
// script, a .md file inside native/ that Go embeds) is not docs.
func IsDocsPath(p string) bool {
	p = strings.TrimPrefix(strings.TrimSpace(p), "./")
	if p == "" || strings.HasPrefix(p, "/") {
		return false
	}
	parts := strings.Split(p, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || edgeSegments[strings.ToLower(part)] {
			return false
		}
	}
	md := strings.HasSuffix(strings.ToLower(p), ".md")
	switch {
	case len(parts) == 1:
		return md
	case parts[0] == "docs":
		return parts[1] != "reference"
	case parts[0] == "skill":
		return md && parts[1] != "scripts"
	}
	return false
}

// State is the CI state of one commit.
type State int

const (
	// None: no run, or runs still going, and none red.
	None State = iota
	// Green: completed and successful.
	Green
	// Red: a completed run failed.
	Red
)

// Probe reads the CI state of sha. detail names the run state for a message; err is a gh failure.
type Probe func(sha string) (state State, detail string, err error)

// Git runs one git command in the repository and returns its stdout.
type Git func(args ...string) (string, error)

// Result is what Find found. Base is "" when the commit is not accepted; Refusal then says why.
type Result struct {
	Base    string
	Commits int
	Files   []string
	Refusal string
}

// Find walks the first-parent history back from head (whose own CI is not green and not red)
// to the nearest commit with a green CI run. It accepts when every commit on the way changes
// only docs paths, and returns that green base and the sorted docs files changed since it.
func Find(git Git, probe Probe, head string) Result {
	cur, files := head, map[string]bool{}
	for i := 0; i < MaxDepth; i++ {
		parentOut, err := git("rev-parse", "--verify", "--quiet", cur+"^1")
		parent := strings.TrimSpace(parentOut)
		if err != nil || parent == "" {
			return Result{Refusal: "reached the first commit " + short(cur) + " with no green CI run"}
		}
		out, err := git("diff", "--no-renames", "--name-only", "-z", parent, cur)
		if err != nil {
			return Result{Refusal: "cannot list the files of " + short(cur) + ": " + firstLine(err.Error())}
		}
		for _, f := range strings.Split(out, "\x00") {
			if f = strings.TrimSpace(f); f == "" {
				continue
			}
			if !IsDocsPath(f) {
				return Result{Refusal: "commit " + short(cur) + " changes " + f + ", which is not a docs file"}
			}
			files[f] = true
		}
		state, detail, perr := probe(parent)
		if perr != nil {
			return Result{Refusal: "cannot read CI runs for " + short(parent) + ": " + firstLine(perr.Error())}
		}
		switch state {
		case Green:
			list := make([]string, 0, len(files))
			for f := range files {
				list = append(list, f)
			}
			sort.Strings(list)
			return Result{Base: parent, Commits: i + 1, Files: list}
		case Red:
			return Result{Refusal: "the nearest checked base " + short(parent) + " is red (" + detail + ")"}
		}
		cur = parent
	}
	return Result{Refusal: fmt.Sprintf("no green CI run within %d commits", MaxDepth)}
}

// Note is the one line a gate prints when it accepts: the green base and the docs-only files.
func (r Result) Note(head string) string {
	return fmt.Sprintf("CI for %s: docs-only since green base %s (%d commit(s), CI green on the base): %s",
		head, r.Base, r.Commits, strings.Join(r.Files, ", "))
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func firstLine(s string) string { return strings.SplitN(strings.TrimSpace(s), "\n", 2)[0] }

// Checker runs the checks CI runs on docs files against the docs-only range base..head (files
// are Result.Files). It returns "" when they pass, else the first failure.
type Checker func(git Git, base, head string, files []string) string

// FindChecked is Find, then check on what Find accepted: docs-only acceptance never skips the
// docs checks CI would run on those files. A failing check refuses, and the caller keeps its old
// rule (a green run for the exact commit).
func FindChecked(git Git, probe Probe, head string, check Checker) Result {
	r := Find(git, probe, head)
	if r.Base == "" || check == nil {
		return r
	}
	if msg := check(git, r.Base, head, r.Files); msg != "" {
		return Result{Refusal: "a docs check CI runs fails: " + msg}
	}
	return r
}

// projectNames lists the names of the real projects code-forge never names in any package or
// repository content (B690b). They are built from parts so no file holds either one.
var projectNames = []string{"condo" + "mera", "finance" + "360"}

// ProjectNameHits counts the excluded project names in text (B690b).
func ProjectNameHits(text []byte) int {
	// The patterns are ASCII. These are exactly their regexp (?i) folds; general
	// Unicode lowercasing would also turn U+0130 into an ASCII i and add false hits.
	folded := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		case r == '\u017f':
			return 's'
		case r == '\u212a':
			return 'k'
		}
		return r
	}, string(text))
	next := make([]int, len(projectNames))
	for i := range next {
		next[i] = -1
	}
	hits, offset := 0, 0
	for offset < len(folded) {
		start, width := len(folded), 0
		for i, name := range projectNames {
			// Keep later matches cached, so repeated hits never rescan the tail.
			if next[i] < offset {
				next[i] = len(folded)
				if at := strings.Index(folded[offset:], name); at >= 0 {
					next[i] = offset + at
				}
			}
			if next[i] < start {
				start, width = next[i], len(name)
			}
		}
		if width == 0 {
			break
		}
		hits++
		offset = start + width // Leftmost, non-overlapping; the first alternative wins ties.
	}
	return hits
}

// ProjectNamesSkipped reports whether the B690b sweep skips a repository path: docs/design is the
// maintainer's private note and never ships.
func ProjectNamesSkipped(p string) bool {
	return p == "docs/design" || strings.HasPrefix(p, "docs/design/")
}

// NamesCheck is the B690b sweep on the docs files as head has them: a file that names an
// excluded project refuses. A file head deleted has nothing to sweep.
func NamesCheck(git Git, _, head string, files []string) string {
	for _, f := range files {
		if ProjectNamesSkipped(f) {
			continue
		}
		body, err := git("show", head+":"+f)
		if err != nil {
			continue
		}
		if ProjectNameHits([]byte(body)) > 0 {
			return f + " names a project code-forge never names (B690b no-project-names sweep)"
		}
	}
	return ""
}
