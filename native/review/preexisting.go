package review

// B1210: pre-existing findings. A finding whose cited lines are all
// unchanged against the block's base is pre-existing only when the reviewer
// says the same defect exists at base (true_at_base: true).
// It opens no fix round and needs no waiver: it is tagged pre_existing and
// written as one review.pre_existing row, which block close copies to the
// backlog (the run's found list and .code-forge/next-release.md). A finding
// with no line ref, on a changed line, in a file the block added, or with no
// known base keeps today's behaviour. So does one that cites a line past the
// file's end, or a file that cannot be read (B1219): no line there is proven
// unchanged.

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
)

// changedLines is the set of current-file line numbers the block changed
// against base. all: every line counts as changed (a file the base does not
// hold). ok false: unknown (no base, a git failure).
type changedLines struct {
	lines map[int]bool
	all   bool
}

// blockChangedLines reads file's changed lines against base in root.
func blockChangedLines(root, base, file string) (changedLines, bool) {
	if root == "" || base == "" || strings.HasPrefix(base, "-") || assertRowPath(file) != nil {
		return changedLines{}, false
	}
	env := reviewGitEnv()
	if _, _, ok := gitOK(root, env, nil, "rev-parse", "--verify", "--quiet", base+"^{commit}"); !ok {
		return changedLines{}, false
	}
	if _, code, ok := gitOK(root, env, []int{1, 128}, "cat-file", "-e", base+":"+file); !ok {
		return changedLines{}, false
	} else if code != 0 {
		return changedLines{all: true}, true // the block added this file
	}
	out, _, ok := gitOK(root, env, nil, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-U0", base, "--", file)
	if !ok {
		return changedLines{}, false
	}
	set := changedLines{lines: map[int]bool{}}
	for _, line := range strings.Split(out, "\n") {
		m := hunkRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		start, _ := strconv.Atoi(m[3])
		count := 1
		if m[4] != "" {
			count, _ = strconv.Atoi(m[4])
		}
		if count == 0 {
			// a pure deletion after line start: both neighbours border the cut
			set.lines[start] = true
			set.lines[start+1] = true
			continue
		}
		for n := start; n < start+count; n++ {
			set.lines[n] = true
		}
	}
	return set, true
}

// lineCount is the number of lines file has now in root; 0 when it is empty,
// missing or not a readable regular file.
func lineCount(root, file string) int {
	data, err := gitx.ReadRegularFileNoFollow(root, file)
	if err != nil || len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte("\n"))
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// splitPreExisting is SplitPreExisting on a fix round's review input.
func splitPreExisting(findings []any, deps LoopDeps) (kept, pre []any) {
	root := deps.Input.RepoRoot
	if root == "" {
		root = deps.RepoRoot
	}
	return SplitPreExisting(root, deps.Input.Base, findings)
}

// SplitPreExisting moves each finding whose cited lines all exist now and are
// unchanged against the block base (in root), with true_at_base exactly true, to pre,
// tagged pre_existing: true; the rest keep their order in kept. No base:
// every finding is kept.
func SplitPreExisting(root, base string, findings []any) (kept, pre []any) {
	if base == "" {
		return findings, nil
	}
	cache := map[string]*changedLines{}
	counts := map[string]int{}
	kept = []any{}
	for _, raw := range findings {
		f := asObject(raw)
		file, _ := f.Get("file").(string)
		start, sok := intOf(f.Get("line_start"))
		end, eok := intOf(f.Get("line_end"))
		if f == nil || f.Get("true_at_base") != true || file == "" || !sok || !eok || start < 1 || end < start {
			kept = append(kept, raw)
			continue
		}
		c, seen := cache[file]
		if !seen {
			if set, ok := blockChangedLines(root, base, file); ok {
				c = &set
			}
			cache[file] = c
		}
		if c == nil || c.all || touches(c.lines, start, end) {
			kept = append(kept, raw)
			continue
		}
		count, counted := counts[file]
		if !counted {
			count = lineCount(root, file)
			counts[file] = count
		}
		if end > count {
			kept = append(kept, raw)
			continue
		}
		tagged := f.Clone()
		tagged.Set("pre_existing", true)
		pre = append(pre, tagged)
	}
	return kept, pre
}

func touches(lines map[int]bool, start, end int) bool {
	if end-start > len(lines) {
		for n := range lines {
			if n >= start && n <= end {
				return true
			}
		}
		return false
	}
	for n := start; n <= end; n++ {
		if lines[n] {
			return true
		}
	}
	return false
}

// PreExistingRow is the backlog source row of one pre-existing finding.
func PreExistingRow(file string, round any, f ledger.Object) ledger.Object {
	row := ledger.Object{{Key: "event", Value: "review.pre_existing"}, {Key: "file", Value: file}, {Key: "round", Value: round}}
	row = present(row, "finding", renameID(f))
	row = append(row, ledger.Field{Key: "finding_file", Value: f.Get("file")})
	for _, k := range []string{"line_start", "line_end", "severity", "category", "claim", "evidence", "fix"} {
		row = present(row, k, f)
	}
	return append(row, ledger.Field{Key: "pre_existing", Value: true})
}
