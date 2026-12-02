package packs

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

const fixture = `stack: test
packages:
  - name: base
    manager: none
    when: always
    install: echo base
    rules: [rules/base.md]
    checks: [{id: style, command: echo check, category: style, machine: true}]
    facts: base package
  - name: cash
    manager: composer
    when: money
    install: composer require brick/money
    facts: cash package
  - name: ui
    manager: npm
    when: inertia && vue
    install: npm install ui
    facts: ui package
`

func fixtureFS(data string) fstest.MapFS {
	return fstest.MapFS{"test/pack.yml": {Data: []byte(data)}, "test/rules/base.md": {Data: []byte("Use base.")}}
}
func TestB832Selection(t *testing.T) {
	p, err := LoadFS(fixtureFS(fixture), "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		flags Flags
		want  []string
	}{
		{nil, []string{"base"}}, {Flags{"money": true}, []string{"base", "cash"}},
		{Flags{"money": true, "inertia": true, "vue": true}, []string{"base", "cash", "ui"}},
		{Flags{"inertia": true}, []string{"base"}},
	} {
		s, err := p.Select(tc.flags)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range s.Packages {
			got = append(got, e.Name)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("packages %v, want %v", got, tc.want)
		}
		if !reflect.DeepEqual(s.Rules, []string{"rules/base.md"}) || len(s.Checks) != 1 || s.Checks[0].Category != "style" || !s.Checks[0].Machine {
			t.Fatalf("selection: %+v", s)
		}
	}
}
func TestB832Validation(t *testing.T) {
	for _, tc := range []struct{ old, new, field, entry string }{
		{"install: echo base", "install: ''", "install", "base"}, {"when: money", "when: unknown", "when", "cash"},
		{"command: echo check", "command: ''", "command", "base"}, {"category: style", "category: invalid", "category", "base"},
		{"rules/base.md", "../escape", "rules", "base"}, {"manager: none", "manager: pip", "manager", "base"},
		{"when: money", "when: money &&", "when", "cash"}, {"when: money", "when: money vue", "when", "cash"},
	} {
		_, err := LoadFS(fixtureFS(strings.Replace(fixture, tc.old, tc.new, 1)), "test")
		if err == nil || !strings.Contains(err.Error(), tc.field) || !strings.Contains(err.Error(), `entry "`+tc.entry+`"`) {
			t.Errorf("%s: %v", tc.field, err)
		}
	}
	_, err := LoadFS(fixtureFS(fixture), "../test")
	if err == nil {
		t.Fatal("accepted traversal stack")
	}
	p, err := LoadFS(fixtureFS(fixture), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Select(Flags{"typo": true}); err == nil {
		t.Fatal("accepted unknown answer flag")
	}
}
func TestB832DeterministicJSON(t *testing.T) {
	p, err := LoadFS(fixtureFS(fixture), "test")
	if err != nil {
		t.Fatal(err)
	}
	a, err := p.ShowJSON(Flags{"money": true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.ShowJSON(Flags{"money": true})
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatal("unstable JSON")
	}
	var s Selection
	if err = json.Unmarshal(a, &s); err != nil || len(s.Packages) != 2 || len(s.Rules) != 1 || len(s.Checks) != 1 || s.Checks[0].Category != "style" || !s.Checks[0].Machine || s.Packages[0].Name != "base" || s.Packages[1].Name != "cash" || s.Rules[0] != "rules/base.md" {
		t.Fatalf("JSON: %s (%v)", a, err)
	}
}
func TestB832ExpressionsAndAssets(t *testing.T) {
	data := strings.Replace(fixture, "when: money", "when: (money || mobile) && !api", 1)
	p, err := LoadFS(fixtureFS(data), "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Select(Flags{"mobile": true})
	if err != nil || len(s.Packages) != 2 {
		t.Fatalf("select %+v: %v", s, err)
	}
	b, err := p.ReadAsset("rules/base.md")
	if err != nil || string(b) != "Use base." {
		t.Fatalf("asset %q: %v", b, err)
	}
	if _, err = p.ReadAsset("../pack.yml"); err == nil {
		t.Fatal("asset traversal accepted")
	}
	if _, err = LoadFS(fstest.MapFS{"test/pack.yml": {Data: []byte(fixture)}}, "test"); err == nil {
		t.Fatal("missing rule accepted")
	}
}
