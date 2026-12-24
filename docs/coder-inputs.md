# Coder inputs

`context pack` supports scratch-built Go binaries without an installed launcher.
It names the running binary in the pack and reads version metadata from the
code-forge source checkout containing that binary, or from the run's repository
when it is a code-forge checkout. Built-in proof and forbidden rules ship in the
binary. Installed packages continue to name their `bin/code-forge` launcher.

Packs carry the block header, CLI path and version, configured commands, built-in rules,
brief and acceptance, selected skill paths, project rules and lessons. When the main
checkout's `.code-forge/whats-new.md` is nonempty, a `## what's new in code-forge X → Y`
section follows project rules and lessons, including when packing from a linked worktree.
An unrecognized first line gives the heading `## what's new in code-forge` instead
and remains the first body line. Only a recognized digest header is excluded from
the body, which is capped at 60 lines and 6144 bytes, with overflow
pointing to the absolute notes path. It also counts toward `context.max_lines` and is cut
before project lessons and rules. An absent or empty file leaves the pack unchanged.

Claude coder sessions deny Read access to `~/.ssh/**`, `*.pem`, `*.key`, `.env*` (except the exact `.env.example` basename), `~/.aws/**`, `~/.config/gcloud/**`, `~/.docker/config.json`, `~/Library/Keychains/**` and `/Library/Keychains/**`. Rules accompany the fixed command deny list.

Add project paths with `coder.read_deny` (see [example](../examples/coder-inputs.yml)). This additive list accepts `*`, `**` and `?` globs and never replaces defaults. Negation rules are refused. Absolute filesystem paths in project additions are rendered with Claude’s `//` absolute-path syntax. Close flags explicit sensitive-path access attempts in tool calls and shell transcripts as `sensitive-path-read`; tool results and prose inside structured messages do not count.

The transcript check distinguishes selector calls such as `f.key(...)` from sensitive filenames. Calls do not trigger the filename-suffix rule; path operands such as `cat f.key` still do. Closed file-write heredocs and literal Python or Node write payloads are data. Python source and report prose stay data even if later renderer quoting is ambiguous. Read operands (`open`, `Path(...).read_text`, Node file reads), process-spawn bodies, shell-fed heredocs and shell expansions remain checked; project read-deny globs still apply to read paths. In a Claude Bash or Codex command that the check can read as exact shell text, the flag search of `rm`, `git` and `gh` ends at the first unquoted newline, `;`, `&&`, `||`, `|`, `&` or `)`. When that end is not certain (for example a backslash, a substitution, a here-document or a quoted separator), and in all other text, the search stays wide, up to 64 tokens.

Claude Read permissions do not prevent arbitrary shell programs from reading files. The transcript check detects explicit paths; it is not OS filesystem isolation.

Path syntax follows the [Claude permission reference](https://code.claude.com/docs/en/permissions#how-path-patterns-match).

## Skill paths (B1033)

`context.skills` is a list of repository-relative `SKILL.md` paths or globs. `*` and `?` match one segment, `**` spans directories, and character classes are supported. Every configured pattern must resolve to existing regular `SKILL.md` files inside the repository; missing files, unmatched globs, invalid patterns, parent traversal, absolute paths and symlinks leading outside are `context` errors before publication.

Exact paths always apply. For glob candidates, local stack rules match the parent skill directory name to owned-file suffixes: Tailwind matches CSS, HTML, Vue, JSX, TSX and Blade; Laravel matches PHP, Composer files and artisan; Vue matches Vue and Nuxt config files; Go matches Go sources and module files; React matches JSX and TSX. Names containing tailwind, laravel, vue or react select that rule; Go names are `go` or `golang`. Other names always apply. A glob with existing candidates but no matching owned-file stack produces no skill lines. List an exact path to select it explicitly.

Packs contain sorted, deduplicated exact paths under `## skills (paths only)`, never skill text. Paths count toward the unchanged `max_lines` default of 300: after any what's-new section, lessons are cut, then rules. Skill paths remain intact; if paths plus fixed header alone cannot fit, packing returns a context error. This metadata is not authority and uses the live config when packing, including in linked worktrees.
