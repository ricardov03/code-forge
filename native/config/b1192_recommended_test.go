package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// B1192: examples/recommended.yml is the shipped recommended config. It must
// load and validate as a project config as written and with every opt-in line
// turned on, list every key the schema gained since 0.26.0 (baseline in
// testdata/b1192), and show each active key at its schema default.

const b1192SamplePath = "../../examples/recommended.yml"

// b1192OptIn turns a commented-out setting line ("# key: value") back on.
var b1192OptIn = regexp.MustCompile(`(?m)^(\s*)# ([a-z_][a-z0-9_]*:( .*)?)$`)

func b1192Load(t *testing.T, text string) map[string]any {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, Filename), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadValidated(dir, "1.0.0")
	if err != nil {
		t.Fatalf("recommended sample must load and validate, got %v", err)
	}
	return cfg
}

func b1192Sample(t *testing.T) (string, string) {
	t.Helper()
	raw, err := os.ReadFile(b1192SamplePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	optIn := b1192OptIn.ReplaceAllString(text, "$1$2")
	if optIn == text {
		t.Fatal("the sample shows no opt-in setting")
	}
	return text, optIn
}

// b1192SchemaKeys walks the project schema's properties: dotted path -> node.
func b1192SchemaKeys(t *testing.T) map[string]map[string]any {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal([]byte(schemaJSON), &root); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	var walk func(node map[string]any, prefix string)
	walk = func(node map[string]any, prefix string) {
		props, _ := node["properties"].(map[string]any)
		for key, child := range props {
			c, _ := child.(map[string]any)
			out[prefix+key] = c
			walk(c, prefix+key+".")
		}
	}
	walk(root, "")
	return out
}

func b1192Lookup(cfg map[string]any, path string) (any, bool) {
	var cur any = cfg
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func b1192NewKeys(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("testdata/b1192/schema-keys-0.26.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	old := map[string]bool{}
	for _, line := range strings.Fields(string(raw)) {
		old[line] = true
	}
	var added []string
	for key := range b1192SchemaKeys(t) {
		if !old[key] {
			added = append(added, key)
		}
	}
	sort.Strings(added)
	if len(added) == 0 {
		t.Fatal("no schema key is newer than the 0.26.0 baseline")
	}
	return added
}

func b1192JSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var back any
	_ = json.Unmarshal(b, &back)
	b, _ = json.Marshal(back)
	return string(b)
}

func TestB1192RecommendedSampleValidates(t *testing.T) {
	text, optIn := b1192Sample(t)
	b1192Load(t, text)
	b1192Load(t, optIn)
}

func TestB1192RecommendedSampleListsEveryNewKey(t *testing.T) {
	_, optIn := b1192Sample(t)
	cfg := b1192Load(t, optIn)
	for _, key := range b1192NewKeys(t) {
		if _, ok := b1192Lookup(cfg, key); !ok {
			t.Errorf("examples/recommended.yml does not show %s (added since 0.26.0)", key)
		}
	}
}

func TestB1192RecommendedSampleUsesDefaults(t *testing.T) {
	text, _ := b1192Sample(t)
	cfg := b1192Load(t, text)
	schema := b1192SchemaKeys(t)
	checked := 0
	for _, key := range b1192NewKeys(t) {
		def, has := schema[key]["default"]
		got, present := b1192Lookup(cfg, key)
		if !has || !present {
			continue
		}
		checked++
		if !reflect.DeepEqual(b1192JSON(t, got), b1192JSON(t, def)) {
			t.Errorf("%s: sample shows %s, schema default is %s", key, b1192JSON(t, got), b1192JSON(t, def))
		}
	}
	if checked == 0 {
		t.Fatal("no active key with a schema default was checked")
	}
}
