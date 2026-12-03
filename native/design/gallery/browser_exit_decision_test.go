package gallery

import (
	"errors"
	"os"
	"path/filepath"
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
	if os.Getenv("B1185_GALLERY_CHILD") != "1" {
		watchdogChrome(t)
		watchdogBrowserChild(t, "B1185_GALLERY_CHILD", "TestGalleryProofTeardownWatchdog")
		return
	}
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
	// Keep the real Chrome launcher and its exit state. A shell interposed
	// here can exit unsuccessfully on Linux before emitting the diagnostic.
	// Inject at the observed-exit boundary instead, after validating shutdown.
	// An environment seam also reaches the isolated review-browser child.
	t.Setenv("GALLERY_TEST_TEARDOWN_WATCHDOG", "1")
}
