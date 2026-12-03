package gallery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"design.json":                    `{"name":"Review <safe>","scope":["home","account"]}`,
		"screens/home/screen.json":       `{"title":"Home","group":"Core","versions":[{"file":"v1.html","tradeoff":"Simple"},{"file":"v2.html","tradeoff":"Denser","answers":["c1"]}]}`,
		"screens/home/v1.html":           `<!doctype html><link rel="stylesheet" href="../../tokens/tokens.css"><body>First</body>`,
		"screens/home/v2.html":           `<!doctype html><link rel="stylesheet" href="../../tokens/tokens.css"><body>Second</body>`,
		"screens/account/screen.json":    `{"title":"Account","group":"Settings","versions":[{"file":"v1.html","tradeoff":"Private"}]}`,
		"screens/account/v1.html":        `<!doctype html><body>Account</body>`,
		"directions/calm/direction.json": `{"title":"Calm","tradeoff":"Whitespace"}`,
		"directions/calm/index.html":     `<!doctype html><body>Calm</body>`,
		"tokens/tokens.css":              `body{background:rgb(255,255,255)}[data-theme=dark] body{background:rgb(1,2,3)}`,
		"reviews/one.json":               `{"kind":"code-forge.design-review","version":1,"who":"Owner","created":"2026-12-02T00:00:00Z","items":[{"ref":"home@v1","file":"screens/home/v1.html","verdict":"none","reason":"","comments":[{"id":"c1","text":"Tighter","where":"header"}]}]}`,
	}
	for f, b := range files {
		writeFixture(t, root, f, b)
	}
	return root
}
func writeFixture(t *testing.T, root, f, b string) {
	t.Helper()
	p := filepath.Join(root, f)
	if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(b), 0644); e != nil {
		t.Fatal(e)
	}
}
func TestGalleryBuildAndOpen(t *testing.T) {
	root := fixture(t)
	p, e := Build(root)
	if e != nil {
		t.Fatal(e)
	}
	first := readBuilt(t, p)
	before, e := os.Stat(p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Build(root); e != nil {
		t.Fatal(e)
	}
	second := readBuilt(t, p)
	after, e := os.Stat(p)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(first, second) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged inputs changed gallery")
	}
	var opened string
	if e = Open(root, "home@v1", func(s string) error { opened = s; return nil }); e != nil {
		t.Fatal(e)
	}
	u, e := url.Parse(opened)
	if e != nil || u.Scheme != "file" || u.Fragment != "screen=home@v1" {
		t.Fatal(opened, e)
	}
	writeFixture(t, root, "screens/home/v2.html", "<body>Updated</body>")
	if e = Open(root, "", func(string) error { return nil }); e != nil {
		t.Fatal(e)
	}
	changed := readBuilt(t, p)
	if bytes.Equal(first, changed) {
		t.Fatal("stale gallery not rebuilt")
	}
}
func TestGalleryContainedResourcesAndLock(t *testing.T) {
	root := fixture(t)
	b := readBuilt(t, filepath.Join(root, "screens/home/v2.html"))
	writeFixture(t, root, "outcome.json", fmt.Sprintf(`{"status":"approved","files":[{"path":"screens/home/v2.html","sha256":"%x"}]}`, sha256.Sum256(b)))
	p, e := Build(root)
	if e != nil {
		t.Fatal(e)
	}
	d := builtData(t, p)
	var home Entry
	for _, x := range d.Entries {
		if x.ID == "home" {
			home = x
		}
	}
	if len(home.Versions) != 2 || !home.Versions[1].Approved || home.Versions[1].Stale {
		t.Fatal("valid lock not reflected")
	}
	writeFixture(t, root, "screens/home/v2.html", "<body>changed</body>")
	p, e = Build(root)
	if e != nil {
		t.Fatal(e)
	}
	d = builtData(t, p)
	foundHome := false
	for _, x := range d.Entries {
		if x.ID == "home" {
			foundHome = true
			if len(x.Versions) != 2 || !x.Versions[1].Stale {
				t.Fatal("changed approved screen not stale")
			}
		}
	}
	if !foundHome {
		t.Fatal("home disappeared")
	}
	var manifest struct {
		Name  string   `json:"name"`
		Scope []string `json:"scope"`
	}
	if e = json.Unmarshal(d.Manifest, &manifest); e != nil || manifest.Name != "Review <safe>" || len(manifest.Scope) != 2 || len(d.Screens) != 2 || len(d.Directions) != 1 || len(d.Reviews) != 1 || len(home.Versions[1].Answers) != 1 || home.Versions[1].Answers[0] != "c1" {
		t.Fatal("lost tree metadata", d)
	}
	var review struct {
		Items []struct {
			Comments []struct {
				ID   string `json:"id"`
				Text string `json:"text"`
			} `json:"comments"`
		} `json:"items"`
	}
	if e = json.Unmarshal(d.Reviews[0], &review); e != nil || len(review.Items) != 1 || len(review.Items[0].Comments) != 1 || review.Items[0].Comments[0].ID != "c1" || review.Items[0].Comments[0].Text != "Tighter" {
		t.Fatal("lost comments")
	}
	outside := filepath.Join(t.TempDir(), "secret.css")
	if e = os.WriteFile(outside, []byte("secret"), 0644); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(outside, filepath.Join(root, "tokens/escape.css")); e != nil {
		t.Fatal(e)
	}
	writeFixture(t, root, "screens/home/v2.html", `<link href="../../tokens/escape.css">`)
	if _, e = Build(root); e == nil || !strings.Contains(e.Error(), "path leaves design/") {
		t.Fatal("symlink escape not refused correctly", e)
	}
	if e = os.Remove(filepath.Join(root, "tokens/escape.css")); e != nil {
		t.Fatal(e)
	}
	writeFixture(t, root, "screens/home/v2.html", `<img src="https://example.invalid/pixel">`)
	if _, e = Build(root); e == nil || !strings.Contains(e.Error(), "https://example.invalid/pixel") {
		t.Fatal("remote resource not refused correctly", e)
	}
}

// Decodes the generated data payload, not template source assertions.
func builtData(t *testing.T, p string) Data {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	start := bytes.Index(b, []byte(`<script id="design-data" type="application/json">`))
	if start < 0 {
		t.Fatal("no data payload")
	}
	b = b[start+len(`<script id="design-data" type="application/json">`):]
	end := bytes.Index(b, []byte("</script>"))
	if end < 0 {
		t.Fatal("unterminated data payload")
	}
	var d Data
	if e = json.Unmarshal(b[:end], &d); e != nil {
		t.Fatal(e)
	}
	return d
}

func browserProof(t *testing.T, p, script string) map[string]any {
	t.Helper()
	path := ""
	for _, candidate := range []string{os.Getenv("CHROME_BIN"), "google-chrome", "chromium", "chromium-browser", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if p, e := exec.LookPath(candidate); e == nil {
			path = p
			break
		}
	}
	// Owner lane contract requires a clear skip when no Chrome exists; CI Ubuntu supplies Chrome.
	if path == "" {
		if os.Getenv("GALLERY_REQUIRE_CHROME") == "1" {
			t.Fatal("Chrome binary unavailable: GALLERY_REQUIRE_CHROME=1 requires browser release proof")
		}
		t.Skip("Chrome binary unavailable: offline gallery browser checks skipped")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	driver := `<output id="browser-proof"></output><script>(async()=>{try{` + script + `}catch(e){document.querySelector('#browser-proof').textContent=JSON.stringify({error:String(e)})}})()</script>`
	testPage := filepath.Join(filepath.Dir(p), "browser-test.html")
	if e = os.WriteFile(testPage, append(b, []byte(driver)...), 0644); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	var chromeErr bytes.Buffer
	var cmd *exec.Cmd
	// Match the review browser's isolated defaults, including use-mock-keychain:
	// native keychain teardown hits Chrome's watchdog with a fresh macOS HOME.
	// Real-time polling also lets iframe messages finish before the proof timer;
	// --virtual-time-budget can exhaust that timer before the frames respond.
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(path), chromedp.UserDataDir(t.TempDir()), chromedp.NoSandbox, chromedp.Flag("disable-background-networking", true), chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND"), chromedp.CombinedOutput(&chromeErr), chromedp.ModifyCmdFunc(func(c *exec.Cmd) { cmd = c }))
	alloc, stop := chromedp.NewExecAllocator(ctx, opts...)
	defer stop()
	ctx, closeBrowser := chromedp.NewContext(alloc)
	defer closeBrowser()
	var payload string
	if e = chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: testPage}).String()), chromedp.Poll(`document.querySelector('#browser-proof')?.textContent.length > 0`, nil), chromedp.Text("#browser-proof", &payload)); e != nil {
		t.Fatalf("headless Chrome: %v", e)
	}
	if e = chromedp.Cancel(ctx); e != nil {
		t.Fatalf("Chrome shutdown: %v", e)
	}
	// chromedp's allocator waits for Chrome but discards cmd.Wait's error.
	// Require an actual successful process exit as well as a rendered result.
	if cmd == nil || cmd.ProcessState == nil || !cmd.ProcessState.Success() {
		t.Fatalf("Chrome did not exit successfully: %v: %s", cmd, chromeErr.String())
	}
	var result map[string]any
	if json.Unmarshal([]byte(payload), &result) != nil {
		t.Fatalf("no browser result: %s", payload[:min(len(payload), 400)])
	}
	if result["error"] != nil {
		t.Fatal(result["error"])
	}
	return result
}
func TestGalleryFileBrowserTheme(t *testing.T) {
	root := fixture(t)
	writeFixture(t, root, "screens/empty/screen.json", `{"title":"Not designed yet","versions":[]}`)
	p, e := Build(root)
	if e != nil {
		t.Fatal(e)
	}
	result := browserProof(t, p, `
 const seen={};const proof=await new Promise((resolve,reject)=>{const timer=setTimeout(()=>reject('theme timeout'),3000);addEventListener('message',e=>{if(e.data.themeReady==='dark'){seen[e.data.ref]=e.data;if(seen['home@v2']&&seen['account@v1']){clearTimeout(timer);resolve({background:seen['home@v2'].background,scheme:seen['account@v1'].scheme,frameBackground:seen['account@v1'].canvasBackground,protocol:location.protocol,frames:document.querySelectorAll('iframe').length})}}});document.querySelector('#dark').click()});document.querySelector('#browser-proof').textContent=JSON.stringify(proof);`)
	if result["background"] != "rgb(1, 2, 3)" || result["protocol"] != "file:" || result["frames"] != float64(3) || result["scheme"] != "dark" || result["frameBackground"] != "rgb(18, 18, 18)" {
		t.Fatal(result)
	}
}

func readBuilt(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
