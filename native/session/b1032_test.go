package session

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestB1032ClaudeCoderReadDeny(t *testing.T) {
	t.Setenv("CODE_FORGE_RUN_ID", "")
	for _, extra := range []bool{false, true} {
		o, dir := testSetup(t)
		o.Role, o.Cwd = "coder", dir
		if extra {
			o.Cfg["coder"] = map[string]any{"read_deny": []any{"private/**"}}
		}
		bin, args := filepath.Join(dir, "claude"), filepath.Join(dir, "args")
		script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + args + "'\nprintf '%s\\n' '{\"result\":\"done\",\"is_error\":false}'\n"
		if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		res, err := Spawn(o, Deps{Stderr: &strings.Builder{}, Bins: map[string]string{"claude": bin}, Environ: []string{"PATH=/usr/bin:/bin"}})
		if err != nil || res.Get("status") != "ok" {
			t.Fatalf("spawn: %v %v", res, err)
		}
		data, err := os.ReadFile(args)
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range []string{"--disallowedTools", "Read(~/.ssh/**)", "Read(**/*.pem)", "Read(**/*.key)", "Read(**/.env)", "Read(~/.aws/**)", "Read(~/.config/gcloud/**)", "Read(~/.docker/config.json)", "Read(~/Library/Keychains/**)", "Read(//Library/Keychains/**)"} {
			if !strings.Contains(string(data), rule+"\n") {
				t.Errorf("missing deny %s in %s", rule, data)
			}
		}
		for _, name := range []string{".env", ".env.local", ".env.e", ".env.exampl", ".env.examples", ".env.example", ".env.example.local"} {
			denied := false
			for _, rule := range strings.Split(string(data), "\n") {
				if !strings.HasPrefix(rule, "Read(**/.env") {
					continue
				}
				pattern := strings.TrimSuffix(strings.TrimPrefix(rule, "Read(**/"), ")")
				match, err := path.Match(pattern, name)
				if err != nil {
					t.Fatal(err)
				}
				denied = denied || match
			}
			if denied != (name != ".env.example") {
				t.Errorf("rendered patterns deny %s = %v", name, denied)
			}
		}
		if strings.Contains(string(data), "Read(**/.env*)\n") {
			t.Error("blanket .env deny blocks .env.example")
		}
		if extra && !strings.Contains(string(data), "Read(private/**)\n") {
			t.Error("project read deny absent")
		}
	}
}
