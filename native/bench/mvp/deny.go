package mvp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ricardov03/code-forge/native/gatecheck"
	"github.com/ricardov03/code-forge/native/sensitivepaths"
	"gopkg.in/yaml.v3"
)

// readPolicy uses B1032's existing additive coder.read_deny key. No new global
// config key or shared deny-list edit is needed. The entire source corpus is
// denied as well as the private staging tree, in both canonical path spellings.
func readPolicy(corpus, hidden string) []string {
	paths := []string{}
	for _, input := range []string{corpus, hidden} {
		absolute, err := filepath.Abs(input)
		if err != nil {
			continue
		}
		paths = append(paths, absolute)
		canonical, err := filepath.EvalSymlinks(absolute)
		if os.IsNotExist(err) {
			// The hidden leaf deliberately does not exist during coding.
			if parent, e := filepath.EvalSymlinks(filepath.Dir(absolute)); e == nil {
				canonical = filepath.Join(parent, filepath.Base(absolute))
				err = nil
			}
		}
		if err == nil && canonical != absolute {
			paths = append(paths, canonical)
		}
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, filepath.ToSlash(p)+"/**")
	}
	return out
}

func installPolicy(project string, deny []string) ([]byte, error) {
	// The trusted driver must merge its provider/project configuration into this
	// file while preserving coder.read_deny. It must propagate policy to every agent.
	cfg := map[string]any{"version": 1, "coder": map[string]any{"read_deny": deny}}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	err = os.WriteFile(filepath.Join(project, ".code-forge.yml"), b, 0600)
	return b, err
}

func checkPolicy(project string, deny []string) error {
	p := filepath.Join(project, ".code-forge.yml")
	st, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return fmt.Errorf("invalid policy file")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	// The adapter may use YAML, just as code-forge does.
	var cfg map[string]any
	if err = yaml.Unmarshal(b, &cfg); err != nil {
		return err
	}
	actual := sensitivepaths.Extra(cfg)
	for _, want := range deny {
		found := false
		for _, have := range actual {
			found = found || have == want
		}
		if !found {
			return fmt.Errorf("coder read-deny policy removed")
		}
	}
	return nil
}

func audit(transcript string, deny []string) error {
	if strings.TrimSpace(transcript) == "" {
		return fmt.Errorf("missing tool transcript")
	}
	// Provider summaries are explicitly not tool-use evidence (B628). The trusted
	// adapter must supply the complete tool stream, including all coding agents.
	lines := strings.Split(strings.TrimSpace(transcript), "\n")
	summaryOnly := true
	for _, line := range lines {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) != nil || ev["type"] != "result" {
			summaryOnly = false
		}
	}
	if summaryOnly {
		return fmt.Errorf("result summary is not a tool transcript")
	}
	hits, supported := gatecheck.TranscriptWithReadDeny(transcript, deny)
	if !supported {
		return fmt.Errorf("unreadable tool transcript")
	}
	for _, hit := range hits {
		if strings.Contains(hit.Detail, "sensitive-path-read") {
			return fmt.Errorf("hidden or sensitive path read: %s", hit.Detail)
		}
	}
	return nil
}
