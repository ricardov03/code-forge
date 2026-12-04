package gallery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/domstorage"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// reviewChromeShutdown bounds the graceful close. It must exceed Chrome's own
// teardown watchdog, so Chrome reports its exit instead of being killed.
const reviewChromeShutdown = 60 * time.Second

func reviewChrome(t *testing.T) (context.Context, func()) {
	t.Helper()
	chrome := ""
	for _, name := range []string{os.Getenv("CHROME_BIN"), "google-chrome", "chromium", "chromium-browser", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			chrome = p
			break
		}
	}
	if chrome == "" {
		if os.Getenv("GALLERY_REQUIRE_CHROME") == "1" {
			t.Fatal("Chrome required for gallery release proof")
		}
		t.Skip("Chrome binary unavailable: offline review UI checks skipped")
	}
	var chromeOutput bytes.Buffer
	var cmd *exec.Cmd
	resultPresent := false
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.UserDataDir(t.TempDir()), chromedp.NoSandbox, chromedp.Flag("disable-background-networking", true), chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"), chromedp.CombinedOutput(&chromeOutput), chromedp.ModifyCmdFunc(func(c *exec.Cmd) { cmd = c }))
	alloc, stop := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancel := chromedp.NewContext(alloc)
	browserCtx := ctx
	ctx, timeout := context.WithTimeout(ctx, 45*time.Second)
	t.Cleanup(timeout)
	t.Cleanup(func() {
		// Close gracefully and wait for Chrome before TempDir removes the
		// profile. Cancelling the allocator first can leave renderer writes
		// racing profile cleanup, even after the parent process exits.
		// B1203: under machine load Chrome's macOS teardown took 10.5 s and
		// then exited through its own teardown watchdog. A 10 s limit here
		// killed it first, which hid that tolerated note. Wait long enough
		// for Chrome to exit by itself, and name a kill by this limit.
		shutdown, done := context.WithTimeout(browserCtx, reviewChromeShutdown)
		err := chromedp.Cancel(shutdown)
		if err == nil && errors.Is(shutdown.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("Chrome still running %s after close; killed", reviewChromeShutdown)
		}
		done()
		cancel()
		stop()
		note, exitErr := browserExitDecision(browserProcessState(cmd), chromeOutput.String(), resultPresent && !t.Failed(), err)
		if exitErr != nil {
			t.Errorf("close review browser: %v", exitErr)
		} else if note != "" {
			t.Log(note)
		}
	})
	return ctx, func() { resultPresent = true }
}
func reviewEval(t *testing.T, ctx context.Context, script string) {
	t.Helper()
	var failure string
	err := chromedp.Run(ctx, chromedp.Evaluate(`(()=>{const $=s=>document.querySelector(s);const key=k=>document.body.dispatchEvent(new KeyboardEvent('keydown',{key:k,bubbles:true}));const check=(ok,msg)=>{if(!ok)throw Error(msg)};try{`+script+`;return ''}catch(e){return String(e)}})()`, &failure))
	if err != nil {
		t.Fatal(err)
	}
	if failure != "" {
		t.Fatal(failure)
	}
}
func TestGalleryReviewBrowser(t *testing.T) {
	root := fixture(t)
	// Run the shortcut probe inside the sandbox, whether Chrome puts the
	// preview in the page process or an out-of-process iframe target.
	preview := readBuilt(t, filepath.Join(root, "screens/home/v2.html"))
	writeFixture(t, root, "screens/home/v2.html", string(preview)+`<script>addEventListener('message',e=>{if(e.source!==parent||e.data!=='check-shortcuts')return;let ok=true;for(const opts of [{ctrlKey:true},{metaKey:true},{altKey:true},{repeat:true}]){const key=new KeyboardEvent('keydown',{key:'c',bubbles:true,cancelable:true,...opts});document.body.dispatchEvent(key);ok=ok&&!key.defaultPrevented}const key=new KeyboardEvent('keydown',{key:'d',bubbles:true,cancelable:true});document.body.dispatchEvent(key);parent.postMessage({shortcutProof:ok&&key.defaultPrevented},'*')});</script>`)
	// Latest versions, historical comments, signed approvals, stale and rejected states.
	writeFixture(t, root, "reviews/two.json", `{"items":[{"ref":"home@v2","verdict":"reject","comments":[{"id":"old","text":"Please simplify"}]}]}`)
	for _, id := range []string{"approved", "stale"} {
		writeFixture(t, root, "screens/"+id+"/screen.json", `{"title":"`+id+`","versions":[{"file":"v1.html","tradeoff":"Other"}]}`)
		writeFixture(t, root, "screens/"+id+"/v1.html", `<body>Other</body>`)
	}
	p, err := Build(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, rendered := reviewChrome(t)
	download := t.TempDir()
	done := make(chan struct{}, 1)
	chromedp.ListenBrowser(ctx, func(ev any) {
		if e, ok := ev.(*browser.EventDownloadProgress); ok && e.State == browser.DownloadProgressStateCompleted {
			select {
			case done <- struct{}{}:
			default:
			}
		}
	})
	if err = chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		return browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).WithDownloadPath(download).WithEventsEnabled(true).Do(cdp.WithExecutor(ctx, chromedp.FromContext(ctx).Browser))
	}), chromedp.Navigate((&url.URL{Scheme: "file", Path: p}).String()), chromedp.WaitReady(`html[data-review-state="restored"]`)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check(location.protocol==='file:','requires file URL');check($('#grid')&&$('#grid').children.length===5,'review grid must show latest screens and direction');check($('#scope').textContent==='0/2 approved','scope count');check($('#grid').textContent.includes('rejected')&&$('#grid').textContent.includes('commented')&&$('#grid').textContent.includes('new'),'status badges');$('#group').value='Core';$('#group').dispatchEvent(new Event('change'));check($('#grid').children.length===1,'group filter');$('#group').value='all';$('#status').value='rejected';$('#status').dispatchEvent(new Event('change'));check($('#grid').children.length===1,'status filter');$('#status').value='all';$('#status').dispatchEvent(new Event('change'));[...$('#grid').querySelectorAll('button')].find(b=>b.textContent==='Home').click();check($('#viewer-title').textContent.includes('home@v2'),'latest viewer');check($('#tradeoff').textContent==='Denser'&&$('#answers').textContent.includes('c1'),'tradeoff and answers');$('#versions button').click();check($('#viewer-title').textContent.includes('home@v1'),'version tab');check($('#comments').textContent.includes('Tighter'),'imported comments');window.key=k=>document.body.dispatchEvent(new KeyboardEvent('keydown',{key:k,bubbles:true}));for(const [k,w]of [['1','390px'],['2','768px'],['3','1440px'],['0','100%']]){key(k);check($('#viewer-frame iframe').style.width===w,'width '+k)};key('j');check(!$('#viewer-title').textContent.includes('home@'),'next');key('k');check($('#viewer-title').textContent.includes('home@v2'),'previous');key('a');check($('#verdict').textContent.includes('approve intent'),'approve intent');window.prompt=()=>'';key('r');check($('#verdict').textContent.includes('approve intent'),'reject requires reason');window.prompt=()=> 'Too dense';key('r');check($('#verdict').textContent.includes('Too dense'),'reject reason');let prompts=['Fix heading','header'];window.prompt=()=>prompts.shift();key('c');check($('#comments').textContent.includes('Fix heading')&&$('#comments').textContent.includes('header'),'comment and where');$('#who').value='Owner';$('#who').dispatchEvent(new Event('input'));$('#add-compare').click();$('#versions button').click();$('#add-compare').click();key('s');check($('#compare-frames').children.length===2,'compare versions');$('#sync').click();check($('#sync').checked,'optional synced scroll');key('?');check($('#help-dialog').open,'keyboard help');$('#help-dialog [data-close]').click();`)
	// A signed approval remains distinct from a draft approve intent.
	reviewEval(t, ctx, `$('#grid-button').click();check($('#scope').textContent==='0/2 approved','draft must not sign approval');Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>window.copied=text}});$('#copy').click();`)
	var exported string
	if err = chromedp.Run(ctx, chromedp.Poll(`typeof window.copied==='string'`, nil), chromedp.Evaluate(`window.copied`, &exported)); err != nil {
		t.Fatal(err)
	}
	var review struct {
		Kind    string    `json:"kind"`
		Version int       `json:"version"`
		Who     string    `json:"who"`
		Created time.Time `json:"created"`
		Items   []struct {
			Ref, File, Verdict, Reason string
			Comments                   []struct{ ID, Text, Where string }
		} `json:"items"`
	}
	if err = json.Unmarshal([]byte(exported), &review); err != nil || review.Kind != "code-forge.design-review" || review.Version != 1 || review.Who != "Owner" || review.Created.IsZero() || len(review.Items) != 1 {
		t.Fatalf("bad contract: %s (%v)", exported, err)
	}
	i := review.Items[0]
	if i.Ref != "home@v2" || i.File != "screens/home/v2.html" || i.Verdict != "reject" || i.Reason != "Too dense" || len(i.Comments) != 1 || i.Comments[0].ID == "" || i.Comments[0].Text != "Fix heading" || i.Comments[0].Where != "header" {
		t.Fatal(i)
	}
	reviewEval(t, ctx, `$('#download').click()`)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("review download did not complete", ctx.Err())
	}
	files, err := os.ReadDir(download)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	b, err := os.ReadFile(filepath.Join(download, files[0].Name()))
	if err != nil || string(b) != exported {
		t.Fatal("download differs from copy", err)
	}
	// Read the stored draft through CDP before destroying the document. Fast
	// file:// reloads otherwise race Chrome's storage handoff: diagnostics
	// observed a valid draft before unload, then null in the reloaded page.
	var storedDraft string
	if err = chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		items, e := domstorage.GetDOMStorageItems(&domstorage.StorageID{SecurityOrigin: "file://", IsLocalStorage: true}).Do(ctx)
		if e != nil {
			return e
		}
		key := "code-forge.design-review:" + (&url.URL{Path: p}).EscapedPath()
		for _, entry := range items {
			if len(entry) != 2 || entry[0] != key {
				continue
			}
			storedDraft = entry[1]
			var stored map[string]any
			if e = json.Unmarshal([]byte(entry[1]), &stored); e != nil {
				return e
			}
			stored["kind"], stored["version"] = review.Kind, review.Version
			var want map[string]any
			if e = json.Unmarshal([]byte(exported), &want); e != nil {
				return e
			}
			got, e := json.Marshal(stored)
			if e != nil {
				return e
			}
			w, e := json.Marshal(want)
			if e != nil {
				return e
			}
			if string(got) != string(w) {
				return fmt.Errorf("stored draft differs from exported review: %s", got)
			}
			return nil
		}
		return fmt.Errorf("review draft missing from browser storage")
	})); err != nil {
		t.Fatal(err)
	}
	// file:// storage may disappear across documents even after restoration
	// finishes. Keep the offline workflow above, but check restoration of its
	// exact saved draft on a stable origin, where storage has defined semantics.
	server := httptest.NewServer(http.FileServer(http.Dir(root)))
	t.Cleanup(server.Close)
	draftJSON, err := json.Marshal(storedDraft)
	if err != nil {
		t.Fatal(err)
	}
	// The grid exists in static HTML before the script restores the draft.
	// Wait for restoration and the first render, including after a reload.
	if err = chromedp.Run(ctx,
		chromedp.Navigate(server.URL+"/index.html"),
		chromedp.WaitReady(`html[data-review-state="restored"]`),
		chromedp.Evaluate(`localStorage.setItem('code-forge.design-review:'+location.pathname, `+string(draftJSON)+`)`, nil),
		chromedp.Reload(), chromedp.WaitReady(`html[data-review-state="restored"]`)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check($('#who').value==='Owner','reviewer restored: '+JSON.stringify({who:$('#who').value,ready:document.documentElement.dataset.reviewState,stored:localStorage.getItem('code-forge.design-review:'+location.pathname),path:location.pathname}));$('#viewer-button').click();check($('#viewer-title').textContent.includes('account@v1'),'viewer defaults first screen');[...document.querySelectorAll('#grid button')];$('#grid-button').click();[...$('#grid').querySelectorAll('button')].find(b=>b.textContent==='Home').click();check($('#verdict').textContent.includes('Too dense')&&$('#comments').textContent.includes('Fix heading'),'draft restored');`)

	reviewEval(t, ctx, `window.themes={};addEventListener('message',e=>{if(e.data.themeReady)window.themes[e.data.ref]=e.data});key('d');`)
	if err = chromedp.Run(ctx, chromedp.Poll(`window.themes['home@v2']?.background==='rgb(1, 2, 3)'`, nil)); err != nil {
		t.Fatal("dark preview", err)
	}

	reviewEval(t, ctx, `window.shortcutProof=null;addEventListener('message',e=>{if(e.source===$('#viewer-frame iframe').contentWindow&&typeof e.data.shortcutProof==='boolean')window.shortcutProof=e.data.shortcutProof});$('#viewer-frame iframe').contentWindow.postMessage('check-shortcuts','*')`)
	if err = chromedp.Run(ctx, chromedp.Poll(`window.shortcutProof!==null`, nil)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check(window.shortcutProof===true,'preview must preserve modified shortcuts and forward unmodified shortcuts')`)

	reviewEval(t, ctx, `$('#clear').click();$('#grid-button').click();$('#status').value='rejected';$('#status').dispatchEvent(new Event('change'));check($('#grid').children.length===1&&$('#grid').textContent.includes('Home'),'clearing draft preserves historical rejection');$('#status').value='all';$('#status').dispatchEvent(new Event('change'));`)

	reviewEval(t, ctx, `$('#grid-button').click();for(const c of [...$('#grid').querySelectorAll('input[type=checkbox]')].reverse()){if(!c.checked)c.click()}key('s');check($('#compare-frames').children.length===4,'compare caps at four');check($('#compare-frames').textContent.includes('direction:calm'),'direction compare');`)
	approvedRoot := fixture(t)
	content, err := os.ReadFile(filepath.Join(approvedRoot, "screens/home/v2.html"))
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, approvedRoot, "outcome.json", fmt.Sprintf(`{"status":"approved","files":[{"path":"screens/home/v2.html","sha256":"%x"}]}`, sha256.Sum256(content)))
	approvedPage, err := Build(approvedRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err = chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: approvedPage, Fragment: "screen=home&v=1&w=390&theme=dark"}).String()), chromedp.WaitReady(`html[data-review-state="restored"]`)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check($('#scope').textContent==='1/2 approved','signed scope');check($('#viewer-title').textContent.includes('home@v1')&&$('#viewer-frame iframe').style.width==='390px'&&$('#dark').getAttribute('aria-pressed')==='true','deep link');$('#grid-button').click();$('#status').value='approved';$('#status').dispatchEvent(new Event('change'));check($('#grid').children.length===1&&$('#grid').textContent.includes('approved'),'approved badge filter')`)
	writeFixture(t, approvedRoot, "screens/home/v2.html", "<body>Changed</body>")
	if _, err = Build(approvedRoot); err != nil {
		t.Fatal(err)
	}
	if err = chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: approvedPage}).String()), chromedp.WaitReady(`html[data-review-state="restored"]`)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check($('#scope').textContent==='0/2 approved','stale lock excluded');$('#status').value='stale';$('#status').dispatchEvent(new Event('change'));check($('#grid').children.length===1&&$('#grid').textContent.includes('stale'),'stale badge filter')`)
	if err = chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: p}).String())); err != nil {
		t.Fatal(err)
	}

	// A fresh page with unavailable storage must retain all review/export actions.
	if err = chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		_, e := page.AddScriptToEvaluateOnNewDocument(`Object.defineProperty(window,'localStorage',{get(){throw Error('blocked')}});Object.defineProperty(navigator,'clipboard',{value:{writeText:async()=>{throw Error('blocked')}}});`).Do(ctx)
		return e
	}), chromedp.Reload(), chromedp.WaitReady(`html[data-review-state="restored"]`)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check($('#grid')&&$('#grid').children.length===5,'grid works without storage');$('#viewer-button').click();$('#approve').click();$('#who').value='Offline';$('#copy').click();`)
	if err = chromedp.Run(ctx, chromedp.Poll(`document.querySelector('#export-dialog').open`, nil)); err != nil {
		t.Fatal(err)
	}
	reviewEval(t, ctx, `check(JSON.parse($('#export-text').value).items[0].verdict==='approve','clipboard fallback without storage')`)
	rendered()
}
