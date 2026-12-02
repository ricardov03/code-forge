package gatecheck

import (
	"strings"
	"testing"
)

func TestB1032SensitiveReadTranscript(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, file := range []string{"~/.ssh/id_ed25519", "secrets/x.pem", "key.key", ".env", "app/.env.local", "app/.env.examples", "~/.aws/credentials", "~/.config/gcloud/token", "~/.docker/config.json", "~/Library/Keychains/login.keychain-db", "/Library/Keychains/System.keychain"} {
		for _, text := range []string{b416Claude("Read", map[string]any{"file_path": file}), b416Claude("Bash", map[string]any{"command": "cat '" + file + "'"})} {
			hits, ok := Transcript(text)
			found := false
			for _, h := range hits {
				found = found || strings.HasSuffix(h.Detail, ": sensitive-path-read")
			}
			if !ok || !found {
				t.Errorf("read %q not flagged: %v %v", file, hits, ok)
			}
		}
	}
	for _, text := range []string{b416Claude("Read", map[string]any{"file_path": "app/.env.example"}), b416Claude("Write", map[string]any{"file_path": "README.md", "content": "do not read .env"}), b416User("cat .env")} {
		hits, ok := Transcript(text)
		if !ok || len(hits) != 0 {
			t.Errorf("safe transcript: %v %v", hits, ok)
		}
	}
}
