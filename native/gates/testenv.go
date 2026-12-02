package gates

import "github.com/ricardov03/code-forge/native/testenv"

// CleanTestEnv shares the test-child isolation policy with maintainer tools.
func CleanTestEnv(env []string) ([]string, func(), error) { return testenv.New(env) }
