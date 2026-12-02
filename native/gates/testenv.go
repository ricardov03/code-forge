package gates

import (
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/testenv"
)

// Only known Go test commands get a disposable HOME. Other runners may need
// HOME for their own configuration, credentials and build caches.
func goTestCommand(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	program := strings.TrimSuffix(filepath.Base(argv[0]), ".exe")
	if program == "cf-gotest" || program == "cf-redgreen" {
		return true
	}
	if program != "go" || len(argv) < 2 {
		return false
	}
	if !goRerunWrapper(argv) {
		return true
	}
	i := 1
	if argv[i] == "-C" {
		i += 2
	} else if strings.HasPrefix(argv[i], "-C=") {
		i++
	}
	if i >= len(argv) || argv[i] != "run" {
		return false
	}
	for _, arg := range argv[i+1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		name := filepath.Base(arg)
		return name == "cf-gotest" || name == "cf-redgreen"
	}
	return false
}

// CleanTestEnv shares the test-child isolation policy with maintainer tools.
func CleanTestEnv(env []string) ([]string, func(), error) { return testenv.New(env) }
