package gatecheck

import (
	"math"
	"regexp"
	"time"
)

// ChildFaultLimit is how many starts of the command one test run gets with the
// fault (B1391). Every later start is normal, so the fault is limited in time.
const ChildFaultLimit = 40

var childFaultRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*=(fail|[0-9.]+m?s)$`)

// ChildFault says whether value is a fault a flake proof can have:
// `<command>=fail`, or `<command>=<delay>` from 100ms to 5s.
func ChildFault(value string) bool {
	m := childFaultRe.FindStringSubmatch(value)
	if m == nil || m[1] == "fail" {
		return m != nil
	}
	delay, err := time.ParseDuration(m[1])
	return err == nil && delay >= 100*time.Millisecond && delay <= 5*time.Second
}

// childFaultRow is true for a flake row without a fault, and for a row whose
// fault met at least one start in each counted run of both sides.
func childFaultRow(r Row) bool {
	fault, red, green := r["child_fault"], r["fault_starts_red"], r["fault_starts_green"]
	if fault == nil && red == nil && green == nil {
		return true
	}
	text, ok := fault.(string)
	for _, v := range []any{red, green} {
		n, isNumber := v.(float64)
		ok = ok && isNumber && n >= 1 && n <= ChildFaultLimit && math.Trunc(n) == n
	}
	return ok && ChildFault(text)
}
