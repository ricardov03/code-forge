package gallery

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBrowserExitDecision(t *testing.T) {
	const watchdog = "Teardown watchdog expired; recording dump and terminating."
	good, bad := &browserExitState{success: true}, &browserExitState{}
	for _, tc := range []struct {
		name          string
		state         *browserExitState
		output        string
		resultPresent bool
		cancelErr     error
		wantPass      bool
		wantNote      bool
	}{
		{"watchdog after result", bad, watchdog, true, nil, true, true},
		{"crash", bad, "Chrome crashed: segmentation fault", true, nil, false, false},
		{"crash and watchdog", bad, "Received signal 11\n" + watchdog, true, nil, false, false},
		{"other exit", bad, "Chrome exited with status 1", true, nil, false, false},
		{"missing state", nil, watchdog, true, nil, false, false},
		{"success", good, "", true, nil, true, false},
		{"missing watchdog result", bad, watchdog, false, nil, false, false},
		{"missing successful result", good, "", false, nil, false, false},
		{"cancel failed", bad, watchdog, true, errors.New("browser disconnected"), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			note, err := browserExitDecision(tc.state, tc.output, tc.resultPresent, tc.cancelErr)
			if (err == nil) != tc.wantPass || (note != "") != tc.wantNote {
				t.Fatalf("exit decision: note=%q err=%v; want pass=%v note=%v", note, err, tc.wantPass, tc.wantNote)
			}
		})
	}
}

// Exercise the existing browser helper, so fixture proof can restore its base
// implementation without depending on the new exit-decision symbols.
func TestGalleryProofTeardownWatchdog(t *testing.T) {
	watchdogChrome(t)
	p := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(p, []byte("<!doctype html><body>Rendered</body>"), 0644); err != nil {
		t.Fatal(err)
	}
	result := browserProof(t, p, `document.querySelector('#browser-proof').textContent=JSON.stringify({rendered:document.body.textContent.includes('Rendered')})`)
	if result["rendered"] != true {
		t.Fatalf("rendered page result = %v, want rendered=true", result)
	}
}

func watchdogChrome(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("watchdog wrapper requires a POSIX shell")
	}
	chrome := ""
	for _, candidate := range []string{os.Getenv("CHROME_BIN"), "google-chrome", "chromium", "chromium-browser", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if path, err := exec.LookPath(candidate); err == nil {
			chrome = path
			break
		}
	}
	if chrome == "" {
		if os.Getenv("GALLERY_REQUIRE_CHROME") == "1" {
			t.Fatal("Chrome required for teardown watchdog regression")
		}
		t.Skip("Chrome binary unavailable: teardown watchdog regression skipped")
	}
	t.Setenv("B1172_REAL_CHROME", chrome)
	wrapper := filepath.Join(t.TempDir(), "b1172-chrome")
	// Preserve real crashes; inject only the post-shutdown diagnostic and exit.
	script := "#!/bin/sh\n\"$B1172_REAL_CHROME\" \"$@\"\nstatus=$?\nif [ \"$status\" -ne 0 ]; then exit \"$status\"; fi\nprintf '%s\\n' 'Teardown watchdog expired; recording dump and terminating.' >&2\nexit 1\n"
	if err := os.WriteFile(wrapper, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHROME_BIN", wrapper)
}
