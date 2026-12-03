# MVP strictness

Use `run start --mode mvp` after the normal full-scope planning, hardening,
architecture and design workflow. The immutable run `mvp_profile` selects L1
light blocks only for small, exact, low-risk ownership. High-tier, auth, money,
security and migrations require L2 code blocks and full review. Set data-path
floors before starting. Let `block open` choose the level or request a higher one.
Always provide tests, run gates and obtain independent review. No hand mutations.
`run reload` does not replace the profile; a different profile requires a new run.
This mode does not sign owner approvals or start a delivery clock.

For automatic levels, tiny risk-zero changes reuse the trivial lane (L0,
≤2 files, ≤40 lines, one named behavior test plus regressions). An explicit
higher level is preserved; the live trivial audit stop still applies. Low-risk
light changes reuse frozen block-diff review, the refuter and max two fix rounds
then an L3 patch. High-tier ownership stays per-file. Do not bypass these
existing risk, audit, named-test or security checks to meet the clock.

Declare the entire build feature up front: first `block open ... --part-of F1
--feature-parts B1 B2 B3`, then `--part-of F1` on each later part. Never invent
membership after parts close. Keep owner checkpoints in preceding ordinary
blocks. Per-part tests and reviews stay required. The final close queues one
full L2 review of the assembled feature diff under a `feature-…` review-only
block. Wait for its signed approval before land; the land guard enforces this.
Resolve any snapshot merge conflict before closing the last part. A packet over
the frozen full-review budget stays blocked; it is never truncated or waived.
