package session

import (
	"context"
	"encoding/json"
	"github.com/ricardov03/code-forge/native/testslot"
	"testing"
)

func TestB1109CoderAdmission(t *testing.T) {
	var r testslot.Resources
	if err := json.Unmarshal([]byte(`{"Cores":8,"Known":true,"FreeBytes":8589934592,"SwapUsed":94,"SwapTotal":100}`), &r); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := coderMemoryWait(ctx, func() testslot.Resources { return r }); err != context.Canceled {
		t.Fatalf("coder started under pressure: %v", err)
	}
	healthy := r
	healthyJSON := []byte(`{"Cores":8,"Known":true,"FreeBytes":8589934592,"SwapUsed":30,"SwapTotal":100}`)
	if err := json.Unmarshal(healthyJSON, &healthy); err != nil {
		t.Fatal(err)
	}
	if err := coderMemoryWait(ctx, func() testslot.Resources { return healthy }); err != nil {
		t.Fatalf("healthy probe waited on canceled context: %v", err)
	}
	calls := 0
	if err := coderMemoryWait(context.Background(), func() testslot.Resources {
		calls++
		if calls == 1 {
			return r
		}
		return healthy
	}); err != nil || calls != 2 {
		t.Fatalf("pressure did not clear: calls=%d err=%v", calls, err)
	}
	if err := coderMemoryWait(context.Background(), func() testslot.Resources { return testslot.Resources{} }); err != nil {
		t.Fatalf("unknown probe blocked coder: %v", err)
	}
}
