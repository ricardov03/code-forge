package review

// B1235: the review context of one file's approval. The block review writes
// it, signed, on its review.approved row; the staged review computes it for
// the commit in hand and skips the reviewer only when the two are equal. One
// code path computes it on both sides.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/contextpack"
	"github.com/ricardov03/code-forge/native/gitx"
)

// ProofFields are the parts of a review context that do not depend on the
// file: the lens texts, the reviewer config, the rules and lessons files and
// the intent/acceptance pair, each as a hash.
type ProofFields struct {
	Lens, Reviewer, Rules, Acceptance string
}

// ProofContext is the review context of file judged against head: its bytes
// at head (or "absent") and the fields.
func ProofContext(root, head, file string, f ProofFields) string {
	parent := "absent"
	if data, ok := TreeBlob(root, head, file); ok {
		sum := sha256.Sum256(data)
		parent = hex.EncodeToString(sum[:])
	}
	return config.Hash([]string{"staged-proof-v1", file, parent, f.Lens, f.Reviewer, f.Rules, f.Acceptance})
}

// ProofLensHash is the hash of every lens text.
func ProofLensHash() (string, error) {
	lenses := map[string]string{}
	for _, name := range Lenses {
		text, err := LoadLens(name)
		if err != nil {
			return "", err
		}
		lenses[name] = text
	}
	return config.Hash(lenses), nil
}

// ProofAcceptance is the hash of the intent and acceptance text.
func ProofAcceptance(intent, acceptance string) string {
	return config.Hash([]string{intent, acceptance})
}

// RelOK is the path boundary of a context file name: relative, one line,
// never above the repository.
func RelOK(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsAny(rel, "\x00\n\r") {
		return false
	}
	for _, segment := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		if segment == ".." {
			return false
		}
	}
	return true
}

// TreeBlob returns rel's bytes in treeish (a commit or tree) when it is a
// regular file there (B1209). A symlink, submodule or folder is not, and
// nothing is when treeish is empty (no HEAD yet).
func TreeBlob(root, treeish, rel string) ([]byte, bool) {
	if treeish == "" || !RelOK(rel) {
		return nil, false
	}
	rel = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
	// B1246: a full object id is read from its folder's shared listing
	if e, found, shared := sharedTreeEntry(root, treeish, rel); shared {
		if !found || !regularBlob(e) {
			return nil, false
		}
		return BlobBytes(root, e.OID)
	}
	env := append(gitx.ChildEnv(), "GIT_LITERAL_PATHSPECS=1")
	out, err := gitx.WithEnv(root, env, "ls-tree", "-z", "--full-tree", treeish, "--", rel)
	if err != nil {
		return nil, false
	}
	for _, record := range strings.Split(out, "\x00") {
		meta, path, found := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !found || path != rel || len(fields) != 3 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		data, err := gitx.Run(root, "cat-file", "blob", fields[2])
		if err != nil {
			return nil, false
		}
		return []byte(data), true
	}
	return nil, false
}

// WorkingContextFile reads one context.rules / context.lessons file from the
// main tree (B1196): a regular file inside the repository, never a final
// symlink, never through a folder that leads outside (B1221).
func WorkingContextFile(root, rel string) ([]byte, bool) {
	if !RelOK(rel) {
		return nil, false
	}
	data, problem := contextpack.WorkingTreeFile(root, rel)
	return data, problem == ""
}

// ContextFileBytes is the copy of one context file that judges a commit
// (B1209): head's when head tracks it, else the main tree's (B1196).
func ContextFileBytes(root, head, rel string) ([]byte, bool) {
	if data, ok := TreeBlob(root, head, rel); ok {
		return data, true
	}
	return WorkingContextFile(root, rel)
}

// ContextFiles is the context file list; a bad context value lists nothing.
func ContextFiles(root string, cfg map[string]any) []string {
	files, err := contextpack.ReviewSourceFiles(root, cfg)
	if err != nil {
		return nil
	}
	return files
}

// ProofRules is the identity of the context files that judge a commit of
// head (B1196, B1209): a rules or lessons edit changes it.
func ProofRules(root, head string, cfg map[string]any) string {
	parts := []string{}
	for _, rel := range ContextFiles(root, cfg) {
		if data, ok := ContextFileBytes(root, head, rel); ok {
			parts = append(parts, rel, config.Hash(string(data)))
		} else {
			parts = append(parts, rel, "absent")
		}
	}
	if globs := contextpack.ReadableIgnoredGlobs(cfg); len(globs) > 0 {
		// B1380: a change to a readable git-ignored file is a new context;
		// without the key the identity stays as before.
		parts = append(parts, "readable_ignored", contextpack.ReadableIgnoredHash(globs, contextpack.ReadableIgnoredFiles(globs, root)))
	}
	return config.Hash(parts)
}

// Where ProofConfig found the configuration.
const (
	ConfigFromHead      = "head"
	ConfigNoHead        = "no-head"
	ConfigNotInHead     = "not-in-head"
	ConfigHeadNotLoaded = "head-not-loaded"
)

// ProofConfig is the configuration that judges a commit of head (B1209):
// head's committed .code-forge.yml, else the working tree's copy; the second
// value says which.
func ProofConfig(root, head string) (map[string]any, string, error) {
	if head == "" {
		cfg, err := config.Load(root)
		return cfg, ConfigNoHead, err
	}
	committed, ok := TreeBlob(root, head, config.Filename)
	if !ok {
		cfg, err := config.Load(root)
		return cfg, ConfigNotInHead, err
	}
	cfg, err := config.LoadText(string(committed), filepath.Join(root, config.Filename))
	if err != nil {
		cfg, err = config.Load(root)
		return cfg, ConfigHeadNotLoaded, err
	}
	return cfg, ConfigFromHead, nil
}

// BlockProofContext is the review context a block review writes on its
// approval of file (B1235): judged against the block base (HEAD when base is
// empty), with base's configuration and context files, the lens texts and
// no intent or acceptance, read from the main checkout of root's repository.
// A normal commit of the same bytes on top of base computes the same value.
func BlockProofContext(root, base, file string) (string, error) {
	main := MainCheckout(root)
	if base == "" {
		base = "HEAD"
	}
	if strings.HasPrefix(base, "-") {
		return "", fmt.Errorf("bad block base %q", base)
	}
	sha, err := verifyCommit(root, base) // B1246: shared for a full commit id
	if err != nil {
		return "", err
	}
	base = strings.TrimSpace(sha)
	cfg, _, err := ProofConfig(main, base)
	if err != nil {
		return "", err
	}
	lens, err := ProofLensHash()
	if err != nil {
		return "", err
	}
	return ProofContext(main, base, file, ProofFields{Lens: lens, Reviewer: config.Hash(cfg), Rules: ProofRules(main, base, cfg), Acceptance: ProofAcceptance("", "")}), nil
}

// MainCheckout is the main working tree of root's repository (root itself
// for the main checkout, or when git cannot say).
func MainCheckout(root string) string {
	common, err := commonDir(root) // B1246: shared per root
	if err != nil {
		return root
	}
	common = strings.TrimSpace(common)
	if filepath.Base(common) != ".git" {
		return root
	}
	return filepath.Dir(common)
}
