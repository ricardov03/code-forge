# Specs by reference

`code-forge facts --brief brief.md` emits a `## Specs` section with numbered
`S1`, `S2`, … source paragraphs, the brief path and its full SHA-256. These
quotes come directly from the original byte buffer: exact strings, errors,
examples, whitespace, CRLFs and a missing final newline stay unchanged.

Each quote uses a tilde fence longer than any tilde run in the brief:

```markdown
## Specs

Source: `../brief.md` · sha256: `<full brief hash>`

### S1

~~~spec
Print exactly: account missing
~~~
```

The newline immediately before the closing fence is a delimiter, added after
the raw quote bytes. If a source paragraph ends in a newline, the generated
quote therefore has a blank line before its closing fence. Keep it.

Copy the generated section intact into the plan once, replacing the template
placeholder. Every acceptance clause cites S# ids and its tests; every S# is
used. The coder brief points to `<plan-or-facts-path>#S1` and records the source
brief SHA-256. Coders read the exact quote through that pointer. Errors,
strings and examples must never be paraphrased in the handoff.

## Plan check

`code-forge plan check plan.md` resolves the original brief through the facts
sheet and verifies its SHA-256 as before. For plans using Specs, it exits 1
when any spec is uncited, any acceptance clause has no S# citation, a citation
names a missing S#, or the quoted bytes do not occur in the brief. Diagnostics
name the S# or block. An empty or unterminated quote is refused too.

Fenced source tables and headings are quoted data: they never introduce plan
blocks or sections. Existing plans without Specs or S# citations retain their
previous validation rules. New plans use the generated Specs section.
