# Trivial full audits (B1043)

`trivial.enabled` is a project boolean, enabled by default. Init writes it and preserves an existing false value; config fix preserves it while repairing older keys. A false live value refuses every new trivial open, including an existing run. Linked worktrees check their own config and the main checkout's config so a project audit stop reaches already-running lanes. A config read error also refuses the shortcut.

The audit sample is deterministic: SHA-256 of `project slug + NUL + lane run id + NUL + block id`, using the first eight bytes as an unsigned big-endian integer modulo ten. Zero selects a full-lens audit; other values record a signed nonsample row. This is a hashed 1-in-10 sample, not a counter or random choice.

After wave-combine promotion, each selected trivial block is reviewed at its exact committed content in a temporary detached worktree. The audit uses configured reviewer routes, one full batch lens and signed `trivial.audit` rows with the commit and every file content hash. Completed audits are reused for that identity. An unavailable audit remains pending and `lane combine --finish` retries it when the promoted tip is unchanged. The ordinary post-land hook also calls this audit for consumers of that path.

Any escaped finding, including a nit, atomically writes `trivial.enabled: false` in the project's config. A signed `trivial.disabled` row adds a **Trivial lane disabled** incident to the binnacle with the block and the human re-enable action. Audit findings stay recorded and the command fails; criticals are never waived. Other selected blocks are still audited. The config edit remains visible for the owner to commit; no automatic commit changes the signed combined tip.

Repair escaped findings before a human re-enables the project flag. An agent must not re-enable it to continue. A failed audit still needs remediation; a prior pass is not substituted for a finding. B1053 measures the full flow after combine.
