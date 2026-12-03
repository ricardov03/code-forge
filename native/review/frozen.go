package review

import (
	"os"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"strings"
)

// FrozenBatch reviews one immutable block diff. A packet that exceeds full_in
// falls back to per-file review before any session; the diff is never cut.
type FrozenBatch struct {
	in            LightInput
	tree, session string
	packet        *Packet
	hashes        map[string]string
}

// PacketHash binds cache reuse to the complete packet, including file checks.
// Callers use stable placeholder citations when computing cache identity.
func (b *FrozenBatch) PacketHash() string { return config.Hash(b.packet.Text) }

func PrepareFrozen(in LightInput, tree, session string) (*FrozenBatch, bool, error) {
	b, err := PrepareLight(in)
	if err != nil {
		return nil, false, err
	}
	if b.ReadErr != nil {
		return nil, false, nil
	}
	text := b.packet.Text + "\n## frozen block tree\ncommit: " + tree + "\nreview_session: " + session + "\nReview the entire frozen diff above in ONE full session. Every finding must name its file.\n"

	hashes := map[string]string{}
	for _, file := range in.Files {
		hash, err := gitx.ContentHash(in.RepoRoot, file)
		if err != nil {
			return nil, false, err
		}
		hashes[file] = hash
		line, err := ledger.Stringify(ledger.Object{{Key: "file", Value: file}, {Key: "content_hash", Value: hash}}, false)
		if err != nil {
			return nil, false, err
		}
		text += "file_check: " + string(line) + "\n"
	}
	text += "For EACH file_check return exactly one resolved entry: id is the file path, resolved means checked and no findings, why explains the check, current_lines copies content_hash. Use resolved:false only for a checked file with a finding. Missing/duplicate entries invalidate the entire batch.\n"
	p := *b.packet
	p.Text = text
	p.TokensIn = EstimateTokens(text)
	if p.TokensIn > BudgetFor(in.Cfg, "full_in") {
		return nil, false, nil
	}
	return &FrozenBatch{in: in, tree: tree, session: session, packet: &p, hashes: hashes}, true, nil
}

func (b *FrozenBatch) Run(deps Deps) (ledger.Object, error) {
	if err := os.MkdirAll(b.in.WorkDir, 0o700); err != nil {
		return nil, err
	}
	spawn := deps.Spawn
	deps.Spawn = func(o SpawnOpts) (ledger.Object, error) {
		if o.RowExtra == nil {
			o.RowExtra = ledger.Object{}
		}
		o.RowExtra.Set("review_scope", "block_diff")
		o.RowExtra.Set("tree_sha", b.tree)
		o.RowExtra.Set("review_session", b.session)
		return spawn(o)
	}
	checkRoot := b.in.RepoRoot
	if b.in.CheckRoot != "" {
		checkRoot = b.in.CheckRoot
	}
	in := Input{RepoRoot: checkRoot, Cfg: b.in.Cfg, WorkDir: b.in.WorkDir}
	final, err := runOneWith(sessionSpec{lens: "full", role: "reviewer", level: "L2"}, b.packet.Text, b.packet, in, deps, false)
	if err != nil {
		return nil, err
	}
	result := ledger.Object{{Key: "engine", Value: "adaptive"}, {Key: "depth", Value: "full"}, {Key: "review_scope", Value: "block_diff"}, {Key: "tree_sha", Value: b.tree}, {Key: "review_session", Value: b.session}, {Key: "sessions", Value: []any{publicSummary(final)}}, {Key: "approved", Value: false}}
	unavailable := func(reason string) (ledger.Object, error) {
		result.Set("status", "unavailable")
		result.Set("reason", reason)
		return result, nil
	}
	if final.Get("status") != "ok" {
		return unavailable("block-diff-session")
	}
	answer := asObject(final.Get("review"))
	findings, _ := answer.Get("findings").([]any)
	for _, raw := range findings {
		file, _ := asObject(raw).Get("file").(string)
		found := false
		for _, f := range b.in.Files {
			if f == file {
				found = true
				break
			}
		}
		if !found {
			return unavailable("finding-file")
		}
	}
	if needs, ok := answer.Get("needs_file").([]any); ok && len(needs) > 0 {
		return unavailable("needs-file")
	}

	resolved, ok := answer.Get("resolved").([]any)
	if !ok || len(resolved) != len(b.in.Files) {
		return unavailable("file-check-schema")
	}
	seen := map[string]bool{}
	for _, raw := range resolved {
		r := asObject(raw)
		file, _ := r.Get("id").(string)
		why, _ := r.Get("why").(string)
		checked, valid := r.Get("resolved").(bool)
		hash, listed := b.hashes[file]
		if !listed || seen[file] || !valid || strings.TrimSpace(why) == "" || r.Get("current_lines") != hash {
			return unavailable("file-check-schema")
		}
		seen[file] = true
		hasFinding := false
		for _, f := range findings {
			if asObject(f).Get("file") == file {
				hasFinding = true
			}
		}
		if checked == hasFinding {
			return unavailable("file-check-schema")
		}
	}
	result.Set("status", "reviewed")
	result.Set("approved", answer.Get("passed") == true)
	result.Set("findings", findings)
	// Kept for the per-file checked contract; no answer is inferred from a
	// whole-block passed flag.
	if resolved, ok := answer.Get("resolved").([]any); ok {
		result.Set("resolved", resolved)
	}
	return result, nil
}
