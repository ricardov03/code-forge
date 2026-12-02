package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ricardov03/code-forge/native/ledger"
)

func TestB1029CombinePackageCoverage(t *testing.T) {
	defer func() {
		if err := recover(); err != nil {
			t.Errorf("combine must report a selection error rather than panic (%v)", err)
		}
	}()
	f, _, _ := b1010bLane(t)
	b1010bWrite(t, filepath.Join(f.repo, "feature.go"), []byte("package fixture\n"))
	b1010Git(t, f.repo, "add", ".")
	b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: source")
	_, err := laneCombinedTests(f.repo, "r-combine", &laneVerifiedBlock{id: "B1", files: []string{"feature.go"}, entry: ledger.Object{{Key: "acceptance", Value: []any{ledger.Object{{Key: "tests", Value: []any{"TestLaneFeature"}}}}}}})
	if err == nil || !strings.Contains(err.Error(), "TestUnrelated") {
		t.Fatalf("combine omitted existing package regression: %v", err)
	}
}

func TestB1029CombineVocabulary(t *testing.T) {
	defer func() {
		if err := recover(); err != nil {
			t.Errorf("combine must report a selection error rather than panic (%v)", err)
		}
	}()
	f, _, _ := b1010bLane(t)
	dir := filepath.Join(f.repo, "cmd", "code-forge-native")
	if err := os.MkdirAll(filepath.Join(dir, "newverb"), 0700); err != nil {
		t.Fatal(err)
	}
	b1010bWrite(t, filepath.Join(dir, "vocabulary_test.go"), []byte("package main\nimport \"testing\"\nfunc TestHandoverCommandVocabulary(t *testing.T) {t.Fatal(\"vocabulary regression\")}\n"))
	b1010bWrite(t, filepath.Join(dir, "newverb", "verb.go"), []byte("package newverb\n"))
	b1010bWrite(t, filepath.Join(dir, "newverb", "verb_test.go"), []byte("package newverb\nimport \"testing\"\nfunc TestKnownVerb(t *testing.T) {}\n"))
	b1010bWrite(t, filepath.Join(f.repo, "feature.go"), []byte("package fixture\n"))
	b1010bWrite(t, filepath.Join(f.repo, "feature_test.go"), []byte("package fixture\nimport \"testing\"\nfunc TestLaneFeature(t *testing.T) {}\n"))
	b1010Git(t, f.repo, "add", ".")
	b1010Git(t, f.repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "B1: verb")
	_, err := laneCombinedTests(f.repo, "r-combine", &laneVerifiedBlock{id: "B1", files: []string{"feature.go", "cmd/code-forge-native/newverb/verb.go"}, entry: ledger.Object{{Key: "acceptance", Value: []any{ledger.Object{{Key: "tests", Value: []any{"TestLaneFeature", "TestKnownVerb"}}}}}}})
	if err == nil || !strings.Contains(err.Error(), "TestHandoverCommandVocabulary") {
		t.Fatalf("combine omitted vocabulary regression: %v", err)
	}
}
