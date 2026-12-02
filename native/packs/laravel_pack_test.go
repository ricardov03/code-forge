package packs

import (
	"reflect"
	"strings"
	"testing"
)

func TestB833LaravelSelection(t *testing.T) {
	p, err := Load("laravel")
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Select(Flags{"inertia": true, "vue": true, "money": true, "multi_tenant": true, "mobile": true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"laravel/boost", "spatie/laravel-data", "spatie/laravel-typescript-transformer", "pestphp/pest", "laravel/pint", "larastan/larastan", "lorisleiva/laravel-actions", "laravel/wayfinder", "brick/money", "tenant-context", "production-test-db", "laravel/sanctum", "primevue", "@primeuix/themes"}
	var got []string
	for _, e := range s.Packages {
		got = append(got, e.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("packages %v, want %v", got, want)
	}
	names, err := List()
	if err != nil || !reflect.DeepEqual(names, []string{"laravel"}) {
		t.Fatalf("embedded stacks %v: %v", names, err)
	}
	for _, e := range s.Packages {
		for _, f := range append(append([]string{}, e.Rules...), e.Templates...) {
			if _, err = p.ReadAsset(f); err != nil {
				t.Fatalf("%s asset %s: %v", e.Name, f, err)
			}
		}
	}
}
func TestB833NoMoneyAndMachineCategories(t *testing.T) {
	p, err := Load("laravel")
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Select(Flags{"multi_tenant": true, "mobile": true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range s.Packages {
		if e.Name == "brick/money" {
			t.Fatal("money selected without flag")
		}
	}
	for _, c := range s.Checks {
		if c.Category == "money" {
			t.Fatalf("money check selected: %s", c.ID)
		}
	}
	s, err = p.Select(Flags{"money": true, "multi_tenant": true, "api": true, "audit": true, "search": true, "vue": true})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range p.Packages {
		for _, c := range entry.Checks {
			if (c.Category == "auth" || c.Category == "money" || c.Category == "tenant" || c.Category == "migrations") && !c.Machine {
				t.Fatalf("entry %s check %s is not machine checked", entry.Name, c.ID)
			}
		}
	}
	categories := map[string]int{}
	for _, c := range s.Checks {
		categories[c.Category]++
		if (c.Category == "auth" || c.Category == "money" || c.Category == "tenant" || c.Category == "migrations") && !c.Machine {
			t.Fatalf("%s is not machine checked", c.ID)
		}
	}
	for _, cat := range []string{"auth", "money", "tenant", "migrations"} {
		if categories[cat] == 0 {
			t.Errorf("missing %s check", cat)
		}
	}
	var audit, search, soft bool
	for _, e := range s.Packages {
		audit = audit || e.Name == "spatie/laravel-activitylog"
		search = search || e.Name == "laravel/scout"
	}
	for _, c := range s.Checks {
		soft = soft || !c.Machine
	}
	if !audit || !search || !soft {
		t.Fatalf("audit %t search %t soft %t", audit, search, soft)
	}
	// Money and date rules stay short enough for coder context.
	for _, r := range s.Rules {
		b, err := p.ReadAsset(r)
		if err != nil {
			t.Fatal(err)
		}
		if len(strings.Split(strings.TrimSpace(string(b)), "\n")) >= 40 {
			t.Fatalf("rule too long: %s", r)
		}
	}
}
