# Low-risk review

Light and trivial blocks whose files all have risk below 1 use
`review.max_rounds_low_risk` (default 2, minimum 1). They keep their coder
level for those rounds, then take the existing one-time L3 patch immediately.
The patch check still runs. Warnings left after it need the existing fresh
agent waiver with evidence (`block waive --yes`), or the block stays stopped
for backlog handling. Critical findings cannot receive an agent waiver.

Ordinary blocks, risk at least 1, configured high-tier paths and built-in
money/security paths keep the ordinary per-file cap (default 4). Project
owners should declare any additional sensitive paths in `proof.tiers.high.paths`.
See [the example](../examples/low-risk.yml). This cap is a protected limit
when reloading config during autopilot.
