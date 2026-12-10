package testslot

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestB1109MemoryAdmission(t *testing.T) {
	for _, tc := range []struct {
		name, signal string
		wait         bool
	}{
		{"swap94", `{"SwapUsed":94,"SwapTotal":100}`, true},
		{"swap30", `{"SwapUsed":30,"SwapTotal":100}`, false},
		{"compressor26", `{"CompressorBytes":26,"TotalBytes":100}`, true},
		{"boundary", `{"SwapUsed":80,"SwapTotal":100,"CompressorBytes":25,"TotalBytes":100}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := idle
			if err := json.Unmarshal([]byte(tc.signal), &r); err != nil {
				t.Fatal(err)
			}
			q := testQueue(t, r)
			release, err := q.Acquire(context.Background(), Request{Kind: Names})
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			now := time.Now()
			holder := Ticket{ID: "holder", Kind: Names, AdmittedAt: &now}
			me := Ticket{ID: "second", Kind: Names}
			if got := q.decide(&me, []Ticket{holder}, []Ticket{me}, 0, &state{}); got == tc.wait {
				t.Fatalf("second compile admitted=%v, want wait=%v", got, tc.wait)
			}
			if tc.wait {
				ctx, cancel := context.WithCancel(context.Background())
				waited := make(chan struct{})
				done := make(chan error, 1)
				go func() {
					_, err := q.Acquire(ctx, Request{Kind: Names, OnWait: func(int, []Ticket) { close(waited) }})
					done <- err
				}()
				select {
				case <-waited:
					cancel()
					if err := <-done; err != context.Canceled {
						t.Fatal(err)
					}
				case err := <-done:
					cancel()
					t.Fatalf("second compile did not wait: %v", err)
				}
			}
		})
	}
	t.Run("idle", func(t *testing.T) { b1109IdleAcquire(t, false) })
	t.Run("darwin", func(t *testing.T) {
		word := func(n uint64) []byte { b := make([]byte, 8); binary.LittleEndian.PutUint64(b, n); return b }
		load := make([]byte, 24)
		binary.LittleEndian.PutUint32(load, 2)
		binary.LittleEndian.PutUint64(load[16:], 1)
		swap := make([]byte, 32)
		binary.LittleEndian.PutUint64(swap, 100)
		binary.LittleEndian.PutUint64(swap[16:], 94)
		values := map[string][]byte{"vm.loadavg": load, "hw.pagesize": word(16384), "hw.memsize": word(16 << 30), "vm.page_free_count": word(200000), "vm.swapusage": swap, "vm.compressor_bytes_used": word(5 << 30)}
		r := darwinResources(func(s string) []byte { return values[s] })
		if !r.Known || r.FreeBytes != 200000*16384 || !r.MemoryShort() {
			t.Fatalf("darwin pressure lost: %+v", r)
		}
	})
}

func TestB1109SpeedCheckIdleAcquire(t *testing.T) {
	if os.Getenv("CODE_FORGE_SPEED_CHECK") != "1" {
		t.Skip("idle-acquire timing requires a quiet machine; set CODE_FORGE_SPEED_CHECK=1")
	}
	b1109IdleAcquire(t, true)
}

func b1109IdleAcquire(t *testing.T, speed bool) {
	t.Helper()
	q := testQueue(t, idle)
	waits := 0
	before := time.Now()
	release, err := q.Acquire(context.Background(), Request{Kind: Names, OnWait: func(int, []Ticket) { waits++ }})
	elapsed := time.Since(before)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if waits != 0 {
		t.Fatalf("idle acquire waited %d times, want 0", waits)
	}
	t.Logf("idle acquire: %s; speed limit=20ms", elapsed)
	if speed && elapsed >= 20*time.Millisecond {
		t.Fatalf("idle acquire took %s, want <20ms", elapsed)
	}
}
