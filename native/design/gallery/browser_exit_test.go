package gallery

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

type browserExitState struct{ success bool }

func browserProcessState(cmd *exec.Cmd) *browserExitState {
	if cmd == nil || cmd.ProcessState == nil {
		return nil
	}
	return &browserExitState{success: cmd.ProcessState.Success()}
}

func TestReviewChromeTeardownWatchdog(t *testing.T) {
	if os.Getenv("B1172_REVIEW_CHILD") == "1" {
		var ctx context.Context
		var rendered func()
		// The base helper returned only a context. Both signatures must compile
		// so fixture RED measures the missing shutdown note, not a type error.
		switch open := any(reviewChrome).(type) {
		case func(*testing.T) context.Context:
			ctx = open(t)
		case func(*testing.T) (context.Context, func()):
			ctx, rendered = open(t)
		default:
			t.Fatal("unsupported review browser helper signature")
		}
		var result string
		if err := chromedp.Run(ctx, chromedp.Navigate("data:text/html,<body>Rendered</body>"), chromedp.Text("body", &result)); err != nil {
			t.Fatal(err)
		}
		if result != "Rendered" {
			t.Fatalf("review page result = %q, want Rendered", result)
		}
		if rendered != nil {
			rendered()
		}
		return
	}
	watchdogChrome(t)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run=^TestReviewChromeTeardownWatchdog$", "-test.v")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "CODE_FORGE_RUN_ID=") && !strings.HasPrefix(entry, "B1172_REVIEW_CHILD=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "B1172_REVIEW_CHILD=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("review browser watchdog proof: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "Chrome teardown watchdog after successful browser proof and cancellation") {
		t.Fatalf("review browser must log the tolerated teardown watchdog; output:\n%s", output)
	}
}

// browserExitDecision keeps the process check shared by both browser proofs.
func browserExitDecision(state *browserExitState, output string, resultPresent bool, cancelErr error) (string, error) {
	if !resultPresent {
		return "", fmt.Errorf("no browser result")
	}
	if cancelErr != nil {
		return "", fmt.Errorf("Chrome shutdown: %w", cancelErr)
	}
	if state == nil {
		return "", fmt.Errorf("Chrome exit state unavailable: %s", output)
	}
	if state.success {
		return "", nil
	}
	// Chrome can finish all page work and hit its macOS teardown watchdog.
	// Do not let that diagnostic hide a separate crash in the same output.
	if !strings.Contains(output, "Teardown watchdog expired") {
		return "", fmt.Errorf("Chrome did not exit successfully: %s", output)
	}
	for _, crash := range []string{"crash", "segmentation fault", "received signal", "fatal", "check failed", "illegal instruction", "abort"} {
		if strings.Contains(strings.ToLower(output), crash) {
			return "", fmt.Errorf("Chrome crashed before shutdown completed: %s", output)
		}
	}
	return "Chrome teardown watchdog after successful browser proof and cancellation", nil
}
