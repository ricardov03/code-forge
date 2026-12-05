package releasecheck

// The shipped-docs check (B1224): every docs/ path that the package's own customer text names
// must be in the npm package. The 1.1.0 CHANGELOG, skill/SKILL.md and README.md named
// docs/hook.md while package.json "files" shipped only docs/reference, so customers got a
// dead pointer.
//
// Rule:
//   - It runs only for a package.json that is not private and has a "files" list (without one,
//     npm ships every file).
//   - It reads README.md, every skill/**/*.md, and the CHANGELOG.md section being released:
//     [Unreleased] when it has entries, else the newest released version.
//   - A Markdown link whose target resolves to docs/... always counts: it must name a file that
//     exists and that "files" ships.
//   - A plain or code-span mention of docs/<path>.<ext> counts only when that file exists in the
//     repository. A path the repository does not have (docs/architecture.md, named as a file the
//     customer writes in their own project) is the customer's, never the package's.
//   - A path that "files" excludes with a "!" entry (for example "!docs/testing.md") is declared
//     maintainer-only and never counts.
//
// The package file list is computed from the "files" entries (exact path, a folder and all it
// holds, or a glob with *, ** and ?; later entries win, "!" excludes), with no npm run and no
// network. `npm pack --dry-run` stays the release's own size and content check.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	sdLinkRe    = regexp.MustCompile(`\]\(\s*<?([^)\s>]+)>?`)
	sdLinkDefRe = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s*<?(\S+?)>?(?:\s|$)`)
	sdMentionRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_./-])((?:\.\./)*docs/[A-Za-z0-9_./-]*\.[A-Za-z0-9]+)`)
)

// filesRule is one package.json "files" entry as a matcher.
type filesRule struct {
	neg bool
	re  *regexp.Regexp
}

func globRegexp(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func filesRules(files []string) []filesRule {
	var out []filesRule
	for _, f := range files {
		neg := strings.HasPrefix(f, "!")
		f = strings.TrimPrefix(f, "!")
		f = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(f), "./"), "/")
		if f == "" {
			continue
		}
		out = append(out, filesRule{neg: neg, re: globRegexp(f)})
	}
	return out
}

// matches reports whether the rule names p itself or a folder that holds p.
func (r filesRule) matches(p string) bool {
	for q := p; ; {
		if r.re.MatchString(q) {
			return true
		}
		i := strings.LastIndexByte(q, '/')
		if i < 0 {
			return false
		}
		q = q[:i]
	}
}

// Ship states of one path against the "files" list.
const (
	shipYes      = "shipped"
	shipNegated  = "negated"
	shipUnlisted = "unlisted"
)

func shipState(rules []filesRule, p string) string {
	state := shipUnlisted
	for _, r := range rules {
		if r.matches(p) {
			if r.neg {
				state = shipNegated
			} else {
				state = shipYes
			}
		}
	}
	return state
}

// DocRef is one docs/ path named in a scanned file; Line is 1-based.
type DocRef struct {
	File string
	Line int
	Path string
	Link bool
}

// docRefs lists the docs/ paths that text (the file rel, lines from offset+1) names.
func docRefs(rel, text string, offset int) []DocRef {
	var out []DocRef
	dir := path.Dir(rel)
	for i, line := range strings.Split(text, "\n") {
		seen := map[string]bool{}
		add := func(p string, link bool) {
			if !strings.HasPrefix(p, "docs/") || seen[p] {
				return
			}
			seen[p] = true
			out = append(out, DocRef{File: rel, Line: offset + i + 1, Path: p, Link: link})
		}
		var targets []string
		for _, m := range sdLinkRe.FindAllStringSubmatch(line, -1) {
			targets = append(targets, m[1])
		}
		if m := sdLinkDefRe.FindStringSubmatch(line); m != nil {
			targets = append(targets, m[1])
		}
		for _, t := range targets {
			if strings.Contains(t, "://") || strings.HasPrefix(t, "mailto:") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "/") {
				continue
			}
			if j := strings.IndexAny(t, "#?"); j >= 0 {
				t = t[:j]
			}
			add(path.Clean(path.Join(dir, t)), true)
		}
		for _, m := range sdMentionRe.FindAllStringSubmatch(line, -1) {
			p := m[1]
			for strings.HasPrefix(p, "../") {
				p = p[3:]
			}
			add(path.Clean(p), false)
		}
	}
	return out
}

// releasedSection is the CHANGELOG section being released: [Unreleased] when it has entries,
// else the newest released version. It returns the section text, its first line's 0-based
// index and its title ("" when there is none).
func releasedSection(text string) (string, int, string) {
	lines := strings.Split(text, "\n")
	start, end := unreleased(lines)
	if start >= 0 {
		for i := start + 1; i < end; i++ {
			if clBulletRe.MatchString(lines[i]) {
				return strings.Join(lines[start:end], "\n"), start, "[Unreleased]"
			}
		}
	}
	for i, l := range lines {
		if clReleasedRe.MatchString(l) {
			j := i + 1
			for j < len(lines) && !strings.HasPrefix(lines[j], "## ") && !clLinkDefRe.MatchString(lines[j]) {
				j++
			}
			title := strings.TrimSpace(strings.TrimPrefix(l, "## "))
			if k := strings.IndexByte(title, ']'); k >= 0 {
				title = title[:k+1]
			}
			return strings.Join(lines[i:j], "\n"), i, title
		}
	}
	return "", 0, ""
}

// ShippedDocs is the docs-ship check of the project at root.
func ShippedDocs(root string) Check {
	const name = "docs-ship"
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return Check{Name: name, Status: Skip, Detail: "no package.json"}
	}
	var pkg struct {
		Private bool            `json:"private"`
		Files   json.RawMessage `json:"files"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return Check{Name: name, Status: Skip, Detail: "package.json is not valid JSON"}
	}
	if pkg.Private {
		return Check{Name: name, Status: Skip, Detail: "private package: nothing is published"}
	}
	var files []string
	if len(pkg.Files) == 0 || string(pkg.Files) == "null" {
		return Check{Name: name, Status: Skip, Detail: `package.json has no "files" list: npm ships every file`}
	}
	if err := json.Unmarshal(pkg.Files, &files); err != nil {
		return Check{Name: name, Status: Fail, Detail: `package.json "files" is not a list of strings`, Fix: `fix package.json "files"`}
	}
	rules := filesRules(files)

	var refs []DocRef
	scanned := []string{}
	if b, err := os.ReadFile(filepath.Join(root, "README.md")); err == nil {
		refs = append(refs, docRefs("README.md", string(b), 0)...)
		scanned = append(scanned, "README.md")
	}
	var skillFiles []string
	_ = filepath.WalkDir(filepath.Join(root, "skill"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			if rel, rerr := filepath.Rel(root, p); rerr == nil {
				skillFiles = append(skillFiles, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(skillFiles)
	for _, rel := range skillFiles {
		if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			refs = append(refs, docRefs(rel, string(b), 0)...)
		}
	}
	if len(skillFiles) > 0 {
		scanned = append(scanned, "skill/")
	}
	if b, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md")); err == nil {
		if section, at, title := releasedSection(string(b)); title != "" {
			refs = append(refs, docRefs("CHANGELOG.md", section, at)...)
			scanned = append(scanned, "CHANGELOG.md "+title)
		}
	}

	exists := func(p string) bool {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
		return err == nil && info.Mode().IsRegular()
	}
	var problems []string
	counted := map[string]bool{}
	for _, r := range refs {
		state := shipState(rules, r.Path)
		if state == shipNegated {
			continue
		}
		have := exists(r.Path)
		where := fmt.Sprintf("%s:%d", r.File, r.Line)
		switch {
		case !have && r.Link:
			problems = append(problems, where+" links "+r.Path+", which does not exist")
		case !have:
			continue // the customer's own project file
		case state == shipUnlisted:
			problems = append(problems, where+" names "+r.Path+", which the package does not ship")
		default:
			counted[r.Path] = true
		}
	}
	if len(scanned) == 0 {
		return Check{Name: name, Status: OK, Detail: "no README.md, skill/ or CHANGELOG.md names a doc"}
	}
	if len(problems) > 0 {
		detail := fmt.Sprintf("%d docs path(s) named in %s are not in the package: %s", len(problems), strings.Join(scanned, ", "),
			strings.Join(problems[:min(10, len(problems))], "; "))
		if len(problems) > 10 {
			detail += fmt.Sprintf("; and %d more", len(problems)-10)
		}
		return Check{Name: name, Status: Fail, Detail: detail,
			Fix: `add each doc to package.json "files" (for example "docs/*.md"), fix the link, or mark a maintainer-only doc with "!docs/<file>"`}
	}
	return Check{Name: name, Status: OK, Detail: fmt.Sprintf("%d docs file(s) named in %s are in the package", len(counted), strings.Join(scanned, ", "))}
}
