package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestB832ArchitectPacksRoutes(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	_, repo := smallProject(t, "version: 1\n")
	code, out, e := runCaptured(t, "architect", "packs", "list")
	if code != 0 || out != "laravel\n" || e != "" {
		t.Fatalf("list %d %s %s", code, out, e)
	}
	show := func(args ...string) string {
		t.Helper()
		code, out, e := runCaptured(t, append([]string{"architect", "packs", "show", "laravel", "--json"}, args...)...)
		if code != 0 {
			t.Fatalf("show %d %s %s", code, out, e)
		}
		return out
	}
	first := show()
	if first != show() {
		t.Fatal("JSON unstable")
	}
	var selection struct {
		Packages []struct{ Name string }
		Rules    []string
		Checks   []struct {
			ID, Category string
			Machine      bool
		}
	}
	if json.Unmarshal([]byte(first), &selection) != nil || len(selection.Packages) == 0 || len(selection.Rules) == 0 || len(selection.Checks) == 0 {
		t.Fatal(first)
	}
	for _, check := range selection.Checks {
		if check.Category == "" {
			t.Fatal("missing category")
		}
	}
	if !strings.Contains(first, `"machine": true`) || strings.Contains(first, `"name": "brick/money"`) {
		t.Fatal(first)
	}
	writeHomeFile(t, repo, "answers.yml", "backend: Laravel 12\nfrontend: Inertia + Vue\nui: {library: PrimeVue}\ndomain: {money: true, multi_tenant: true, mobile_api: true}\n")
	chosen := show("--answers", "answers.yml")
	for _, want := range []string{`"name": "brick/money"`, `"name": "laravel/sanctum"`, `"name": "laravel/wayfinder"`, `"category": "tenant"`} {
		if !strings.Contains(chosen, want) {
			t.Fatalf("missing %s: %s", want, chosen)
		}
	}
	code, out, e = runCaptured(t, "architect", "packs", "show", "absent", "--json")
	if code != 1 || !strings.Contains(e, "laravel") {
		t.Fatalf("unknown %d %s %s", code, out, e)
	}
}
