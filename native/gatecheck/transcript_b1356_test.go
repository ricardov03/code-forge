package gatecheck

import (
	"strings"
	"testing"
)

func TestB1356WriteFileOperandStaysScanned(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	key := "x.k" + "ey"
	type testCase struct {
		name, language, script string
		extra                  []string
		want                   int
	}
	cases := []testCase{
		{name: "tar source", language: "python3", script: "tarfile.open(out, 'w').add('/tmp/" + key + "')", want: 1},
		{name: "copy source", language: "python3", script: "shutil.copy('/tmp/" + key + "', out)", want: 1},
		{name: "read after write", language: "python3", script: "f.write('report mentions ./" + key + " in prose'); open('/tmp/" + key + "').read()", want: 1},
		{name: "generic prose payload", language: "python3", script: "f.write('report mentions ./" + key + " in prose')"},
		{name: "project relative archive operand", language: "python3", script: "archive.write('private/data.txt')", extra: []string{"private/**"}, want: 1},
		{name: "multiline archive operand", language: "python3", script: "archive.write('''/tmp/line\n" + key + "''')", want: 1},
		{name: "multiline comment payload", language: "python3", script: "f.write('''/* see " + ".en" + "v */\nreport body''')"},
		{name: "project denied multiline payload", language: "python3", script: "f.write('''/private/report\nreport body''')", extra: []string{"/private/report\nreport body"}, want: 1},
		{name: "project denied escaped newline payload", language: "python3", script: `f.write('/private/report\nreport body')`, extra: []string{"/private/**"}, want: 1},
	}
	for _, prefix := range []string{"/", "~", "$", "."} {
		for _, newline := range []string{"\n", `\n`} {
			cases = append(cases, testCase{"multiline payload " + prefix + newline, "python3", "f.write('''" + prefix + "report" + newline + key + " in report''')", nil, 0})
		}
	}
	for _, operand := range []string{key, "/tmp/" + key, "~/.s" + "sh/id_rsa"} {
		for _, newline := range []string{"\n", `\n`} {
			for _, padding := range []string{"", " \t"} {
				cases = append(cases, testCase{"trimmed newline operand " + operand + newline + padding, "python3", "z.write('''" + padding + operand + newline + padding + "'''.strip())", nil, 1})
			}
		}
	}
	for _, operand := range []string{key, "/tmp/" + key, "./" + key, "~/.s" + "sh/id_rsa", "$HOME/.s" + "sh/id_rsa", "./private-input"} {
		cases = append(cases, testCase{"zip source " + operand, "python3", "zipfile.ZipFile(out, 'w').write ( '" + operand + "')", []string{"private-input"}, 1})
	}
	for _, method := range []string{"write_text", "write_bytes"} {
		cases = append(cases, testCase{method + " payload", "python3", "p." + method + "('/tmp/" + key + "')", nil, 0})
	}
	for _, method := range []string{"writeFile", "writeFileSync", "appendFile", "appendFileSync"} {
		for _, args := range []struct {
			name, text string
			want       int
		}{
			{"payload", "out, '/tmp/" + key + "'", 0},
			{"comma in output path", "'report,copy.txt', '/tmp/" + key + "'", 0},
			{"callback read", "out, data, async () => fs.readFileSync('/tmp/" + key + "')", 1},
			{"third operand", "out, data, '" + key + "'", 1},
		} {
			cases = append(cases, testCase{method + " " + args.name, "node", "fs." + method + "(" + args.text + ")", nil, args.want})
		}
	}
	for _, tc := range cases {
		for _, mode := range []string{"inline", "heredoc"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				flag := "-c"
				if tc.language == "node" {
					flag = "-e"
				}
				command := tc.language + " " + flag + " '" + strings.ReplaceAll(tc.script, "'", "'\"'\"'") + "'"
				if mode == "heredoc" {
					command = tc.language + " - <<'EOF'\n" + tc.script + "\nEOF"
				}
				hits, ok := TranscriptWithReadDeny(b1173JSONL(t, command), tc.extra)
				if !ok || len(hits) != tc.want {
					t.Fatalf("Transcript = %v, supported=%v; want %d sensitive-path-read hits", hits, ok, tc.want)
				}
				for _, hit := range hits {
					if hit.Code != "rule_break" || !strings.HasSuffix(hit.Detail, ": sensitive-path-read") {
						t.Fatalf("unexpected blocker: %+v", hit)
					}
				}
			})
		}
	}
}
