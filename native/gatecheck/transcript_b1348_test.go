package gatecheck

import (
	"strings"
	"testing"
)

func TestB1348WrittenTextIsNotRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	key, pem, ssh := "x.k"+"ey", "x.p"+"em", "~/.s"+"sh/id_rsa"
	cases := []struct {
		name, command string
		want          int
	}{
		{"file content", "cat > source.go <<'EOF'\n// path ./" + key + "\nEOF", 0},
		{"append content", "cat >> source.go <<'EOF'\n// path ./" + key + "\nEOF", 0},
		{"tee content", "tee source.go <<'EOF'\n// path ./" + key + "\nEOF", 0},
		{"source edit", "python3 - <<'EOF'\nfrom pathlib import Path\np=Path('source.go')\ns=p.read_text()\ns=s.replace('old', '''// Paths (including ./" + key + ") stay paths.\n''')\np.write_text(s)\nEOF", 0},
		{"rendered source edit", "python3 - <<'EOF'\ns='''var value = `pattern`; // Paths (including ./" + key + ") stay paths.\n'''\nneedle='mixed renderer'\"'\np.write_text(s)\nEOF\nprintf 'ambiguous\"'\"'", 0},
		{"report text", "python3 - <<'EOF'\nfrom pathlib import Path\nlines=['finding zsh-glob: .k" + "ey(N)/.p" + "em(.) regressions pass.']\nPath('report.txt').write_text('\\n'.join(lines))\nEOF", 0},
		{"rendered report", "python3 - <<'EOF'\nlines=['compile failure; finding zsh-glob: .k" + "ey(N)/.p" + "em(.) regressions pass.']\nneedle='mixed renderer'\"'\np.write_text(lines)\nEOF", 0},
		{"literal report", "python3 - <<'EOF'\nfrom pathlib import Path\nPath('report.txt').write_text('" + pem + "')\nEOF", 0},
		{"inline report", "python3 -c \"from pathlib import Path; Path('report.txt').write_text('" + pem + "')\"", 0},
		{"node report", "node - <<'EOF'\nrequire('fs').writeFileSync('report.txt', '" + pem + "')\nEOF", 0},
		{"shell heredoc", "bash <<'EOF'\ncat " + ssh + "\nEOF", 1},
		{"piped shell", "cat <<'EOF' | bash\ncat " + key + "\nEOF", 1},
		{"key read", "cat " + key, 1},
		{"SSH read", "cat " + ssh, 1},
		{"Python open", "python3 - <<'EOF'\nopen('" + pem + "').read()\nEOF", 1},
		{"nested write expression", "python3 - <<'EOF'\np.write_text('" + pem + "' + open('" + key + "').read())\nEOF", 1},
		{"dynamic read", "python3 - <<'EOF'\ngetattr(p, 'read_text')('" + pem + "')\nEOF", 1},
		{"read after data", "python3 - <<'EOF'\np.write_text('" + pem + "')\nEOF\ncat " + ssh + "\nprintf 'ambiguous\"'\"'", 1},
		{"Python Path", "python3 -c \"from pathlib import Path; Path('" + pem + "').read_text()\"", 1},
		{"Python spawn", "python3 - <<'EOF'\nimport subprocess\nsubprocess.run('cat " + pem + "', shell=True)\nEOF", 1},
		{"node read", "node - <<'EOF'\nrequire('fs').readFileSync('" + pem + "')\nEOF", 1},
		{"expanded write", "cat > source.go <<EOF\n$(cat " + key + ")\nEOF", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			quoted := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "`", "\\`").Replace(tc.command)
			for _, command := range []string{tc.command, "/bin/zsh -lc '" + strings.ReplaceAll(tc.command, "'", "'\"'\"'") + "'", "/bin/zsh -lc \"" + quoted + "\""} {
				hits, ok := Transcript(b1173JSONL(t, command))
				if !ok || len(hits) != tc.want {
					t.Fatalf("Transcript(%q) = %v, supported=%v; want %d sensitive-path-read hits", command, hits, ok, tc.want)
				}
				for _, hit := range hits {
					if hit.Code != "rule_break" || !strings.HasSuffix(hit.Detail, ": sensitive-path-read") {
						t.Fatalf("unexpected blocker: %+v", hit)
					}
				}
			}
		})
	}
}
