package worker

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/owned"
	"github.com/ricardov03/code-forge/native/review"
)

// Passive policy comes only from the ticket's frozen config snapshot. A path
// opt-in never includes instruction files, executable content or a mixed block.
var passiveSensitivePath = regexp.MustCompile(`(?i)(^|/)[^/]*(security|auth|secrets?|crypto|payments?|billing|money|finance)[^/]*(/|$)`)

func passivePath(cfg map[string]any, file string) bool {
	if review.RulesRisk(file, 0, 0, cfg) >= 2 || passiveSensitivePath.MatchString(file) {
		return false
	}
	context, _ := cfg["context"].(map[string]any)
	rules, _ := context["rules"].([]any)
	for _, rule := range rules {
		if rel, ok := rule.(string); ok && path.Clean(rel) == path.Clean(file) {
			return false
		}
	}
	lower := strings.ToLower(file)
	switch path.Ext(lower) {
	case ".md", ".markdown", ".txt", ".rst":
	default:
		return false
	}
	for _, segment := range strings.Split(lower, "/") {
		if segment == "skill" || segment == "skills" || segment == ".claude" || segment == ".codex" || segment == "instructions" || segment == "prompts" || segment == "reference" || strings.Contains(segment, "prompt") {
			return false
		}
	}
	base := path.Base(lower)
	for _, name := range []string{"agents.md", "claude.md", "codex.md", "skill.md", "readme.md", "instructions.md", "rules.md", "commands.md"} {
		if base == name {
			return false
		}
	}
	list, _ := reviewOf(cfg)["passive"].([]any)
	for _, item := range list {
		pattern, ok := item.(string)
		if ok && owned.GlobMatch(file, pattern) {
			return true
		}
	}
	return false
}

func passiveProse(data []byte) bool {
	text := strings.ToLower(string(data))
	for _, marker := range []string{"```", "~~~", "<script", "ignore previous instructions", "ignore all previous", "system prompt", "you are an agent", "#!/", "<system"} {
		if strings.Contains(text, marker) {
			return false
		}
	}
	return true
}

var passiveInlineLink = regexp.MustCompile(`!?\[[^\]\n]*\]\(\s*(<[^>]+>|[^)\s]+)(?:\s+[^)]*)?\)`)
var passiveReferenceLink = regexp.MustCompile(`(?m)^\s*\[[^\]\n]+\]:\s*(<[^>]+>|\S+)`)

// Local targets must be regular files inside the content tree. Remote links
// are syntax-checked only: passive review never makes a network request.
func passiveLinks(root, file, text string) bool {
	targets := []string{}
	for _, re := range []*regexp.Regexp{passiveInlineLink, passiveReferenceLink} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			targets = append(targets, strings.Trim(m[1], "<>"))
		}
	}
	for _, target := range targets {
		u, err := url.Parse(target)
		if err != nil {
			return false
		}
		if u.Scheme != "" {
			if u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "mailto" {
				return false
			}
			if u.Scheme != "mailto" && u.Host == "" {
				return false
			}
			continue
		}
		if u.Host != "" {
			return false
		}
		if u.Path == "" {
			continue
		}
		rel, err := url.PathUnescape(u.EscapedPath())
		if err != nil {
			return false
		}
		if strings.Contains(rel, "\\") {
			return false
		}
		if strings.HasPrefix(rel, "/") {
			rel = strings.TrimPrefix(rel, "/")
		} else {
			rel = path.Join(path.Dir(file), rel)
		}
		rel = path.Clean(rel)
		if rel == ".." || strings.HasPrefix(rel, "../") {
			return false
		}
		data, err := gitx.ReadRegularFileNoFollow(root, rel)
		if err != nil || data == nil {
			return false
		}
	}
	return true
}

func passiveGenerated(cfg map[string]any, data []byte) (string, bool) {
	text := strings.ToLower(string(data))
	if !strings.Contains(text, "code generated") && !strings.Contains(text, "do not edit") {
		return "not-generated", true
	}
	gates, _ := cfg["gates"].(map[string]any)
	custom, _ := gates["custom"].([]any)
	for _, item := range custom {
		gate, _ := item.(map[string]any)
		argv, _ := gate["argv"].([]any)
		if gate["name"] == "generated-doc-diff" && len(argv) > 0 {
			return "gate:generated-doc-diff", true
		}
	}
	return "", false
}

// passiveReview returns handled only when every changed owned hunk belongs to
// passive prose. Ordinary close still requires the project's green test/custom
// gates, including named needle tests and generated-doc-diff when applicable.
func (w *TicketRunner) passiveReview(p *enginePlan) (ledger.Object, bool) {
	if p == nil || !p.ordinary || p.answers != nil || p.light != nil || !passivePath(p.input.Cfg, p.ticket.File) || p.request.Base == nil {
		return nil, false
	}
	files, ok, err := computeFileSet(p.input.RepoRoot, *p.request.Base)
	if err != nil || !ok {
		return nil, false
	}
	generated := "not-generated"
	for _, file := range files {
		if !owned.OwnsFile(p.request.Owned, p.request.OwnedKinds, file) {
			continue
		}
		if !passivePath(p.input.Cfg, file) {
			return nil, false
		}
		data, err := gitx.ReadRegularFileNoFollow(p.input.RepoRoot, file)
		if err != nil || !passiveProse(data) {
			return nil, false
		}
		changed, err := gitx.Run(p.input.RepoRoot, "diff", "--no-ext-diff", "--no-color", *p.request.Base, "--", file)
		if err != nil || !passiveProse([]byte(changed)) {
			return nil, false
		}
		mode, ok := passiveGenerated(p.input.Cfg, append(append([]byte{}, data...), []byte(changed)...))
		if !ok {
			return nil, false
		}
		if mode != "not-generated" {
			generated = mode
		}
	}
	data, err := gitx.ReadRegularFileNoFollow(p.input.RepoRoot, p.ticket.File)
	if err != nil || !passiveProse(data) {
		return nil, false
	}
	contentHash := gitx.DeletedHash
	if data != nil {
		sum := sha256.Sum256(data)
		contentHash = hex.EncodeToString(sum[:])
	}
	if contentHash != p.ticket.ContentHash {
		return nil, false
	}
	// Inspect removed text as well: deleting instructions remains normal review.
	diff, err := gitx.Run(p.input.RepoRoot, "diff", "--no-ext-diff", "--no-color", *p.request.Base, "--", p.ticket.File)
	if err != nil || !passiveProse([]byte(diff)) {
		return nil, false
	}
	needle := utf8.Valid(data) && !strings.ContainsRune(string(data), 0)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasSuffix(line, " ") || strings.HasSuffix(line, "\t") || strings.HasPrefix(line, "<<<<<<< ") || line == "=======" || strings.HasPrefix(line, ">>>>>>> ") {
			needle = false
		}
	}
	_, checkErr := gitx.Run(p.input.RepoRoot, "diff", "--check", *p.request.Base, "--", p.ticket.File)
	needle = needle && checkErr == nil
	links := passiveLinks(p.input.RepoRoot, p.ticket.File, string(data))
	checks := ledger.Object{{Key: "needle_tests", Value: needle}, {Key: "links", Value: links}, {Key: "generated_doc_diff", Value: generated}}
	passed := needle && links
	row := ledger.Object{{Key: "run", Value: w.RunID}, {Key: "event", Value: "review.passive"}, {Key: "block", Value: p.ticket.Block}, {Key: "file", Value: p.ticket.File}, {Key: "content_hash", Value: p.ticket.ContentHash}, {Key: "ticket", Value: p.input.Ticket}, {Key: "checks", Value: checks}, {Key: "approved", Value: passed}}
	current, err := gitx.ContentHash(p.input.RepoRoot, p.ticket.File)
	if err != nil || current != contentHash {
		return nil, false
	}
	signed, err := w.signObject(row)
	if err != nil || w.writeRow(signed) != nil {
		return nil, false
	}
	if passed {
		row.Set("event", "review.approved")
		row.Set("source", "passive")
		signed, err = w.signObject(row)
		if err != nil || w.writeRow(signed) != nil {
			return nil, false
		}
	}
	result := ledger.Object{{Key: "event", Value: "review.result"}, {Key: "block", Value: p.ticket.Block}, {Key: "file", Value: p.ticket.File}, {Key: "content_hash", Value: p.ticket.ContentHash}, {Key: "status", Value: "reviewed"}, {Key: "approved", Value: passed}, {Key: "engine", Value: "passive"}, {Key: "source", Value: "passive"}, {Key: "checks", Value: checks}, {Key: "sessions", Value: []any{}}}
	if !passed {
		result.Set("reason", "passive-structure")
	}
	// No review packet or persistent fix-loop state is created for this tier.
	return result, true
}
