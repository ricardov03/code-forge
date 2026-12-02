package gates

import (
	"context"
	"fmt"
	"strings"

	"github.com/ricardov03/code-forge/native/ledger"
)

func ProtectedCategory(category string) bool {
	switch category {
	case "auth", "money", "tenant", "migrations":
		return true
	}
	return false
}
func IsHard(entry map[string]any) bool {
	category, _ := entry["category"].(string)
	return entry["hard"] == true || ProtectedCategory(category)
}
func HardNames(configured map[string]any) []string {
	names := []string{}
	items, _ := configured["custom"].([]any)
	for _, v := range items {
		m, _ := v.(map[string]any)
		if IsHard(m) {
			s, _ := m["name"].(string)
			names = append(names, s)
		}
	}
	return names
}
func HardWarnings(configured map[string]any) []string {
	out := []string{}
	items, _ := configured["custom"].([]any)
	for _, v := range items {
		m, _ := v.(map[string]any)
		category, _ := m["category"].(string)
		if ProtectedCategory(category) && m["hard"] != true {
			out = append(out, fmt.Sprintf("warning: %s is a hard gate because category %s is protected", m["name"], category))
		}
	}
	return out
}

// RunHard reuses the ordinary custom runner, ignores kinds and runs no fixed or
// soft gates. Close and review recheck current content rather than trust waivers.
func RunHard(ctx context.Context, root string, configured map[string]any) ([]any, error) {
	p := Plan{Commands: map[string]*Command{}}
	if err := ResolveCustomErr(&p, configured); err != nil {
		return nil, err
	}
	hard := []Custom{}
	for _, c := range p.Custom {
		if c.Hard {
			hard = append(hard, c)
		}
	}
	p.Custom = hard
	timeout := 300000.0
	if seconds, ok := configured["timeout_s"].(float64); ok && seconds >= 30 && seconds <= 7200 {
		timeout = seconds * 1000
	}
	results, ok, err := Run(ctx, p, root, "", timeout, Scope{})
	if err != nil {
		return results, err
	}
	if !ok {
		failed := []string{}
		for _, v := range results {
			r, _ := v.(ledger.Object)
			if r.Get("ok") != true {
				s, _ := r.Get("gate").(string)
				failed = append(failed, s)
			}
		}
		return results, fmt.Errorf("hard gate failed: %s", strings.Join(failed, ", "))
	}
	return results, nil
}
