package testslot

import (
	"math"
	"regexp"
	"strings"
	"time"
)

// StartMatch says how the recorded start of a process compares with the live
// process under the same pid (B1313).
type StartMatch int

const (
	StartUnknown StartMatch = iota // the recorded or the live start is not known
	StartOther                     // another process, or none: the pid was reused
	StartZone                      // the same start apart from a time zone: not proof
	StartSame                      // the same start
)

// Keeps is true when the record may belong to the live process. It may only
// keep something alive. A signal needs MaySignal.
func (m StartMatch) Keeps() bool { return m == StartZone || m == StartSame }

// startToken is what ProcessStart returns: no time zone, no child process.
// Both values are fixed for the life of a process (linux: clock ticks after
// boot; ps text there can move by a second when the clock is adjusted).
var startToken = regexp.MustCompile(`^(darwin:\d+\.\d{6}|linux:\d+)$`)

// JudgeStart is the one comparison of a recorded start with a live pid. token
// is the start_token of the record ("" in a record of an older version) and
// recorded its local `ps -o lstart=` text. live reads that text of the live
// pid now (nil when it cannot). A usable token decides alone. When a recorded
// token cannot be compared, the text can only keep the process alive.
func JudgeStart(pid int, token, recorded string, live func() *string) StartMatch {
	if token == "" && startToken.MatchString(recorded) {
		token, recorded = recorded, "" // the run lock records only the token
	}
	if pid > 0 && pid <= math.MaxInt32 && startToken.MatchString(token) {
		start, gone := ProcessStart(pid)
		switch {
		case gone:
			return StartOther
		case start == token:
			return StartSame
		case start != "" && strings.SplitN(start, ":", 2)[0] == strings.SplitN(token, ":", 2)[0]:
			return StartOther
		}
	}
	if strings.TrimSpace(recorded) == "" || recorded == "unknown" {
		return StartUnknown
	}
	text := live()
	if text == nil || strings.TrimSpace(*text) == "" {
		return StartUnknown
	}
	switch {
	case foldStart(*text) == foldStart(recorded):
		if token != "" {
			return StartZone
		}
		return StartSame
	case SameStartText(*text, recorded):
		return StartZone
	}
	return StartOther
}

// MaySignal is true only for an exact match. For a token the live text must
// agree too, apart from a time zone: linux ticks start again at each boot.
func MaySignal(pid int, token, recorded string, live func() *string) bool {
	if JudgeStart(pid, token, recorded, live) != StartSame {
		return false
	}
	if token == "" {
		return !startToken.MatchString(recorded) // a token with no text is not enough
	}
	text := live()
	return text != nil && SameStartText(*text, recorded)
}

// SameStartText compares two local start texts: equal, or a whole time zone
// offset apart (a multiple of 15 minutes, at most 26 hours). The text has no
// zone, so the second case is never proof that both name one process.
func SameStartText(a, b string) bool {
	a, b = foldStart(a), foldStart(b)
	if a == b {
		return a != ""
	}
	const layout = "Mon Jan 2 15:04:05 2006"
	x, errX := time.Parse(layout, a)
	y, errY := time.Parse(layout, b)
	if errX != nil || errY != nil {
		return false
	}
	apart := x.Sub(y).Abs()
	return apart <= 26*time.Hour && apart%(15*time.Minute) == 0
}

func foldStart(s string) string { return strings.Join(strings.Fields(s), " ") }
