# Passive prose review

`review.passive` is an opt-in list of repository-relative globs, default `[]`.
It is frozen in the run snapshot. `run reload` refuses changes to the list;
review-recovery reloads keep the original list. Start another run to change it.
`init` preserves an existing list and `config fix` leaves valid lists intact.

```yaml
review:
  passive: [notes/**, plans/**, CHANGELOG.md, docs/decisions/**]
```

High-tier paths (`proof.tiers.high.paths`), risk 2+ paths and security, auth,
payment, billing, crypto, secret and finance paths always retain model review.

Only Markdown, plain text and reStructuredText prose can qualify. All changed
owned files in the block must qualify; a code or instruction hunk makes the
request use normal review. Removed hunks are checked too. Fenced code, script
content and explicit agent/system prompt markers retain model review.

Skill directories, AGENTS.md, CLAUDE.md, CODEX.md, README.md, instructions,
prompts, command references and configured context-rule files always retain
normal review, even under a broad `**` opt-in. Avoid adding instructional
material to a passive notes directory.

A passive ticket starts no model session. It writes signed `review.passive`
structural evidence and, only on success, `review.approved {source: passive}`.
Checks reject conflict markers, invalid UTF-8, NUL bytes, trailing whitespace,
diff whitespace errors and broken or escaping local Markdown link targets.
Remote link syntax is checked without fetching it; fragments are not validated.
A failing check leaves the ticket unapproved and close fails normally.

Generated prose marked `Code generated` or `DO NOT EDIT` needs a configured
custom gate named `generated-doc-diff` with the project's generator check argv.
Without that gate it retains normal review. Command-reference files always
retain model review. The generator check runs through the ordinary gate runner;
passive review does not regenerate files. Normal green-gate and acceptance
requirements, including declared named needle tests, still apply at close.

Passive approvals do not seed the model-review cache. Structural checks run
again for every passive request.
