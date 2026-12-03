package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/ledger"
	"github.com/ricardov03/code-forge/native/state"
)

func TestB1133StartMaxBlocks(t *testing.T) {
	for _, mode := range []string{"flag", "config", "default", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CODE_FORGE_RUN_ID", "")
			f, base := b1010StartFixture(t)
			args := []string{"lane", "start", "--cwd", f.repo, "--base", base, "--run", "r-lane", "--worker-pid", strconv.Itoa(os.Getpid())}
			if mode == "flag" {
				args = append(args, "--max-blocks", "5")
			}
			if mode == "invalid" {
				args = append(args, "--max-blocks", "0")
			}
			if mode == "config" {
				p := filepath.Join(f.repo, ".code-forge.yml")
				b1010bWrite(t, p, append(b1010bRead(t, p), []byte("lane:\n  max_blocks: 4\n")...))
				b1010Git(t, f.repo, "add", ".")
				b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "config")
				args[5] = b1010Git(t, f.repo, "rev-parse", "HEAD")
			}
			code, out, errs := runCaptured(t, args...)
			if mode == "invalid" {
				if code != 2 || !strings.Contains(errs, "positive integer") {
					t.Fatalf("%d %s %s", code, out, errs)
				}
				return
			}
			if code != 0 {
				t.Fatalf("%d %s %s", code, out, errs)
			}
			want := float64(2)
			if mode == "flag" {
				want = 5
			}
			if mode == "config" {
				want = 4
			}
			if got := f.read(t, "r-lane")["lane"].(map[string]any)["max_blocks"]; got != want {
				t.Fatalf("max_blocks=%v want %v", got, want)
			}
		})
	}
}

func TestB1133PinThreeClosedBlocks(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		t.Run(fmt.Sprint(foreign), func(t *testing.T) {
			f, base, _ := b1010bLane(t)
			for _, id := range []string{"B2", "B3"} {
				file, body := id+".txt", id+"\n"
				b1010bWrite(t, filepath.Join(f.repo, file), []byte(body))
				b1010Git(t, f.repo, "add", ".")
				b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", id+": feature")
				b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) {
					r["blocks"].(map[string]any)[id] = map[string]any{"status": "closed", "base_sha": base, "owned_files": []string{file}, "opened_at": "2000-01-01T00:00:00Z"}
				})
				hash, _ := gitx.ContentHash(f.repo, file)
				for _, event := range []string{"dispatch", "block.close", "review.approved", "review.result"} {
					if _, err := state.WriteSigned(f.home, "r-lane", ledger.Object{{Key: "event", Value: event}, {Key: "block", Value: id}, {Key: "file", Value: file}, {Key: "content_hash", Value: hash}, {Key: "approved", Value: true}, {Key: "open", Value: []any{}}}); err != nil {
						t.Fatal(err)
					}
				}
			}
			foreignSHA := b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit-tree", b1010Git(t, f.repo, "rev-parse", "HEAD^{tree}"), "-m", "foreign root")
			b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) {
				delete(r, "lane")
				if foreign {
					r["blocks"].(map[string]any)["B3"].(map[string]any)["base_sha"] = foreignSHA
				}
			})
			code, out, errs := runCaptured(t, "lane", "pin", "--run", "r-lane", "--base", base)
			if foreign {
				if code != 1 || !strings.Contains(errs, "block B3") || !strings.Contains(errs, "descend") {
					t.Fatalf("%d %s %s", code, out, errs)
				}
				if f.read(t, "r-lane")["lane"] != nil {
					t.Fatal("refusal wrote pin")
				}
				return
			}
			if code != 0 {
				t.Fatalf("pin %d %s %s", code, out, errs)
			}
			code, out, errs = runCaptured(t, "lane", "ready", "--run", "r-lane", "--json")
			if code != 0 || !strings.Contains(out, `"ready":true`) {
				t.Fatalf("ready %d %s %s", code, out, errs)
			}
		})
	}
}

func TestB1133OpenUsesFrozenLimit(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	f, _ := b1010OpenFixture(t)
	b1010EditRecord(t, f.home, "r-lane", func(r map[string]any) { r["lane"].(map[string]any)["max_blocks"] = float64(3) })
	for _, id := range []string{"B1", "B2", "B3"} {
		if code, out := b1010Open(t, f, id); code != 0 {
			t.Fatalf("%s: %d %s", id, code, out)
		}
	}
	if code, out := b1010Open(t, f, "B4"); code != 1 || !strings.Contains(out, "at most 3 blocks") {
		t.Fatalf("limit: %d %s", code, out)
	}
}

func TestB1133InitAndFixLaneDefault(t *testing.T) {
	side := b527Go(t, []string{"--no-interaction", "--skip-doctor", "--no-jev"}, nil)
	if cfg := b939Config(t, side); !strings.Contains(cfg, "\nlane:\n  max_blocks: 2\n") {
		t.Fatalf("missing lane default: %s", cfg)
	}
	_, repo := smallProject(t, b791Fixed+"lane: {}\n")
	file := filepath.Join(repo, ".code-forge.yml")
	code, out, errs := runCaptured(t, "config", "fix")
	if code != 0 || !strings.Contains(out, "lane-max-blocks") || !strings.Contains(readText(t, file), "max_blocks: 2") {
		t.Fatalf("fix: %d %s %s", code, out, errs)
	}
}
