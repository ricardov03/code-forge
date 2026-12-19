package contextpack

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/owned"
)

// B1380: context.readable_ignored lists globs of git-ignored files a reviewer
// may read as context only (generated code such as route helpers). The globs
// come from the configuration that judges the review (HEAD's committed
// .code-forge.yml); an empty or absent list keeps the old behaviour.

// ReadableIgnoredMaxFiles caps how many matching ignored files one root
// lists; the rest are left out of the review cache key and cannot be read.
const ReadableIgnoredMaxFiles = 2000

var secretLike = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(^|/)\.env[^/]*$`), regexp.MustCompile(`(?i)\.pem$`), regexp.MustCompile(`(?i)\.key$`),
	regexp.MustCompile(`(?i)\.p12$`), regexp.MustCompile(`(?i)(^|/)id_(rsa|ed25519|ecdsa)[^/]*$`),
	regexp.MustCompile(`(?i)(^|/)credentials[^/]*$`), regexp.MustCompile(`(?i)(^|/)\.code-forge(/|$)`),
}

// IsSecretLike reports a path that is never sent to a reviewer (Node's
// isSecretLike): .env files, keys, certificates, credentials and anything
// under .code-forge/.
func IsSecretLike(rel string) bool {
	for _, re := range secretLike {
		if re.MatchString(rel) {
			return true
		}
	}
	return false
}

// ReadableIgnoredGlobs is cfg's context.readable_ignored: the non-empty
// string entries, nil when the key is absent, empty or not a list.
func ReadableIgnoredGlobs(cfg map[string]any) []string {
	ctx, _ := cfg["context"].(map[string]any)
	list, _ := ctx["readable_ignored"].([]any)
	var out []string
	for _, v := range list {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ReadableIgnoredMatch reports whether rel matches one of globs (`**` is any
// number of folders, `*` and `?` stay inside one path segment).
func ReadableIgnoredMatch(globs []string, rel string) bool {
	for _, g := range globs {
		if owned.GlobMatch(rel, strings.TrimPrefix(g, "./")) {
			return true
		}
	}
	return false
}

// IgnoredFile is one git-ignored file a review may read as context.
type IgnoredFile struct {
	Rel  string
	Data []byte
	SHA  string // full sha256 hex of Data
}

// Short is the 12-character hash a note shows.
func (f IgnoredFile) Short() string { return f.SHA[:12] }

// ShortSHA is the 12-character sha256 a note shows for data.
func ShortSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

// ReadableIgnoredUsable says whether rel, read from root, may be attached as
// readable-ignored context: "" when it may, else why not. The order is the
// B1380 rule order: secret-like path, then no final symlink and nothing
// outside the repository, then regular files only.
func ReadableIgnoredUsable(root, rel string) ([]byte, string) {
	if IsSecretLike(rel) {
		return nil, "secret-like path"
	}
	if top := strings.ToLower(strings.SplitN(rel, "/", 2)[0]); top == ".git" {
		return nil, problemAbove
	}
	return WorkingTreeFile(root, rel)
}

// ReadableIgnoredIsIgnored reports whether git in root treats rel as ignored
// and untracked.
func ReadableIgnoredIsIgnored(root, rel string) bool {
	if _, err := gitx.Run(root, "ls-files", "--error-unmatch", "--", ":(literal)"+rel); err == nil {
		return false
	}
	_, err := gitx.Run(root, "check-ignore", "-q", "--", rel)
	return err == nil
}

// ReadableIgnoredFiles lists the git-ignored, untracked files under roots that
// match globs and pass ReadableIgnoredUsable, sorted by path. A path found in
// an earlier root wins over a later root (a block worktree, then the main
// checkout). nil when globs is empty.
func ReadableIgnoredFiles(globs []string, roots ...string) []IgnoredFile {
	if len(globs) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []IgnoredFile
	for _, root := range roots {
		if root == "" {
			continue
		}
		for _, rel := range readableIgnoredList(root, globs) {
			if seen[rel] {
				continue
			}
			data, problem := ReadableIgnoredUsable(root, rel)
			if problem != "" {
				continue
			}
			seen[rel] = true
			sum := sha256.Sum256(data)
			out = append(out, IgnoredFile{Rel: rel, Data: data, SHA: hex.EncodeToString(sum[:])})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out
}

// ReadableIgnoredHash is the identity of files for a review cache key: it
// changes when a matching ignored file is added, removed or edited.
func ReadableIgnoredHash(globs []string, files []IgnoredFile) string {
	parts := []string{"readable-ignored-v1"}
	parts = append(parts, globs...)
	parts = append(parts, "--")
	for _, f := range files {
		parts = append(parts, f.Rel, f.SHA)
	}
	return config.Hash(parts)
}

// ReadableIgnoredSection is the review digest part for globs: what the
// reviewer may ask for with needs_file, and the files' identity.
func ReadableIgnoredSection(globs []string, files []IgnoredFile) string {
	return "### readable git-ignored context (context.readable_ignored)\n" +
		"git-ignored files matching these globs may be requested with needs_file; they are context only, never reviewed: " +
		strings.Join(globs, ", ") + "\nreadable-ignored-sha256: " + ReadableIgnoredHash(globs, files) + "\n"
}

// readableIgnoredList asks git for the ignored, untracked files of root that
// match globs, capped at ReadableIgnoredMaxFiles.
func readableIgnoredList(root string, globs []string) []string {
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil
	}
	args := []string{"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--"}
	for _, g := range globs {
		args = append(args, ":(glob)"+strings.TrimPrefix(g, "./"))
	}
	raw, err := gitx.Run(root, args...)
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range strings.Split(raw, "\x00") {
		if s == "" || !ReadableIgnoredMatch(globs, s) {
			continue
		}
		out = append(out, s)
		if len(out) >= ReadableIgnoredMaxFiles {
			break
		}
	}
	return out
}
