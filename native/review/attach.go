package review

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/gates"
	"github.com/ricardov03/code-forge/native/gitx"
)

// Port of packet.mjs attachFiles and attachRefusal: the needs_file round's
// section of requested files, read-only, appended after the packet.

// AttachDiagnostics are attachFiles' counts: readable attachments, policy
// refusals, and the class of each read error (never content).
type AttachDiagnostics struct {
	Attached, PolicyRefused int
	Errors                  []string
	Missing                 []string
	AttachedPaths           []string
	// Ignored names each git-ignored file attached as context only
	// (context.readable_ignored, B1380): "path sha256:<12 hex>".
	Ignored []string
}

// AttachFiles is Node's attachFiles: the section to append.
func AttachFiles(repoRoot string, paths []string, budgetTokens int, ownedFiles, changedFiles []string, d *AttachDiagnostics) string {
	return attachFiles(repoRoot, paths, budgetTokens, ownedFiles, changedFiles, nil, d)
}

// attachInput is AttachFiles for an engine input: in.Cfg's
// context.readable_ignored globs may attach git-ignored files (B1380).
func attachInput(in Input, paths, changed []string, d *AttachDiagnostics) string {
	return attachFiles(in.RepoRoot, paths, BudgetFor(in.Cfg, "full_in"), in.OwnedFiles, changed, contextpack.ReadableIgnoredGlobs(in.Cfg), d)
}

func attachFiles(repoRoot string, paths []string, budgetTokens int, ownedFiles, changedFiles, readable []string, d *AttachDiagnostics) string {
	out := []string{"## attached files (read-only, requested in needs_file)"}
	left := budgetTokens * 4
	if len(paths) > 10 {
		paths = paths[:10]
	}
	for _, raw := range paths {
		if err := AssertPacketPath(repoRoot, raw); err != nil {
			var pe *PacketError
			if errors.As(err, &pe) && pe.Message == "not a regular file" {
				out = append(out, "### "+raw+" (not a file)")
			} else {
				out = append(out, "### (refused: not a repo-relative path)")
			}
			continue
		}
		rel := raw
		if len(readable) > 0 && !IsSecretLike(rel) && contextpack.ReadableIgnoredMatch(readable, rel) {
			data, sha, why := readableIgnoredFile(repoRoot, rel)
			switch {
			case why != "":
				d.PolicyRefused++
				out = append(out, "### "+rel+" (refused: "+why+")")
				continue
			case data != nil:
				d.Attached++
				d.AttachedPaths = append(d.AttachedPaths, rel)
				d.Ignored = append(d.Ignored, rel+" sha256:"+sha)
				out = append(out, "### "+rel+" (git-ignored, context only, not reviewed; sha256 "+sha+")")
				out, left = attachLines(out, data, left)
				continue
			}
		}
		if reason, policy, refused := attachRefusal(repoRoot, rel, ownedFiles, changedFiles); refused {
			if policy {
				d.PolicyRefused++
			}
			if reason == "missing" {
				d.Missing = append(d.Missing, rel)
			}
			out = append(out, "### "+rel+" ("+reason+")")
			continue
		}
		data, err := gitx.ReadRegularFileNoFollow(repoRoot, rel)
		if err != nil {
			var ge *gitx.Error
			if errors.As(err, &ge) && ge.Code == "bad-path" {
				out = append(out, "### "+rel+" (refused: "+ge.Message+")")
			} else {
				// a Node fs error is of class Error
				d.Errors = append(d.Errors, "Error")
				out = append(out, "### "+rel+" (error: Error)")
			}
			continue
		}
		if data == nil {
			d.Missing = append(d.Missing, rel)
			out = append(out, "### "+rel+" (missing)")
			continue
		}
		d.Attached++
		d.AttachedPaths = append(d.AttachedPaths, rel)
		out = append(out, "### "+rel)
		out, left = attachLines(out, data, left)
	}
	return strings.Join(out, "\n") + "\n"
}

// attachLines appends data's numbered lines while the budget lasts.
func attachLines(out []string, data []byte, left int) ([]string, int) {
	text := decodeUTF8(data)
	for i, l := range SplitLines(&text) {
		line := strconv.Itoa(i+1) + "| " + l
		left -= len(line) + 1
		if left < 0 {
			return append(out, "(trimmed: over budget)"), left
		}
		out = append(out, line)
	}
	return out, left
}

// readableIgnoredFile reads rel as readable-ignored context (B1380) from the
// review root, else from the main checkout of its repository (a block
// worktree lacks ignored files). data nil and why "" means rel is not an
// ignored file there, so the ordinary needs_file rules decide. why names a
// refusal: a final symlink, a path leading outside the repository or not a
// regular file. sha is the short sha256 of data.
func readableIgnoredFile(repoRoot, rel string) (data []byte, sha, why string) {
	roots := []string{repoRoot}
	if main := MainCheckout(repoRoot); main != repoRoot {
		roots = append(roots, main)
	}
	for _, root := range roots {
		got, problem := contextpack.ReadableIgnoredUsable(root, rel)
		switch {
		case problem == contextpack.ProblemMissing:
			continue
		case problem == contextpack.ProblemSymlink || problem == contextpack.ProblemOutside:
			return nil, "", problem
		case !contextpack.ReadableIgnoredIsIgnored(root, rel):
			return nil, "", ""
		case problem != "":
			return nil, "", problem
		}
		return got, contextpack.ShortSHA(got), ""
	}
	return nil, "", ""
}

// needsFileCandidates offers paths only. A reviewer must request one exactly
// before AttachFiles can read it through the usual policy and path checks.
// A missing path whose basename has no eligible tracked candidate gets a
// "does not exist" line instead (B1384), so the reviewer can go on without it.
func needsFileCandidates(repoRoot string, missing, secrets []string) string {
	basenames := map[string]bool{}
	var absent []string
	for _, rel := range missing {
		_, err := os.Lstat(filepath.Join(repoRoot, rel))
		if err == nil {
			continue
		}
		// any lstat error is "missing" to attachRefusal, so it is absent
		// here too and its basename is searched: ENOTDIR (a path under a
		// tracked file) may still have a same-name candidate, and an
		// over-long name (ENAMETOOLONG on Linux, ENOENT on macOS) simply
		// matches no tracked file (B1384)
		if !slices.Contains(absent, rel) {
			absent = append(absent, rel)
		}
		basenames[filepath.Base(rel)] = true
	}
	if len(absent) == 0 {
		return ""
	}
	listed, _, ok := gitOK(repoRoot, reviewGitEnv(), nil, "ls-files", "-z")
	if !ok {
		return ""
	}
	var candidates []string
	seen := map[string]bool{}
	matched := map[string]bool{}
	for _, rel := range strings.Split(listed, "\x00") {
		if !basenames[filepath.Base(rel)] || seen[rel] || IsSecretLike(rel) || AssertPacketPath(repoRoot, rel) != nil {
			continue
		}
		st, err := os.Lstat(filepath.Join(repoRoot, rel))
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		seen[rel] = true
		matched[filepath.Base(rel)] = true
		// past the cap keep scanning only to learn which names exist
		if len(candidates) < 10 {
			candidates = append(candidates, "- "+strconv.Quote(cutUTF16(gates.Mask(rel, secrets), 200)))
		} else if len(matched) == len(basenames) {
			break
		}
	}
	var out string
	if len(candidates) > 0 {
		out = "\n## needs_file path not found\nTracked paths with the same basename (paths only; request an exact path to read it):\n" + strings.Join(candidates, "\n") + "\n"
	}
	var gone []string
	for _, rel := range absent {
		if !matched[filepath.Base(rel)] {
			gone = append(gone, "- "+strconv.Quote(cutUTF16(gates.Mask(rel, secrets), 200))+": "+needsFileDoesNotExist)
		}
	}
	if len(gone) > 0 {
		out += "\n## needs_file path does not exist\n" + strings.Join(gone, "\n") + "\n"
	}
	return out
}

// needsFileDoesNotExist is the reply for a missing path with no tracked
// file of the same name (B1384).
const needsFileDoesNotExist = "this path does not exist; no tracked file has this name; review with what you have or ask for another exact path"

// needsFileUnavailable is the note of the one last round after the
// not-found replies are used up (B1384).
const needsFileUnavailable = "\n## needs_file not available\nthe requested file(s) are not available; review with what you have\n"

// attachRefusal is why rel may not be attached (refused false: it may).
func attachRefusal(repoRoot, rel string, ownedFiles, changedFiles []string) (reason string, policy, refused bool) {
	if IsSecretLike(rel) {
		return "refused: secret-like path", true, true
	}
	st, err := os.Lstat(filepath.Join(repoRoot, rel))
	if err != nil {
		return "missing", false, true
	}
	if !st.Mode().IsRegular() {
		return "not a file", false, true
	}
	listed, _, ok := gitOK(repoRoot, reviewGitEnv(), nil, "ls-files", "-z", "--", rel)
	if !ok {
		return "refused: git failed", true, true
	}
	if listed == rel+"\x00" {
		return "", false, false
	}
	if listed != "" {
		return "refused: git failed", true, true
	}
	if !slices.Contains(ownedFiles, rel) {
		return "refused: untracked, not owned by this block", true, true
	}
	if !slices.Contains(changedFiles, rel) {
		return "refused: untracked, not changed in this block", true, true
	}
	_, code, ok := gitOK(repoRoot, gitx.ChildEnv(), []int{1}, "check-ignore", "-q", "--", rel)
	if !ok {
		return "refused: git failed", true, true
	}
	if code == 0 {
		return "refused: gitignored", true, true
	}
	return "", false, false
}

// decodeUTF8 is Buffer.toString('utf8'): each maximal invalid subpart becomes
// one U+FFFD (the WHATWG decoder), unlike strings.ToValidUTF8.
func decodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for i := 0; i < len(b); {
		r, w := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || w > 1 {
			sb.Write(b[i : i+w])
			i += w
			continue
		}
		sb.WriteRune(utf8.RuneError)
		i += 1 + validContinuations(b[i:])
	}
	return sb.String()
}

// validContinuations counts the bytes after b[0] that still fit a
// well-formed sequence led by b[0] (the rest of its maximal subpart).
func validContinuations(b []byte) int {
	lo, hi, need := byte(0x80), byte(0xBF), 0
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		lo, need = 0xA0, 2
	case c == 0xED:
		hi, need = 0x9F, 2
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		lo, need = 0x90, 3
	case c == 0xF4:
		hi, need = 0x8F, 3
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	}
	n := 0
	for n < need && 1+n < len(b) {
		c := b[1+n]
		if c < lo || c > hi {
			break
		}
		n++
		lo, hi = 0x80, 0xBF
	}
	return n
}

// cutUTF16 is .slice(0, n) in UTF-16 units for text written to a file: a cut
// surrogate pair becomes U+FFFD, as Node's UTF-8 write of a lone surrogate.
// Row values keep the lone surrogate with sliceUTF16 (B696).
func cutUTF16(s string, max int) string {
	n := 0
	for i, r := range s {
		w := 1
		if r >= 0x10000 {
			w = 2
		}
		if n+w > max {
			if n < max {
				return s[:i] + "�"
			}
			return s[:i]
		}
		n += w
	}
	return s
}
