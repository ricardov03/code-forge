## Reviewer bench

Reviewer recall observations count judge-confirmed findings a reviewer missed.
The worker records `review.recall` rows before session summaries drop findings.
`ledger outcome --scan-git` supplies reverted outcomes; statistics associate each
with the latest preceding review of its file and block. Repeated observations
and repeated revert scans count once. A revert is an escaped-bug signal, not a
claim that every change in that file was wrong. Schema failures remain unavailable.
Recall collection alone does not change adaptive routing.

The scored corpus is `bench/review/cases.json`: 24 cases across three difficulty
levels, including two clean controls, a B1027 closed-book routing recreation,
and public-safe GATE6FIX/GATE7FIX money-bug analogues. These analogues use no
customer code or data and do not claim to reproduce the original private patches.
Each case freezes its context, before/after source, diff and expected findings by
SHA-256 of its compact JSON object. A changed digest refuses the corpus. Ground
truth is withheld from reviewer prompts. Only listed frozen cases are scored.
