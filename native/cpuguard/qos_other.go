//go:build !darwin && !linux

package cpuguard

func background() error { return nil }
