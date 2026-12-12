# What's new digest

The Go package `native/whatsnew` renders a short Markdown digest of CHANGELOG
releases for models. Call `Digest(changelog, from, to, notesPath)` with changelog
bytes, or `DigestFile(path, from, to)` to read the file. The package uses only
the Go standard library.

The digest includes releases with `from < version <= to`, ordered newest first
by semantic version precedence, including prereleases. An optional `v` prefix
is accepted; build metadata does not affect precedence. `[Unreleased]` is
always excluded. When `from` is empty, invalid, or absent from the changelog,
only the newest release at or below `to` is included. An invalid target or an
empty selection returns an empty string. A missing changelog file returns an
empty string without an error; other read errors are returned.

## Markdown shape

```markdown
# what's new in code-forge 1.2.0 → 1.4.0
## 1.4.0 — 2026-12-11
commands: code-forge config fix
flags: --dry-run
config keys: land.local_checks
### Added
- Use `code-forge config fix --dry-run` to inspect `land.local_checks`.
## 1.3.0 — 2026-11-01
### Fixed
- An earlier fix.
```

The first line is exactly `# what's new in code-forge <from> → <to>`, using
`unknown` when `from` is empty. Each release keeps its bullets, indented wrapped
continuation lines, and subsection headings. Name summaries precede the bullets
and are omitted when empty. Names are unique within each release and keep their
first-seen order.

Command extraction recognizes `code-forge <verb>` in prose and also a second
command word when explicitly enclosed in a backticked command. Flags use the
`--name` form. Config keys must be complete backticked, lowercase dotted names
such as `land.local_checks`; prose like `e.g.` and paths like `docs/x.md` are
excluded. This is a lightweight text extractor, not a command reference.

## Size limits

`Digest` applies `Cap(text, notesPath)`: at most **60 lines** (`MaxLines`) and
**6,144 bytes** (`MaxBytes`), including an overflow line. Text within both limits
is preserved. Truncated output ends with:

```text
full notes: <notesPath>
```

`DigestFile` uses its input path for that pointer. Byte truncation preserves
UTF-8 character boundaries. An exceptionally long pointer path is itself
shortened to fit the byte limit; newlines in that path become spaces.


## When it appears

The first ordinary command after a code-forge update prints one line to stderr:
`code-forge updated X → Y: read <absolute path>`. It writes the digest to
`.code-forge/whats-new.md` in the main checkout of the current git repository,
provided that checkout has `.code-forge.yml`. Linked block worktrees share that
file and `.code-forge/last-version.json` with the main checkout. Simultaneous
commands coordinate through a file lock, so the notice appears once in total.
The next command at the same version prints nothing and leaves the stamp alone.

The project stamp supplies X. For a project with no stamp, code-forge uses the
last version recorded in `~/.code-forge/last-version.json`, or its `previous`
version if the global version already equals Y. If neither supplies X, the
notice says `unknown` and the digest contains only the newest applicable release.
The global stamp records the current and previous versions across projects.
A new project created by `code-forge init` starts stamped at Y, silently.

On a project upgrade, registered first-run maintenance steps run after the
notice and before the project stamp is saved: re-pin installed code-forge hooks
in the main checkout, then print `config fix --dry-run` results without changing
`.code-forge.yml`. A downgrade prints only
`code-forge downgraded X → Y`, saves the stamp, and leaves any existing digest
alone; maintenance steps do not run. Outside a configured git project, only the
global stamp is used: the first recorded version is silent, and subsequent
changes print a notice without creating a digest or running maintenance steps.

Development builds (`dev`), internal commands, help and version commands
(including their aliases), command help, hook entry points (`hook check-changelog`,
`hook pre-commit`, `hook pre-push`, and `review --staged`), and runs marked by
`CODE_FORGE_HOOK` skip the check. Notices and maintenance lines use stderr so
`--json` stdout remains valid JSON. Notice errors never fail the requested command.
