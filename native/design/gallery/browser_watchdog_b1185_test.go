package gallery

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestB1185WatchdogLauncher(t *testing.T) {
	chrome := os.Getenv("CHROME_BIN")
	watchdogChrome(t)
	if got := os.Getenv("CHROME_BIN"); got != chrome {
		t.Fatalf("watchdog fixture replaced Chrome launcher: got %q, want %q", got, chrome)
	}
	// Replay Linux's harmless headless startup diagnostics on every platform.
	const dbus = "ERROR:dbus/bus.cc:405 Failed to connect to the bus"
	for _, tc := range []struct {
		name    string
		state   *browserExitState
		output  string
		result  bool
		cancel  error
		wantErr string
	}{
		{"rendered and closed", &browserExitState{success: true}, dbus, true, nil, ""},
		{"nonzero Chrome exit", &browserExitState{}, dbus, true, nil, "Chrome did not exit successfully"},
		{"crash", &browserExitState{}, "Received signal 11", true, nil, "Chrome did not exit successfully"},
		{"crash alongside injected watchdog", &browserExitState{success: true}, dbus + "\nReceived signal 11", true, nil, "Chrome crashed before shutdown completed"},
		{"missing result", &browserExitState{success: true}, dbus, false, nil, "no browser result"},
		{"failed cancellation", &browserExitState{success: true}, dbus, true, errors.New("disconnected"), "Chrome shutdown"},
		{"missing process", nil, dbus, true, nil, "Chrome exit state unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			note, err := browserExitDecision(tc.state, tc.output, tc.result, tc.cancel)
			if tc.wantErr == "" {
				if err != nil || note != "Chrome teardown watchdog after successful browser proof and cancellation" {
					t.Fatalf("successful Linux-style shutdown must exercise watchdog decision: note=%q err=%v", note, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) || note != "" {
				t.Fatalf("underlying failure must survive watchdog fixture: note=%q err=%v, want %q", note, err, tc.wantErr)
			}
		})
	}
}
