package main

import (
	"strings"
	"testing"
)

func TestB834InterviewPackFlags(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	// One fixture for every flag referenced by the embedded Laravel pack.
	for _, c := range []struct{ flag, answers, selected string }{
		{"inertia", "frontend: Inertia + React\n", "composer require laravel/wayfinder"},
		{"vue", "frontend: Vue\n", "npm install primevue"},
		{"money", "domain: {money: true}\n", "composer require brick/money"},
		{"multi_tenant", "domain: {multi_tenant: true}\n", "tenant-seam"},
		{"locks", "domain: {locks: true}\n", "production-db"},
		{"mobile", "domain: {mobile_api: true}\n", "php artisan install:api"},
		{"api", "domain: {mobile_api: true}\n", "php artisan install:api"},
		{"audit", "domain: {audit: true}\n", "composer require spatie/laravel-activitylog"},
		{"search", "domain: {search: true}\n", "composer require laravel/scout"},
	} {
		t.Run(c.flag, func(t *testing.T) {
			_, repo := smallProject(t, "version: 1\n")
			writeHomeFile(t, repo, "answers.yml", "backend: Laravel 12\n"+c.answers)
			code, out, e := runCaptured(t, "architect", "--answers", "answers.yml", "--json")
			if code != 0 {
				t.Fatalf("interview: %d %s %s", code, out, e)
			}
			code, out, e = runCaptured(t, "architect", "apply", "--dry-run", "--json")
			if code != 0 || !strings.Contains(out, c.selected) {
				t.Fatalf("%s selection: %d %s %s", c.flag, code, out, e)
			}
		})
	}
}
