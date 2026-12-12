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
