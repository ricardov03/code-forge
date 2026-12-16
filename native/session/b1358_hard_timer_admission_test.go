package session

import (
	"testing"

	"github.com/ricardov03/code-forge/native/testslot"
)

func TestB1358HardTimerIgnoresHostAdmission(t *testing.T) {
	// Occupy the default home's four review slots without touching host locks.
	home := t.TempDir()
	t.Setenv("HOME", home)
	for i := 0; i < 4; i++ {
		release, err := acquireReviewSlot(Opts{Role: "reviewer"}, Deps{Home: home}, "anthropic")
		if err != nil {
			t.Fatalf("occupy review slot %d: %v", i, err)
		}
		t.Cleanup(release)
	}
	before := coderResources
	t.Cleanup(func() { coderResources = before })
	calls := 0
	coderResources = func() testslot.Resources {
		calls++
		return testslot.Resources{Known: true, Cores: 8, FreeBytes: 8 << 30, SwapUsed: 94, SwapTotal: 100}
	}
	t.Run("hard-timer", TestB771HardTimerSeam)
	if calls != 0 {
		t.Fatalf("reviewer timer consulted host admission %d times, want 0", calls)
	}
}
