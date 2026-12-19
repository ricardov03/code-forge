package review

import (
	"fmt"
	"strings"
	"testing"
)

const b1383Heading = "## php namespace and imports (read-only context, not changed code: never report findings on these lines)"

// b1383Packet builds a full-lens packet for file in a repo where before is
// committed and after is the working tree.
func b1383Packet(t *testing.T, before, after map[string]string, file string) (*FileDiff, *Packet) {
	t.Helper()
	useRepoLenses(t)
	repo := buildRepo(t, fixture{Commit: before, After: after})
	d, err := ReadFileDiff(repo, file, "")
	if err != nil {
		t.Fatalf("ReadFileDiff %s: %v", file, err)
	}
	p, err := AssemblePacket(d, "full", "", "", nil, "", "")
	if err != nil {
		t.Fatalf("AssemblePacket %s: %v", file, err)
	}
	if p.Status != "ok" {
		t.Fatalf("packet status %q, want ok", p.Status)
	}
	return d, p
}

// b1383Section is the PHP section's lines (heading excluded) of a packet,
// nil when the packet has no such section.
func b1383Section(text string) []string {
	at := strings.Index(text, b1383Heading+"\n")
	if at < 0 {
		return nil
	}
	rest := text[at+len(b1383Heading)+1:]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return strings.Split(rest, "\n")
}

func b1383Filler(from, count int) string {
	var b strings.Builder
	for i := from; i < from+count; i++ {
		fmt.Fprintf(&b, "    public function filler%d(): int\n    {\n        return %d;\n    }\n\n", i, i)
	}
	return b.String()
}

// TestB1383PHPPacketShowsNamespaceAndUses: the customer's sample. The use
// line of app/Settings/InvoiceKindSwitches.php sits far above the only hunk,
// and the packet still shows it, with every import form, in the read-only
// section outside the diff and its hunk list.
func TestB1383PHPPacketShowsNamespaceAndUses(t *testing.T) {
	settings := "<?php\n\nnamespace App\\Settings;\n\nclass InvoiceKindSwitches\n{\n    public bool $enabled = true;\n}\n"
	head := "<?php\n" + // 1
		"\n" + // 2
		"declare(strict_types=1);\n" + // 3
		"\n" + // 4
		"namespace App\\Invoicing\\Kinds;\n" + // 5
		"\n" + // 6
		"use App\\Settings\\InvoiceKindSwitches;\n" + // 7
		"use Illuminate\\Support\\Collection as Bag;\n" + // 8
		"use App\\Models\\{Invoice, Customer as Client};\n" + // 9
		"use App\\Enums\\{\n" + // 10
		"    Status,\n" + // 11
		"    Kind as InvoiceKind,\n" + // 12
		"};\n" + // 13
		"use function App\\Support\\money_format;\n" + // 14
		"use const App\\Support\\DEFAULT_CURRENCY;\n" + // 15
		"use App\\Contracts\\Kind, App\\Contracts\\Payable;\n" + // 16
		"\n" + // 17
		"final class SomeKind implements Kind, Payable\n" + // 18
		"{\n" // 19
	body := func(ret string) string {
		return head + b1383Filler(0, 100) +
			"    public function enabled(InvoiceKindSwitches $switches): bool\n    {\n        return " + ret + ";\n    }\n}\n"
	}
	file := "app/Invoicing/Kinds/SomeKind.php"
	before := map[string]string{"app/Settings/InvoiceKindSwitches.php": settings, file: body("$switches->enabled"),
		"composer.json":                `{"name": "acme/app", "autoload": {"psr-4": {"App\\": "app/"}, "files": ["app/helpers.php"]}, "autoload-dev": {"psr-4": {"Tests\\": ["tests/"]}}}`,
		"app/Contracts/Kind.php":       "<?php\nnamespace App\\Contracts;\ninterface Kind {}\n",
		"app/Models/Customer.php":      "<?php\nnamespace App\\Models;\nclass Customer {}\n",
		"app/Support/money_format.php": "<?php\n"}
	after := map[string]string{file: body("$switches->enabled && true")}
	d, p := b1383Packet(t, before, after, file)

	if len(d.Hunks) != 1 || d.Hunks[0].NewStart < 400 {
		t.Fatalf("fixture: want one hunk far below the imports, got %+v", d.Hunks)
	}
	want := []string{
		"### " + file,
		"5| namespace App\\Invoicing\\Kinds;",
		"7| use App\\Settings\\InvoiceKindSwitches;",
		"8| use Illuminate\\Support\\Collection as Bag;",
		"9| use App\\Models\\{Invoice, Customer as Client};",
		"10| use App\\Enums\\{",
		"11|     Status,",
		"12|     Kind as InvoiceKind,",
		"13| };",
		"14| use function App\\Support\\money_format;",
		"15| use const App\\Support\\DEFAULT_CURRENCY;",
		"16| use App\\Contracts\\Kind, App\\Contracts\\Payable;",
	}
	got := b1383Section(p.Text)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("php section: got %d lines\n%s\nwant %d lines\n%s", len(got), strings.Join(got, "\n"), len(want), strings.Join(want, "\n"))
	}
	if n := strings.Count(p.Text, b1383Heading); n != 1 {
		t.Errorf("php section heading appears %d times, want 1", n)
	}
	section := strings.Index(p.Text, b1383Heading)
	diff := strings.Index(p.Text, "\n## diff\n")
	if diff < 0 || section > diff {
		t.Fatalf("php section at %d must come before ## diff at %d", section, diff)
	}
	diffText := p.Text[diff:]
	if strings.Contains(diffText, "use App\\Settings\\InvoiceKindSwitches;") || strings.Contains(diffText, "namespace App\\Invoicing\\Kinds;") {
		t.Errorf("the unchanged namespace/use lines must not be inside the diff (reviewed hunks):\n%s", diffText)
	}
	if len(p.HunkHeaders) != 1 || p.HunkHeaders[0] != d.Hunks[0].Header {
		t.Errorf("reviewed hunk headers %q, want only %q", p.HunkHeaders, d.Hunks[0].Header)
	}
	if strings.Count(p.Text, "use App\\Settings\\InvoiceKindSwitches;") != 1 {
		t.Errorf("the customer's use line appears %d times, want once (in the php section)", strings.Count(p.Text, "use App\\Settings\\InvoiceKindSwitches;"))
	}

	// Step 2: composer.json psr-4 maps the imported classes to their tracked
	// files (use function and untracked classes give none).
	wantRelated := "## related files (not shown)\napp/Contracts/Kind.php\napp/Models/Customer.php\napp/Settings/InvoiceKindSwitches.php\n"
	if strings.Join(d.Related, ",") != "app/Contracts/Kind.php,app/Models/Customer.php,app/Settings/InvoiceKindSwitches.php" || !strings.Contains(p.Text, wantRelated) {
		t.Errorf("related files: got %q, want the 3 psr-4 files incl. app/Settings/InvoiceKindSwitches.php in the packet", d.Related)
	}

	// The light batch packet carries the same section.
	lp, err := assembleLightPacket([]*FileDiff{d}, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if lg := b1383Section(lp.Text); strings.Join(lg, "\n") != strings.Join(want, "\n") {
		t.Errorf("light php section: got\n%s", strings.Join(lg, "\n"))
	}
}

// TestB1383PHPImportsEdgeCases: trait and closure uses are not imports, a
// braced namespace keeps its uses, a file without namespace or use adds no
// section, the section is capped, and a non-PHP file gets no section.
func TestB1383PHPImportsEdgeCases(t *testing.T) {
	t.Run("trait and closure uses", func(t *testing.T) {
		src := func(v string) string {
			return "<?php\n" + // 1
				"namespace App\\Jobs;\n" + // 2
				"// use Not\\AComment;\n" + // 3
				"use App\\Models\\User;\n" + // 4
				"$f = function () use ($x) { return $x; };\n" + // 5
				"class Job\n" + // 6
				"{\n" + // 7
				"    use Queueable, Dispatchable;\n" + // 8
				"    use SomeTrait { a as b; }\n" + // 9
				"    public function run(): string\n" + // 10
				"    {\n" + // 11
				"        $s = 'use Not\\AString;';\n" + // 12
				"        return (function () use ($s) { return $s; })() . " + v + ";\n" + // 13
				"    }\n" + // 14
				"}\n" // 15
		}
		file := "app/Jobs/Job.php"
		_, p := b1383Packet(t, map[string]string{file: src("'a'")}, map[string]string{file: src("'b'")}, file)
		want := []string{"### " + file, "2| namespace App\\Jobs;", "4| use App\\Models\\User;"}
		if got := b1383Section(p.Text); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("php section: got %d lines %q, want %q", len(got), got, want)
		}
	})
	t.Run("braced namespace", func(t *testing.T) {
		src := func(v string) string {
			return "<?php\nnamespace App\\A {\n    use App\\B\\Thing;\n    class C\n    {\n        use T;\n        public $v = " + v + ";\n    }\n}\nnamespace {\n    use Other\\Root;\n}\n"
		}
		file := "lib/c.php"
		_, p := b1383Packet(t, map[string]string{file: src("1")}, map[string]string{file: src("2")}, file)
		want := []string{"### " + file, "2| namespace App\\A {", "3|     use App\\B\\Thing;", "10| namespace {", "11|     use Other\\Root;"}
		if got := b1383Section(p.Text); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("php section: got %d lines %q, want %q", len(got), got, want)
		}
	})
	t.Run("no namespace or use", func(t *testing.T) {
		file := "public/index.php"
		_, p := b1383Packet(t, map[string]string{file: "<?php\necho 'a';\n"}, map[string]string{file: "<?php\necho 'b';\n"}, file)
		if strings.Contains(p.Text, "## php namespace") || b1383Section(p.Text) != nil {
			t.Fatalf("a PHP file without namespace/use must add no section:\n%s", p.Text)
		}
		if !strings.Contains(p.Text, "## context\n### public/index.php (whole file, 2 lines)\n1| <?php\n2| echo 'b';\n## diff\n") {
			t.Errorf("context must run straight into ## diff:\n%s", p.Text)
		}
	})
	t.Run("cap at 60 lines", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("<?php\nnamespace App;\n")
		for i := 0; i < 70; i++ {
			fmt.Fprintf(&b, "use App\\M\\C%d;\n", i)
		}
		file := "app/Many.php"
		base := b.String()
		_, p := b1383Packet(t, map[string]string{file: base + "echo 1;\n"}, map[string]string{file: base + "echo 2;\n"}, file)
		got := b1383Section(p.Text)
		if len(got) != 62 {
			t.Fatalf("capped section: got %d lines, want 62 (heading line, 60 source lines, …)", len(got))
		}
		if got[1] != "2| namespace App;" || got[60] != "61| use App\\M\\C58;" || got[61] != "…" {
			t.Fatalf("capped section: first %q, 60th %q, last %q; want namespace first and … last", got[1], got[60], got[61])
		}
	})
	t.Run("non-PHP file", func(t *testing.T) {
		file := "src/a.js"
		src := func(v string) string {
			return "// namespace App;\nimport x from './x.js';\nexport const a = " + v + ";\n"
		}
		d, p := b1383Packet(t, map[string]string{file: src("1"), "src/x.js": "export default 1;\n"}, map[string]string{file: src("2")}, file)
		if strings.Contains(p.Text, "## php namespace") {
			t.Fatalf("a non-PHP packet must not carry the php section:\n%s", p.Text)
		}
		lensText, err := LoadLens("full")
		if err != nil {
			t.Fatal(err)
		}
		ctx := packetContext(d.File, d.Content, d.Hunks, nil, "auto")
		want := render(lensText, nil, "", ctx.Text, diffSectionOf(d), "", "", "## related files (not shown)\n"+strings.Join(d.Related, "\n"), definitionsSection(d.Definitions))
		if p.Text != want {
			t.Errorf("non-PHP packet changed:\ngot\n%s\nwant\n%s", p.Text, want)
		}
	})
}
