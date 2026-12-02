package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ricardov03/code-forge/native/config"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/sign"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1043TrivialConfig(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	keys := initNewKeys(nil)
	if blockObject(keys.Get("trivial")).Get("enabled") != true {
		t.Fatal("init lacks enabled trivial default")
	}
	keep := initNewKeys(ledger.Object{{Key: "trivial", Value: ledger.Object{{Key: "enabled", Value: false}}}})
	if blockObject(keep.Get("trivial")).Get("enabled") != false {
		t.Fatal("init re-enabled disabled trivial lane")
	}
	text := b791Old + "trivial:\n  enabled: false # audit disabled\n"
	result := cfxRun(".code-forge.yml", text)
	if result.loadErr != "" || result.unsafe != "" || len(result.left) != 0 || !strings.Contains(result.after, "enabled: false # audit disabled") {
		t.Fatalf("fixer must preserve off switch: %+v", result)
	}
	cfg, _, err := config.ParseTextOrdered(result.after, ".code-forge.yml")
	if err != nil {
		t.Fatal(err)
	}
	if issues := config.SchemaIssues(cfg, ""); len(issues) != 0 {
		t.Fatal(issues)
	}
	cfg["trivial"] = map[string]any{"enabled": "false"}
	if issues := config.SchemaIssues(cfg, ""); len(issues) == 0 {
		t.Fatal("schema accepted nonboolean switch")
	}
}

func TestB1043TrivialAudit(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, scenario := range []string{"clean", "warning", "critical", "nit", "flow", "rejected"} {
		t.Run(scenario, func(t *testing.T) {
			escape := scenario != "clean" && scenario != "rejected"
			f := newB789Fixture(t, false, "closed")
			cfg := landTestConfig(nil)
			cfg["levels"].(map[string]any)["L2"] = map[string]any{"model": "claude-x"}
			cfg["trivial"] = map[string]any{"enabled": true}
			raw, err := json.Marshal(cfg)
			f.must(err)
			if scenario == "flow" {
				raw = []byte("version: 1\nprovider: anthropic\nlevels:\n  L0: {model: claude-haiku-4-5-20251001}\n  L1: {model: claude-sonnet-5}\n  L2: {model: claude-x}\n  L3: {model: claude-fable-5-2}\ntrivial: &tiny {enabled: true}\n")
			}
			f.must(os.WriteFile(filepath.Join(f.repo, ".code-forge.yml"), raw, 0600))
			f.git(f.repo, "add", ".")
			f.git(f.repo, "commit", "-qm", "landed tiny change")
			head := f.git(f.repo, "rev-parse", "HEAD")
			selected, skipped := "", ""
			for i := 0; selected == "" || skipped == ""; i++ {
				id := fmt.Sprintf("T%d", i)
				sum := sha256.Sum256([]byte("fixture\x00" + f.run + "\x00" + id))
				if binary.BigEndian.Uint64(sum[:8])%10 == 0 {
					selected = id
				} else {
					skipped = id
				}
			}
			entry := f.entry.Clone()
			entry.Set("kind", "trivial")
			entry.Set("landed", ledger.Object{{Key: "commit", Value: head}})
			blocks := blockObject(f.record.Get("blocks"))
			blocks.Set(selected, entry)
			blocks.Set(skipped, entry.Clone())
			f.record.Set("blocks", blocks)
			f.must(state.SaveRun(f.home, f.record))
			bin := t.TempDir()
			script, err := os.ReadFile(filepath.Join("..", "..", "worker", "testdata", "b545_fake_light.sh"))
			f.must(err)
			if escape {
				script = bytes.ReplaceAll(script, []byte("case \"$in\" in"), []byte("in=\"$in WARNME\"\ncase \"$in\" in"))
				script = bytes.ReplaceAll(script, []byte("b.txt"), []byte("sample.mjs"))
			}
			if scenario == "critical" {
				script = bytes.ReplaceAll(script, []byte(`"severity":"warning"`), []byte(`"severity":"critical"`))
			}
			if scenario == "nit" {
				script = bytes.ReplaceAll(script, []byte(`"severity":"warning"`), []byte(`"severity":"nit"`))
				script = bytes.ReplaceAll(script, []byte(`"passed":false`), []byte(`"passed":true`))
			}
			if scenario == "rejected" {
				script = bytes.ReplaceAll(script, []byte(`"passed":true`), []byte(`"passed":false`))
			}
			// The audit is always full-lens, even for a tiny cosmetic diff.
			script = bytes.Replace(script, []byte("heads=$("), []byte("printf '%s' \"$in\" > \"$B1043_PACKET\"\nheads=$("), 1)
			f.must(os.WriteFile(filepath.Join(bin, "claude"), script, 0700))
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			packet := filepath.Join(t.TempDir(), "packet")
			t.Setenv("B1043_PACKET", packet)
			err = landAfterRun(f.home, f.run, cfg, f.repo, []string{selected, skipped}, io.Discard)
			if scenario == "clean" && err != nil {
				t.Fatalf("clean audit: %v", err)
			}
			if scenario == "rejected" && (err == nil || !strings.Contains(err.Error(), "did not approve")) {
				t.Fatalf("finding-free rejection: got %v, want unapproved audit refusal", err)
			}
			rows, e := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge/ledger"), "fixture")
			f.must(e)
			audits, off, sessions := 0, 0, 0
			for _, v := range rows {
				r := v.(map[string]any)
				if r["event"] == "session" {
					sessions++
				}
				if r["event"] == "trivial.audit" {
					audits++
					checked, e := sign.VerifyRow(r, make([]byte, 32))
					if e != nil || !checked.OK {
						t.Fatal("unsigned audit")
					}
					if r["block"] == selected {
						want := fmt.Sprintf("%x", sha256.Sum256([]byte("new\n")))
						if r["content_hashes"].(map[string]any)["sample.mjs"] != want {
							t.Fatal("audit did not bind exact landed content")
						}
					}
					if r["block"] == selected && r["selected"] != true {
						t.Fatal("hashed sample missed")
					}
					if r["block"] == skipped && r["selected"] != false {
						t.Fatal("nonsample audited")
					}
				}
				if r["event"] == "trivial.disabled" {
					off++
				}
			}
			if audits != 2 || sessions != 1 {
				t.Fatalf("hashed audit rows=%d want 2; err=%v rows=%v", audits, err, rows)
			}
			body, e := os.ReadFile(packet)
			f.must(e)
			if !strings.Contains(string(body), "# Lens: full") {
				t.Fatalf("audit lens: %s", body)
			}
			live, e := config.Load(f.repo)
			f.must(e)
			if escape {
				if off != 1 || blockMap(live["trivial"])["enabled"] != false || err == nil {
					t.Fatalf("escaped finding did not stop lane: off=%d cfg=%v err=%v", off, live["trivial"], err)
				}
				build := &bnBuild{runID: f.run, home: f.home}
				binnacle := build.binnacle(rows, f.record, time.Now(), func(s string) string { return s }, "")
				if !strings.Contains(bnRenderBinnacle(binnacle, func(s string) string { return s }), "Trivial lane disabled") {
					t.Fatal("missing binnacle incident")
				}
			} else if off != 0 || blockMap(live["trivial"])["enabled"] != true {
				t.Fatal("clean audit disabled lane")
			}
			// A deliberate re-enable survives retrying a previously recorded escape.
			if escape {
				f.must(os.WriteFile(filepath.Join(f.repo, ".code-forge.yml"), raw, 0600))
			}
			// A completed identity is not sampled or charged again.
			retryErr := landAfterRun(f.home, f.run, cfg, f.repo, []string{selected, skipped}, io.Discard)
			if scenario == "clean" && retryErr != nil {
				t.Fatalf("clean replay: %v", retryErr)
			}
			if (escape || scenario == "rejected") && retryErr == nil {
				t.Fatal("replay lost the audit refusal")
			}
			live, e = config.Load(f.repo)
			f.must(e)
			if blockMap(live["trivial"])["enabled"] != true {
				t.Fatal("replay disabled a finding-free rejection or overwrote a deliberate re-enable")
			}
			repeated, e := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge/ledger"), "fixture")
			f.must(e)
			count, disables, repeatedSessions := 0, 0, 0
			for _, v := range repeated {
				switch v.(map[string]any)["event"] {
				case "trivial.audit":
					count++
				case "trivial.disabled":
					disables++
				case "session":
					repeatedSessions++
				}
			}
			if count != 2 || disables != off || repeatedSessions != sessions {
				t.Fatalf("replay added evidence or charges: audits=%d disables=%d sessions=%d", count, disables, repeatedSessions)
			}
		})
	}
}

func TestB1043TrivialAuditCombinedContinues(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f := newB789Fixture(t, false, "closed")
	cfg := landTestConfig(nil)
	cfg["levels"].(map[string]any)["L2"] = map[string]any{"model": "claude-x"}
	cfg["trivial"] = map[string]any{"enabled": true}
	raw, err := json.Marshal(cfg)
	f.must(err)
	f.must(os.WriteFile(filepath.Join(f.repo, ".code-forge.yml"), raw, 0600))
	f.git(f.repo, "add", ".")
	f.git(f.repo, "commit", "-qm", "B1: landed tiny change")
	head := f.git(f.repo, "rev-parse", "HEAD")
	// Pin a sampled lane with signed approvals of every committed file.
	laneRun := ""
	for i := 0; laneRun == ""; i++ {
		candidate := fmt.Sprintf("audit-lane-%d", i)
		sum := sha256.Sum256([]byte("fixture\x00" + candidate + "\x00B1"))
		if binary.BigEndian.Uint64(sum[:8])%10 == 0 {
			laneRun = candidate
		}
	}
	entry := f.entry.Clone()
	entry.Set("kind", "trivial")
	entry.Set("opened_at", "2000-01-01T00:00:00Z")
	entry.Set("owned_files", []any{"sample.mjs", ".code-forge.yml"})
	record := f.record.Clone()
	record.Set("run_id", laneRun)
	record.Set("blocks", ledger.Object{{Key: "B1", Value: entry}})
	record.Set("lane", ledger.Object{{Key: "base", Value: f.base}, {Key: "branch", Value: "main"}})
	f.must(state.SaveRun(f.home, record))
	f.must(os.WriteFile(filepath.Join(f.home, ".code-forge/runs", laneRun+".key"), make([]byte, 32), 0600))
	for _, event := range []string{"dispatch", "block.close"} {
		_, err := state.WriteSigned(f.home, laneRun, ledger.Object{{Key: "event", Value: event}, {Key: "block", Value: "B1"}})
		f.must(err)
	}
	for file, body := range map[string][]byte{"sample.mjs": []byte("new\n"), ".code-forge.yml": raw} {
		for _, event := range []string{"review.approved", "review.result"} {
			_, err := state.WriteSigned(f.home, laneRun, ledger.Object{{Key: "event", Value: event}, {Key: "block", Value: "B1"}, {Key: "file", Value: file}, {Key: "content_hash", Value: fmt.Sprintf("%x", sha256.Sum256(body))}, {Key: "approved", Value: true}})
			f.must(err)
		}
	}
	// Exercise the already-promoted finish path, without invoking promotion or CI.
	integration := filepath.Join(t.TempDir(), "integration")
	f.git(f.repo, "worktree", "add", "-b", "integration", integration, head)
	combined := f.record.Clone()
	combined.Set("run_id", "audit-combined")
	combined.Set("workspace", integration)
	combined.Set("blocks", ledger.Object{})
	f.must(state.SaveRun(f.home, combined))
	f.must(os.WriteFile(filepath.Join(f.home, ".code-forge/runs/audit-combined.key"), make([]byte, 32), 0600))
	for _, event := range []string{"lane.combine", "lane.combine.promoted"} {
		_, err := state.WriteSigned(f.home, "audit-combined", ledger.Object{{Key: "event", Value: event}, {Key: "base", Value: f.base}, {Key: "head", Value: head}, {Key: "lanes", Value: []any{"missing-lane", laneRun}}})
		f.must(err)
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "worker", "testdata", "b545_fake_light.sh"))
	f.must(err)
	script = bytes.ReplaceAll(script, []byte("case \"$in\" in"), []byte("in=\"$in WARNME\"\ncase \"$in\" in"))
	script = bytes.ReplaceAll(script, []byte("b.txt"), []byte("sample.mjs"))
	bin := t.TempDir()
	f.must(os.WriteFile(filepath.Join(bin, "claude"), script, 0700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	err = laneFinish(f.home, "audit-combined")
	if err == nil || !strings.Contains(err.Error(), "missing-lane") {
		t.Fatalf("finish must preserve the first lane error: %v", err)
	}
	live, err := config.Load(f.repo)
	f.must(err)
	if blockMap(live["trivial"])["enabled"] != false {
		t.Fatal("first lane error skipped a later lane's escaped finding")
	}
	rows, err := ledger.ReadAllRows(filepath.Join(f.home, ".code-forge/ledger"), "fixture")
	f.must(err)
	found := false
	for _, v := range rows {
		r := v.(map[string]any)
		if r["run"] == laneRun && r["event"] == "trivial.disabled" && r["commit"] == head {
			checked, err := sign.VerifyRow(r, make([]byte, 32))
			if err != nil || !checked.OK {
				t.Fatal("unsigned later-lane incident")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("later lane did not record its escape at the pinned commit")
	}
}
