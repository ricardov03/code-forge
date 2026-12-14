package main

import "testing"

func TestB1321RestoreTextIsNotPrintedTwice(t *testing.T) {
	f := b536Setup(t)
	code, out, errText := b536Approve(t, "review.max_rounds_per_file", "5", "2026-11-11T11:00:00.000Z")
	if code != 0 || out == "" || errText != "" {
		t.Fatalf("approve: code=%d out=%q err=%q", code, out, errText)
	}
	f.at("2026-11-11T11:00:00.000Z")
	code, _, errText = autopilotCall(t, "status", "--run", "r-fix")
	wantRestore := "autopilot: approval apr-0000aaa1 expired; the old value is back\n"
	if code != 0 || errText != wantRestore {
		t.Fatalf("restore: code=%d err=%q want %q", code, errText, wantRestore)
	}
	for _, flag := range []string{"--yes", "--yes=no"} {
		code, out, errText = autopilotCall(t, "approve", "--run", "r-fix", flag)
		if code != 2 || out != "" || errText != autopilotApproveNoYes+"\n" {
			t.Fatalf("following approve %s: code=%d out=%q err=%q want only %q", flag, code, out, errText, autopilotApproveNoYes+"\n")
		}
	}
	f.noHandover(t)
}
