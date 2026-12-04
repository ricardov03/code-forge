package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/gitx"
	"github.com/ricardov03/code-forge/native/testexec"
)

func b1062Project(t *testing.T) string {
	t.Helper()
	_, repo := smallProject(t, "")
	for file, data := range map[string]string{
		"design/design.json":               `{"name":"Fixture","scope":["login"],"widths":[390,1440]}`,
		"design/screens/login/screen.json": `{"title":"Login","versions":[{"file":"v1.html","tradeoff":"Simple"}]}`,
		"design/screens/login/v1.html":     `<!doctype html><link rel="stylesheet" href="../../tokens/tokens.css"><h1>Login</h1>`,
		"design/tokens/tokens.css":         `@import "extra.css"; [data-theme=dark] {color:white} body {background:url('../assets/bg.svg')}`,
		"design/tokens/extra.css":          `:root {color-scheme:light dark}`,
		"design/assets/bg.svg":             `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	} {
		writeHomeFile(t, repo, file, data)
	}
	return repo
}
func b1062JSON(t *testing.T, verb string, want int) map[string]any {
	t.Helper()
	code, out, stderr := runCaptured(t, "design", verb, "--json")
	if code != want {
		t.Fatalf("%s: code=%d want=%d stdout=%s stderr=%s", verb, code, want, out, stderr)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		t.Fatalf("%s: invalid JSON %q: %v", verb, out, err)
	}
	return data
}
func b1062Git(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := testexec.Command(t, "git", args...)
	cmd.Dir = repo
	cmd.Env = append(gitx.ChildEnv(), "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}
func TestB1062DiscoveryAndScope(t *testing.T) {
	t.Run("initialized tree is portable", func(t *testing.T) {
		smallProject(t, "")
		code, _, stderr := runCaptured(t, "design", "init")
		if code != 0 {
			t.Fatalf("init: %d %s", code, stderr)
		}
		b1062JSON(t, "check", 0)
	})
	repo := b1062Project(t)
	if got := b1062JSON(t, "check", 0); got["ok"] != true {
		t.Fatalf("check: %v", got)
	}
	got := b1062JSON(t, "status", 0)
	if got["allApproved"] != false || len(got["screens"].([]any)) != 1 {
		t.Fatalf("status: %v", got)
	}
	writeHomeFile(t, repo, "design/design.json", `{"name":"Fixture","scope":["login","missing"]}`)
	if got := b1062JSON(t, "check", 1); !strings.Contains(fmt.Sprint(got["problems"]), "no design") {
		t.Fatalf("scope: %v", got)
	}
	writeHomeFile(t, repo, "design/design.json", `{"name":"Fixture","scope":["login"]}`)
	writeHomeFile(t, repo, "design/screens/login/screen.json", `{"title":"Login","versions":[{"file":"v10.html","tradeoff":"Ten"},{"file":"v2.html","tradeoff":"Two"},{"file":"v1.html","tradeoff":"One"}]}`)
	for _, v := range []string{"2", "10"} {
		writeHomeFile(t, repo, "design/screens/login/v"+v+".html", `<style>@media(prefers-color-scheme:dark){}</style>`)
	}
	writeHomeFile(t, repo, "design/directions/calm/direction.json", `{"title":"Calm","tradeoff":"Space"}`)
	writeHomeFile(t, repo, "design/directions/calm/index.html", `<h1>Calm</h1>`)
	got = b1062JSON(t, "status", 0)
	screens := got["screens"].([]any)
	if len(screens) != 3 || screens[1].(map[string]any)["ref"] != "login@v2" || screens[2].(map[string]any)["ref"] != "login@v10" || len(got["directions"].([]any)) != 1 {
		t.Fatalf("discovery: %v", got)
	}
}
func TestB1062Portability(t *testing.T) {
	for name, body := range map[string]string{
		"src": `<img SRC = "https://example.invalid/a">`, "href": `<a href='http://example.invalid/'>x</a>`, "protocol": `<img src=//example.invalid/a>`,
		"entity": `<img src="&#104;ttps://example.invalid/a">`, "srcset": `<img srcset="data:image/png;base64,AAA 1x, //example.invalid/b 2x">`,
		"import": `<style>@import 'https://example.invalid/a.css';</style>`, "css": `<div style="background:URL(//example.invalid/a)"></div>`,
		"escapedCSS": `<style>body{background:u\72l(\68 ttps://example.invalid/a)}</style>`, "escape": `<img src="../../../secret">`, "encodedEscape": `<img src="%2e%2e/%2e%2e/%2e%2e/secret">`,
		"absolute": `<img src="/etc/hosts">`, "windows": `<img src="C:\assets\a.png">`,
		"background":  `<body background="https://example.invalid/a">`,
		"svg fill":    `<svg><path fill="url(https://example.invalid/a)"></path></svg>`,
		"imagesrcset": `<link imagesrcset="//example.invalid/a 1x">`,
		"srcdoc":      `<iframe srcdoc="&lt;img src='https://example.invalid/a'&gt;"></iframe>`,
		"base":        `<base href="data:text/html,hello">`,
		"refresh":     `<meta http-equiv=refresh content="0;url=https://example.invalid">`,
	} {
		t.Run(name, func(t *testing.T) {
			repo := b1062Project(t)
			writeHomeFile(t, repo, "design/screens/login/v1.html", body)
			got := b1062JSON(t, "check", 1)
			want := "remote"
			switch name {
			case "escape", "encodedEscape":
				want = "escapes"
			case "absolute", "windows":
				want = "absolute"
			case "base":
				want = "base elements"
			case "refresh":
				want = "meta refresh"
			}
			if !strings.Contains(fmt.Sprint(got["problems"]), want) {
				t.Fatalf("%s: expected %q, got %v", name, want, got)
			}
		})
	}
	t.Run("UTF8 and case", func(t *testing.T) {
		repo := b1062Project(t)
		writeHomeFile(t, repo, "design/assets/à.svg", "<svg/>")
		writeHomeFile(t, repo, "design/screens/login/v1.html", `<img src=../../assets/à.svg srcset="../../assets/à.svg 1x">`)
		b1062JSON(t, "check", 0)
		writeHomeFile(t, repo, "design/screens/login/v1.html", `<img src=../../assets/À.svg>`)
		got := b1062JSON(t, "check", 1)
		if _, err := os.Stat(filepath.Join(repo, "design/assets/À.svg")); err == nil && !strings.Contains(fmt.Sprint(got["problems"]), "case") {
			t.Fatal(got)
		}
	})
	t.Run("linked CSS", func(t *testing.T) {
		repo := b1062Project(t)
		writeHomeFile(t, repo, "design/tokens/extra.css", `@import "https://example.invalid/x";`)
		got := b1062JSON(t, "check", 1)
		if !strings.Contains(fmt.Sprint(got["problems"]), "remote") {
			t.Fatal(got)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		repo := b1062Project(t)
		outside := t.TempDir()
		writeHomeFile(t, outside, "a.svg", "outside")
		if err := os.Symlink(filepath.Join(outside, "a.svg"), filepath.Join(repo, "design/assets/out.svg")); err != nil {
			t.Fatal(err)
		}
		writeHomeFile(t, repo, "design/screens/login/v1.html", `<img src="../../assets/out.svg">`)
		got := b1062JSON(t, "check", 1)
		if !strings.Contains(fmt.Sprint(got), "symlink") {
			t.Fatal(got)
		}
	})
	t.Run("dark warning", func(t *testing.T) {
		repo := b1062Project(t)
		writeHomeFile(t, repo, "design/screens/login/v1.html", `<h1>Plain</h1>`)
		got := b1062JSON(t, "check", 0)
		if len(got["warnings"].([]any)) != 1 {
			t.Fatal(got)
		}
	})
}
func TestB1062ManifestSync(t *testing.T) {
	for _, mode := range []string{"missing", "undeclared", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			repo := b1062Project(t)
			switch mode {
			case "missing":
				writeHomeFile(t, repo, "design/screens/login/screen.json", `{"title":"Login","versions":[{"file":"v1.html","tradeoff":"One"},{"file":"v2.html","tradeoff":"Missing"}]}`)
			case "undeclared":
				writeHomeFile(t, repo, "design/screens/login/v2.html", `<h1>Two</h1>`)
			case "unknown":
				writeHomeFile(t, repo, "design/screens/login/screen.json", `{"title":"Login","typo":true,"versions":[{"file":"v1.html","tradeoff":"One"}]}`)
			}
			got := b1062JSON(t, "check", 1)
			want := map[string]string{"missing": "manifest version file is missing", "undeclared": "discovered version is absent", "unknown": `unknown field "typo"`}[mode]
			if !strings.Contains(fmt.Sprint(got["problems"]), want) {
				t.Fatalf("%s: expected %q, got %v", mode, want, got)
			}
		})
	}
}
func TestB1062ApprovalHashes(t *testing.T) {
	repo := b1062Project(t)
	got := b1062JSON(t, "status", 0)
	screen := got["screens"].([]any)[0].(map[string]any)
	first := screen["lockHash"]
	files := []map[string]string{}
	for _, file := range []string{"screens/login/v1.html", "tokens/tokens.css", "tokens/extra.css", "assets/bg.svg"} {
		data, _ := os.ReadFile(filepath.Join(repo, "design", file))
		files = append(files, map[string]string{"path": "design/" + file, "sha256": fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	data, _ := json.Marshal(map[string]any{"skill": "design", "status": "approved", "approved_by": "owner", "files": files, "checks": []any{map[string]any{"name": "portable", "result": "pass", "detail": []string{"local links"}}}})
	writeHomeFile(t, repo, "design/outcome.json", string(data))
	got = b1062JSON(t, "status", 0)
	if got["allApproved"] != true {
		t.Fatalf("approval: %v", got)
	}
	var draft map[string]any
	_ = json.Unmarshal(data, &draft)
	draft["status"] = "draft"
	draftData, _ := json.Marshal(draft)
	writeHomeFile(t, repo, "design/outcome.json", string(draftData))
	got = b1062JSON(t, "check", 0)
	if got["screens"].([]any)[0].(map[string]any)["stale"] != false || got["allApproved"] != false {
		t.Fatalf("draft is not a stale approval: %v", got)
	}
	writeHomeFile(t, repo, "design/outcome.json", string(data))
	writeHomeFile(t, repo, "design/tokens/extra.css", `:root {color-scheme:light dark; color:red}`)
	got = b1062JSON(t, "status", 0)
	if got["allApproved"] != false || got["screens"].([]any)[0].(map[string]any)["lockHash"] == first {
		t.Fatalf("stale transitive lock: %v", got)
	}
	b1062JSON(t, "check", 1)
}
func TestB1062ReviewedImmutable(t *testing.T) {
	repo := b1062Project(t)
	b1062Git(t, repo, "add", ".")
	b1062Git(t, repo, "commit", "-qm", "fixture")
	writeHomeFile(t, repo, "design/reviews/r.json", `{"kind":"code-forge.design-review","version":1,"who":"owner","created":"2026-12-02T12:00:00Z","items":[{"ref":"login@v1","file":"screens/login/v1.html","verdict":"none","reason":"","comments":[]}]}`)
	b1062JSON(t, "check", 0)
	b1062Git(t, repo, "add", ".")
	b1062Git(t, repo, "commit", "-qm", "review")
	writeHomeFile(t, repo, "design/screens/login/v1.html", `<h1>Changed reviewed version</h1>`)
	got := b1062JSON(t, "check", 1)
	if !strings.Contains(fmt.Sprint(got["problems"]), "reviewed version changed") {
		t.Fatalf("immutability: %v", got)
	}
}
func TestB1062StaleGallery(t *testing.T) {
	repo := b1062Project(t)
	got := b1062JSON(t, "status", 0)
	hash, ok := got["inputHash"].(string)
	if !ok || len(hash) != 64 {
		t.Fatalf("input hash: %v", got)
	}
	writeHomeFile(t, repo, "design/index.html", "<!-- code-forge-design-input-sha256:"+hash+" -->")
	b1062JSON(t, "check", 0)
	writeHomeFile(t, repo, "design/assets/new.svg", "<svg/>")
	got = b1062JSON(t, "check", 1)
	if !strings.Contains(fmt.Sprint(got["problems"]), "stale index.html") {
		t.Fatalf("stale: %v", got)
	}
}
