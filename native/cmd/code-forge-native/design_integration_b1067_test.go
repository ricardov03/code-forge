package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/design"
	"github.com/ricardov03/code-forge/native/design/gallery"
	"github.com/ricardov03/code-forge/native/humanask"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
	"github.com/ricardov03/code-forge/native/testexec"
)

func b1067Tree(t *testing.T, repo string) {
	t.Helper()
	for file, body := range map[string]string{
		"design/design.json":               `{"name":"Integration","scope":["login"]}`,
		"design/screens/login/screen.json": `{"title":"Login","versions":[{"file":"v1.html","tradeoff":"Simple"}]}`,
		"design/screens/login/v1.html":     `<link rel="stylesheet" href="../../tokens/tokens.css"><h1>Login</h1>`,
		"design/tokens/tokens.css":         `:root{color-scheme:light dark}`,
	} {
		writeHomeFile(t, repo, file, body)
	}
}
func b1067Git(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := testexec.Command(t, "git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = repo
	cmd.Env = append(envWithoutGit(), "CODE_FORGE_RUN_ID=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
}
func b1067Lock(t *testing.T, repo string) {
	t.Helper()
	files := []map[string]string{}
	for _, file := range []string{"screens/login/v1.html", "tokens/tokens.css"} {
		data, err := os.ReadFile(filepath.Join(repo, "design", file))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, map[string]string{"path": "design/" + file, "sha256": fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	data, err := json.Marshal(map[string]any{"skill": "design", "status": "approved", "approved_by": "owner", "files": files})
	if err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, repo, "design/outcome.json", string(data))
}
func b1067Report(t *testing.T, verb string) design.Report {
	t.Helper()
	code, out, stderr := runCaptured(t, "design", verb, "--json")
	if code != 0 {
		t.Fatalf("%s: %d %s %s", verb, code, out, stderr)
	}
	var report design.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	return report
}
func TestB1067DesignDispatcher(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "")
	b1067Tree(t, repo)
	saved := designGalleryOpener
	t.Cleanup(func() { designGalleryOpener = saved })
	opened := ""
	designGalleryOpener = func(s string) error { opened = s; return nil }
	for _, args := range [][]string{{"build"}, {"open", "login@v1"}} {
		if code, out, stderr := runCaptured(t, append([]string{"design"}, args...)...); code != 0 {
			t.Fatalf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	if !strings.HasPrefix(opened, "file:") || !strings.Contains(opened, "screen=login@v1") {
		t.Fatalf("open: %s", opened)
	}
	review := `{"kind":"code-forge.design-review","version":1,"who":"Owner","created":"2026-12-02T00:00:00Z","items":[{"ref":"login@v1","file":"screens/login/v1.html","verdict":"approve","comments":[]}]}`
	writeHomeFile(t, repo, "session.json", review)
	if code, out, stderr := runCaptured(t, "design", "review", "import", "session.json"); code != 0 || !strings.Contains(out, "Approve intent: login@v1") {
		t.Fatalf("import: %d %s %s", code, out, stderr)
	}
	files, err := filepath.Glob(filepath.Join(repo, "design/reviews/*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("reviews: %v %v", files, err)
	}
	for _, args := range [][]string{{"unknown"}, {"review", "unknown"}, {"review", "import"}, {"open", "--bogus-flag"}} {
		if code, _, stderr := runCaptured(t, append([]string{"design"}, args...)...); code != 2 || !strings.Contains(stderr, "usage:") {
			t.Fatalf("usage %v: %d %s", args, code, stderr)
		}
	}
}
func TestB1067GalleryDiscoveryAndFreshness(t *testing.T) {
	_, repo := smallProject(t, "")
	b1067Tree(t, repo)
	// Disk discovery must include an undeclared version, just as status/check do.
	writeHomeFile(t, repo, "design/screens/login/v2.html", `<h1>New version</h1>`)
	file, err := gallery.Build(filepath.Join(repo, "design"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(data), `<script id="design-data" type="application/json">`)
	if start < 0 {
		t.Fatal("gallery data missing")
	}
	payload := string(data)[start+len(`<script id="design-data" type="application/json">`):]
	var built gallery.Data
	if err = json.Unmarshal([]byte(strings.SplitN(payload, "</script>", 2)[0]), &built); err != nil {
		t.Fatal(err)
	}
	if len(built.Entries) != 1 || len(built.Entries[0].Versions) != 2 || built.Entries[0].Versions[1].Ref != "login@v2" {
		t.Fatalf("discovery diverged: %+v", built.Entries)
	}
	writeHomeFile(t, repo, "design/screens/login/screen.json", `{"title":"Login","versions":[{"file":"v1.html","tradeoff":"Simple"},{"file":"v2.html","tradeoff":"New"}]}`)
	if _, err = gallery.Build(filepath.Join(repo, "design")); err != nil {
		t.Fatal(err)
	}
	if report := b1067Report(t, "check"); !report.OK {
		t.Fatalf("fresh build failed check: %+v", report.Problems)
	}
	writeHomeFile(t, repo, "design/screens/login/v2.html", `<h1>Edited</h1>`)
	code, out, stderr := runCaptured(t, "design", "check", "--json")
	if code != 1 || !strings.Contains(out, "stale index.html") {
		t.Fatalf("stale: %d %s %s", code, out, stderr)
	}
	// Shared-link validation uses the same complete dependency closure in build.
	writeHomeFile(t, repo, "design/screens/login/v2.html", `<img srcset="https://example.invalid/image.png 1x">`)
	if _, err = gallery.Build(filepath.Join(repo, "design")); err == nil {
		t.Fatal("gallery accepted a remote srcset rejected by check")
	}
}
func TestB1067StatusReviewContract(t *testing.T) {
	_, repo := smallProject(t, "")
	b1067Tree(t, repo)
	b1067Lock(t, repo)
	if report := b1067Report(t, "status"); !report.AllApproved {
		t.Fatalf("F010 approved hook: %+v", report)
	}
	review := `{"kind":"code-forge.design-review","version":1,"who":"Owner","created":"2026-12-02T00:00:00Z","items":[{"ref":"login@v1","file":"screens/login/v1.html","verdict":"none","comments":[]}]}`
	writeHomeFile(t, repo, "design/reviews/session.json", review)
	t.Run("git fixture ignores inherited repository variables", func(t *testing.T) {
		t.Setenv("GIT_DIR", "/nonexistent-b1067-git-dir")
		t.Setenv("GIT_INDEX_FILE", "/nonexistent-b1067-index")
		t.Setenv("GIT_WORK_TREE", "/nonexistent-b1067-worktree")
		b1067Git(t, repo, "add", "design")
		b1067Git(t, repo, "commit", "-qm", "design fixture")
	})
	if report := b1067Report(t, "status"); !report.OK || !report.AllApproved {
		t.Fatalf("valid review: %+v", report)
	}
	writeHomeFile(t, repo, "design/reviews/session.json", strings.Replace(review, `"who":"Owner"`, `"who":"Owner","who":"Other"`, 1))
	report := b1067Report(t, "status")
	if report.OK || report.AllApproved || !strings.Contains(fmt.Sprint(report.Problems), "duplicate field") {
		t.Fatalf("status bypasses review.Load: %+v", report)
	}
}
func TestB1067DesignGatesAndProof(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	t.Run("broad ownership without a design tree is unchanged", func(t *testing.T) {
		cfg := map[string]any{"gates": map[string]any{"test": nil, "types": nil, "lint": nil, "format": nil}}
		f := b450Setup(t, cfg, map[string]any{"B1": map[string]any{"status": "open", "kind": "docs", "owned_files": []string{"**"}, "test_files": []string{}}})
		f.git("init", "-q")
		code, out, stderr := f.call([]string{"CODE_FORGE_RUN_ID="}, "gates", "run", "--run", "fixture", "--block", "B1", "--changed")
		if code != 0 || strings.Contains(out, "design.check") {
			t.Fatalf("non-design project acquired a design gate: %d %s %s", code, out, stderr)
		}
	})
	t.Run("gates", func(t *testing.T) {
		cfg := map[string]any{"gates": map[string]any{"test": nil, "types": nil, "lint": nil, "format": nil}}
		for _, own := range []string{"design/**", "design/screens/login/v1.html", "design/", "design", "**", "docs/design.md", "design-notes.md"} {
			t.Run(own, func(t *testing.T) {
				f := b450Setup(t, cfg, map[string]any{"B1": map[string]any{"status": "open", "kind": "docs", "owned_files": []string{own}, "test_files": []string{}}})
				b1067Tree(t, f.repo)
				f.git("init", "-q")
				f.write("design/screens/login/v1.html", `<img src="https://example.invalid/image.png">`, 0644)
				code, out, stderr := f.call([]string{"CODE_FORGE_RUN_ID="}, "gates", "run", "--run", "fixture", "--block", "B1", "--changed")
				wantsGate := own == "**" || own == "design" || strings.HasPrefix(own, "design/")
				if wantsGate && (code != 1 || !strings.Contains(out, "design.check")) {
					t.Fatalf("gate bypassed: %d %s %s", code, out, stderr)
				}
				if !wantsGate && code != 0 {
					t.Fatalf("unrelated block: %d %s %s", code, out, stderr)
				}
			})
		}
	})
	t.Run("close checks the block worktree", func(t *testing.T) {
		f := newB684Fixture(t, b684Setup{review: b684Approved})
		t.Setenv("HOME", f.home)
		here, _ := os.Getwd()
		if err := os.Chdir(f.repo); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chdir(here) })
		record, err := state.ReadRun(f.home, f.run)
		if err != nil {
			t.Fatal(err)
		}
		blocks := record.Get("blocks").(ledger.Object)
		entry := blocks.Get("B1").(ledger.Object)
		entry.Set("owned_files", []any{"sample.mjs", "design/**"})
		blocks.Set("B1", entry)
		record.Set("blocks", blocks)
		if err = state.SaveRun(f.home, record); err != nil {
			t.Fatal(err)
		}
		tree := entry.Get("worktree").(ledger.Object).Get("path").(string)
		b1067Tree(t, f.repo)
		b1067Tree(t, tree)
		writeHomeFile(t, tree, "design/screens/login/v1.html", `<img src="https://example.invalid/bad.png">`)
		code, out, stderr := runCaptured(t, "block", "close", "B1", "--run", f.run, "--dry-run", "--json")
		if code != 1 || !strings.Contains(out, "design-check") {
			t.Fatalf("close missed worktree design gate: %d %s %s", code, out, stderr)
		}
	})
	t.Run("human proof uses workspace prefix in a worktree", func(t *testing.T) {
		f := newB684Fixture(t, b684Setup{review: b684Approved})
		record, err := state.ReadRun(f.home, f.run)
		if err != nil {
			t.Fatal(err)
		}
		blocks := record.Get("blocks").(ledger.Object)
		entry := blocks.Get("B1").(ledger.Object)
		entry.Set("owned_files", []any{"design/**"})
		entry.Set("status", "awaiting_human_check")
		entry.Set("human_checks", []any{"Owner approves design"})
		blocks.Set("B1", entry)
		record.Set("blocks", blocks)
		record.Set("workspace", filepath.Join(f.repo, "client"))
		b1067Tree(t, filepath.Join(f.repo, "client"))
		workspace := filepath.Join(entry.Get("worktree").(ledger.Object).Get("path").(string), "client")
		b1067Tree(t, workspace)
		b1067Lock(t, workspace)
		if err = state.SaveRun(f.home, record); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", f.home)
		here, _ := os.Getwd()
		if err = os.Chdir(workspace); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chdir(here) })
		code, out, stderr := runCaptured(t, "block", "human-pass", "B1", "--run", f.run, "--proof", "design/outcome.json", "--dry-run", "--json")
		if code != 0 {
			t.Fatalf("worktree subdirectory proof: %d %s %s", code, out, stderr)
		}
	})
	t.Run("human proof", func(t *testing.T) {
		for _, mode := range []string{"missing", "unapproved", "partial", "valid", "stale", "foreign", "changed-at-confirm", "subset"} {
			t.Run(mode, func(t *testing.T) {
				f := newB684Fixture(t, b684Setup{shared: true, review: b684Approved})
				b1067Tree(t, f.repo)
				record, err := state.ReadRun(f.home, f.run)
				if err != nil {
					t.Fatal(err)
				}
				blocks := record.Get("blocks").(ledger.Object)
				entry := blocks.Get("B1").(ledger.Object)
				entry.Set("status", "awaiting_human_check")
				entry.Set("owned_files", []any{"sample.mjs", "design/**"})
				entry.Set("human_checks", []any{"Owner approves designs"})
				if mode == "subset" {
					entry.Set("owned_files", []any{"sample.mjs", "design/screens/login/"})
				}
				blocks.Set("B1", entry)
				record.Set("blocks", blocks)
				if err = state.SaveRun(f.home, record); err != nil {
					t.Fatal(err)
				}
				t.Setenv("HOME", f.home)
				here, _ := os.Getwd()
				if err = os.Chdir(f.repo); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chdir(here) })
				proof := "design/outcome.json"
				if mode != "missing" {
					b1067Lock(t, f.repo)
				}
				switch mode {
				case "unapproved":
					writeHomeFile(t, f.repo, proof, `{"skill":"design","status":"draft","files":[]}`)
				case "partial":
					writeHomeFile(t, f.repo, "design/design.json", `{"name":"Integration","scope":["login","settings"]}`)
				case "stale":
					writeHomeFile(t, f.repo, "design/tokens/tokens.css", `:root{color:red}`)
				case "subset":
					writeHomeFile(t, f.repo, "design/design.json", `{"name":"Integration","scope":["login","settings"]}`)
					writeHomeFile(t, f.repo, "design/screens/settings/screen.json", `{"title":"Settings","versions":[{"file":"v1.html","tradeoff":"New"}]}`)
					writeHomeFile(t, f.repo, "design/screens/settings/v1.html", `<h1>Settings</h1>`)
				case "foreign":
					proof = filepath.Join(t.TempDir(), "outcome.json")
					writeHomeFile(t, filepath.Dir(proof), "outcome.json", `{"status":"approved"}`)
				}
				args := []string{"block", "human-pass", "B1", "--run", f.run, "--note", "owner checked", "--dry-run", "--json"}
				if mode != "missing" {
					args = append(args, "--proof", proof)
				}
				before := strings.Join(f.ledgerLines(), "\n")
				code, out, stderr := runCaptured(t, args...)
				valid := mode == "valid" || mode == "changed-at-confirm" || mode == "subset"
				if valid && code != 0 {
					t.Fatalf("valid proof refused: %d %s %s", code, out, stderr)
				}
				if !valid && (code != 1 || !strings.Contains(out, "design-proof")) {
					t.Fatalf("invalid proof accepted (%s): %d %s %s", mode, code, out, stderr)
				}
				if strings.Join(f.ledgerLines(), "\n") != before {
					t.Fatal("dry run wrote ledger")
				}
				oldTTY, oldAsk := humanTTY, humanAsk
				t.Cleanup(func() { humanTTY, humanAsk = oldTTY, oldAsk })
				humanTTY = func() bool { return true }
				asked := false
				humanAsk = func(string) (humanask.Result, error) {
					asked = true
					if mode == "changed-at-confirm" {
						writeHomeFile(t, f.repo, "design/tokens/tokens.css", `:root{color:blue}`)
					}
					return humanask.Confirmed, nil
				}
				realArgs := []string{"block", "human-pass", "B1", "--run", f.run, "--note", "test terminal seam"}
				if mode != "missing" {
					realArgs = append(realArgs, "--proof", proof)
				}
				code, out, stderr = runCaptured(t, realArgs...)
				if (mode == "valid" || mode == "subset") && (code != 0 || !asked) {
					t.Fatalf("real valid proof: %d %s %s", code, out, stderr)
				}
				if mode != "valid" && mode != "subset" && (code != 1 || !strings.Contains(stderr, "design-proof")) {
					t.Fatalf("real invalid proof: %d %s %s", code, out, stderr)
				}
				if !valid && asked {
					t.Fatal("invalid proof reached owner confirmation")
				}
				if mode == "changed-at-confirm" && !asked {
					t.Fatal("change-at-confirm never reached confirmation")
				}
				if (mode == "valid" || mode == "subset") && strings.Join(f.ledgerLines(), "\n") == before {
					t.Fatal("valid pass did not write the ledger")
				}
				if mode != "valid" && mode != "subset" && strings.Join(f.ledgerLines(), "\n") != before {
					t.Fatal("invalid proof wrote ledger")
				}

			})
		}
	})
}
func TestB1067DesignReferences(t *testing.T) {
	b613Env(t)
	proofDocumented := false
	for _, flag := range helpRefFlags("block human-pass", helpCommandUsage("block human-pass")) {
		if flag.Name == "--proof" && strings.Contains(flag.Meaning, "design/outcome.json") {
			proofDocumented = true
		}
	}
	if !proofDocumented {
		t.Error("human-pass reference must document the design outcome requirement")
	}
	for _, name := range []string{"design init", "design check", "design status", "design build", "design open", "design review import", "design approve"} {
		entry, ok := helpLookup(name)
		if !ok {
			t.Errorf("missing command %s", name)
			continue
		}
		ref, ok := helpRefs[name]
		if !ok || ref.when == "" || len(ref.examples) == 0 || len(ref.related) == 0 {
			t.Errorf("incomplete B801 reference %s", name)
		}
		code, out, stderr := runCaptured(t, append(strings.Fields(name), "--help")...)
		if code != 0 || !strings.HasPrefix(out, "Description:\n") || stderr != "" {
			t.Errorf("help page %s: %d %s %s", name, code, out, stderr)
		}
		usage := helpCommandUsage(name)
		if !strings.Contains(usage, "code-forge "+name) {
			t.Errorf("missing usage for %s: %s", name, usage)
		}
		if name == "design approve" && !entry.owner {
			t.Error("design approve must be marked owner-only")
		}
		for _, flag := range helpRefFlags(name, usage) {
			if flag.Meaning == "" {
				t.Errorf("undocumented %s %s", name, flag.Name)
			}
		}
	}
}
