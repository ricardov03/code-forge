// Package whatsnew renders bounded changelog digests for models.
package whatsnew

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// MaxLines and MaxBytes bound digests, including their overflow pointer.
const MaxLines = 60
const MaxBytes = 6144

var (
	headingRE    = regexp.MustCompile(`^## \[([^\]]+)\](\s.*|$)`)
	codeRE       = regexp.MustCompile("`([^`\n]+)`")
	commandRE    = regexp.MustCompile(`\bcode-forge ([a-z][a-z0-9-]*)\b`)
	subcommandRE = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	flagRE       = regexp.MustCompile(`(?:^|[^a-zA-Z0-9_-])(--[a-z][a-z0-9-]*)\b`)
	keyRE        = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
)

type release struct {
	version version
	heading string
	lines   []string
}

// Digest renders releases with from < v <= to, newest first. An absent,
// invalid or unknown from selects only the newest release at or below to.
// Unreleased sections are excluded. Empty selections return an empty string.
func Digest(changelog []byte, from, to, notesPath string) string {
	upper, ok := parseVersion(to)
	if !ok {
		return ""
	}
	var releases []release
	current := -1
	continuation := false
	for _, line := range strings.Split(string(changelog), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "## ") {
			current, continuation = -1, false
			match := headingRE.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			v, valid := parseVersion(match[1])
			if !valid {
				continue
			}
			releases = append(releases, release{version: v, heading: "## " + match[1] + strings.TrimRight(match[2], " \t")})
			current = len(releases) - 1
			continue
		}
		if current < 0 {
			continue
		}
		bullet := strings.HasPrefix(line, "- ")
		if bullet || strings.HasPrefix(line, "### ") || (continuation && strings.HasPrefix(line, " ") && strings.TrimSpace(line) != "") {
			releases[current].lines = append(releases[current].lines, line)
		} else {
			continuation = false
		}
		if bullet {
			continuation = true
		}
	}
	lower, known := parseVersion(from)
	if known {
		known = false
		for _, r := range releases {
			if compareVersion(r.version, lower) == 0 {
				known = true
				break
			}
		}
	}
	sort.SliceStable(releases, func(i, j int) bool { return compareVersion(releases[i].version, releases[j].version) > 0 })
	label := from
	if label == "" {
		label = "unknown"
	}
	lines := []string{"# what's new in code-forge " + label + " → " + to}
	for _, r := range releases {
		if compareVersion(r.version, upper) > 0 || (known && compareVersion(r.version, lower) <= 0) {
			continue
		}
		lines = append(lines, r.heading)
		lines = append(lines, names(strings.Join(r.lines, "\n"))...)
		lines = append(lines, r.lines...)
		if !known {
			break
		}
	}
	if len(lines) == 1 {
		return ""
	}
	return Cap(strings.Join(lines, "\n"), notesPath)
}

// DigestFile reads path and renders its digest. A missing file is empty, nil;
// other read errors are returned to the caller.
func DigestFile(path, from, to string) (string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return Digest(data, from, to, path), nil
}

// names extracts explicit code-span commands (at most verb + subcommand),
// bare command verbs, flags, and complete backticked dotted config keys.
func names(text string) []string {
	var groups [3][]string
	var seen [3]map[string]bool
	for i := range seen {
		seen[i] = make(map[string]bool)
	}
	add := func(group int, value string) {
		if !seen[group][value] {
			groups[group] = append(groups[group], value)
			seen[group][value] = true
		}
	}
	spans := codeRE.FindAllStringSubmatchIndex(text, -1)
	for _, match := range commandRE.FindAllStringIndex(text, -1) {
		command := text[match[0]:match[1]]
		for _, span := range spans {
			if match[0] >= span[2] && match[1] <= span[3] {
				rest := strings.Fields(text[match[1]:span[3]])
				if len(rest) > 0 && subcommandRE.MatchString(rest[0]) {
					command += " " + rest[0]
				}
				break
			}
		}
		add(0, command)
	}
	for _, match := range flagRE.FindAllStringSubmatch(text, -1) {
		add(1, match[1])
	}
	for _, span := range spans {
		key := text[span[2]:span[3]]
		if keyRE.MatchString(key) {
			add(2, key)
		}
	}
	var lines []string
	for i, label := range []string{"commands: ", "flags: ", "config keys: "} {
		if len(groups[i]) > 0 {
			lines = append(lines, label+strings.Join(groups[i], ", "))
		}
	}
	return lines
}

// Cap bounds text to MaxLines and MaxBytes. Overflow ends with a full-notes
// pointer; an exceptionally long path is itself shortened to fit the byte cap.
func Cap(text, notesPath string) string {
	if len(text) <= MaxBytes && strings.Count(text, "\n") < MaxLines {
		return text
	}
	pointer := utf8Prefix("full notes: "+strings.ReplaceAll(notesPath, "\n", " "), MaxBytes)
	budget := MaxBytes - len(pointer) - 1
	var kept []string
	if budget > 0 {
		prefix := strings.Join(strings.Split(text, "\n")[:min(MaxLines-1, strings.Count(text, "\n")+1)], "\n")
		prefix = strings.TrimRight(utf8Prefix(prefix, budget), "\n")
		if prefix != "" {
			kept = append(kept, prefix)
		}
	}
	return strings.Join(append(kept, pointer), "\n")
}

func utf8Prefix(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
