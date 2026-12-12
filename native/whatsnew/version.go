package whatsnew

import (
	"regexp"
	"strings"
)

// Numeric components stay as strings so arbitrarily large valid semvers do
// not overflow machine integers. Build metadata does not affect precedence.
type version struct {
	core [3]string
	pre  []string
}

var versionRE = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func parseVersion(text string) (version, bool) {
	match := versionRE.FindStringSubmatch(text)
	if match == nil {
		return version{}, false
	}
	v := version{core: [3]string{match[1], match[2], match[3]}}
	if match[4] != "" {
		v.pre = strings.Split(match[4], ".")
		for _, part := range v.pre {
			if numeric(part) && len(part) > 1 && part[0] == '0' {
				return version{}, false
			}
		}
	}
	return v, true
}

func numeric(text string) bool {
	for _, c := range text {
		if c < '0' || c > '9' {
			return false
		}
	}
	return text != ""
}

func compareNumber(a, b string) int {
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return strings.Compare(a, b)
}

func compareVersion(a, b version) int {
	for i := range a.core {
		if cmp := compareNumber(a.core[i], b.core[i]); cmp != 0 {
			return cmp
		}
	}
	if len(a.pre) == 0 && len(b.pre) > 0 {
		return 1
	}
	if len(b.pre) == 0 && len(a.pre) > 0 {
		return -1
	}
	for i := 0; i < min(len(a.pre), len(b.pre)); i++ {
		x, y := a.pre[i], b.pre[i]
		var cmp int
		switch {
		case numeric(x) && numeric(y):
			cmp = compareNumber(x, y)
		case numeric(x):
			cmp = -1
		case numeric(y):
			cmp = 1
		default:
			cmp = strings.Compare(x, y)
		}
		if cmp != 0 {
			return cmp
		}
	}
	if len(a.pre) < len(b.pre) {
		return -1
	}
	if len(a.pre) > len(b.pre) {
		return 1
	}
	return 0
}
