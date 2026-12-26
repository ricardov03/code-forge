package testslot

import (
	"encoding/binary"
	"encoding/json"
	"testing"
)

func TestB1399PressureLevelRead(t *testing.T) {
	word := func(size int, n uint32) []byte {
		b := make([]byte, size)
		binary.LittleEndian.PutUint32(b, n)
		return b
	}
	swap := make([]byte, 32)
	binary.LittleEndian.PutUint64(swap, 100)
	for _, tc := range []struct {
		name  string
		value []byte
		want  float64
	}{
		{"normal", word(4, 1), 1},
		{"warning", word(4, 2), 2},
		{"critical", word(4, 4), 4},
		{"missing", nil, 0},
		{"too short", []byte{1, 0}, 0},
		{"too long", word(8, 1), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, used := range []uint64{80, 94} {
				binary.LittleEndian.PutUint64(swap[16:], used)
				values := map[string][]byte{"vm.swapusage": swap, "kern.memorystatus_vm_pressure_level": tc.value}
				r := darwinResources(func(name string) []byte { return values[name] })
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]any
				if err := json.Unmarshal(data, &fields); err != nil {
					t.Fatal(err)
				}
				if fields["PressureLevel"] != tc.want {
					t.Errorf("swap %d%%: PressureLevel=%v, want %v", used, fields["PressureLevel"], tc.want)
				}
				// The level never changes the limits themselves.
				if got := r.MemoryShort(); got != (used > 80) {
					t.Errorf("swap %d%%: MemoryShort=%v", used, got)
				}
			}
		})
	}
}
