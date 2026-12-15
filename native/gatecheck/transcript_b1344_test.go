package gatecheck

import (
	"strings"
	"testing"
)

func TestB1344GoCallIsNotKeyRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Trimmed B1335 item_21: retain its mixed quoting and f.key(t,b1235Run).
	customer := b466Codex(`{"type":"command_execution","command":"cat > native/cmd/code-forge-native/review_staged_b1335_test.go <<'\"'EOF'\npackage main\n\nimport (\n \\\"testing\\\"\n\n \\\"github.com/ricardov03/code-forge/native/sign\\\"\n)\n\nfunc TestB1335LegacyStaleApprovalDoesNotSkipHook(t *testing.T) {\n for _, mode := range []string{\\\"legacy\\\", \\\"no-block\\\", \\\"cache-legacy\\\", \\\"cache-normal\\\", \\\"open\\\", \\\"resolved\\\", \\\"none\\\", \\\"other-run\\\", \\\"other-block\\\", \\\"other-file\\\", \\\"other-round\\\", \\\"fresh-approval\\\"} {\n  t.Run(mode, func(t *testing.T) {\n   f := b1235Setup(t)\n   key := f.key(t,b1235Run)\nEOF'"}`)
	cases := []struct {
		name, text string
		extra      []string
		want       int
	}{
		{name: "customer", text: customer},
		{name: "plain call", text: "console.log(f.key(1))"},
		{name: "plain quoted call", text: "bash -lc \"node -e \\\"f.key(1)\\\"\""},
		{name: "plain shell read", text: "cat server.key(N)", want: 1},
		{name: "Go call", text: b1173JSONL(t, "go run <<'EOF'\nkey := f.key(t,b1235Run)\nEOF")},
		{name: "JS call", text: b1173JSONL(t, "node -e 'cfg.pem()'")},
		{name: "receiver forms", text: b1173JSONL(t, "node -e 'items[0].key(x); foo().key(x); x=f.key(1); f?.key(x); !f.key(x); xs.map(x=>x.key(1)); a[0].b.key(x); foo()?.key(x)'")},
	}
	for _, read := range []string{"echo \"$(cat server.key(N))\"", "echo \"`cat server.pem(.)`\"", "zsh -c 'cat server.key(N)'", "cat > source.go <<EOF\n$(cat server.key(N))\nEOF", "cat server.key(N)", "cat server.pem(.)", "cat id.key", "cat ~/x/signer.key", "cat ./certs/server.pem", "cat .env", "less ~/.ssh/id_ed25519", "cat f.key", "cat f.k'ey'", "cat 'f.key'()", "cat ./f.key()", "cat <<'EOF' | bash\ncat f.key\nEOF"} {
		cases = append(cases, struct {
			name, text string
			extra      []string
			want       int
		}{read, b1173JSONL(t, "node -e 'f.key()'; "+read), nil, 1})
	}
	cases = append(cases, struct {
		name, text string
		extra      []string
		want       int
	}{"project deny", b1173JSONL(t, "node -e 'f.key()'"), []string{"f.key"}, 1})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits, ok := TranscriptWithReadDeny(tc.text, tc.extra)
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
