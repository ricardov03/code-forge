## Reviewer bench

Reviewer recall observations count judge-confirmed findings a reviewer missed.
The worker records `review.recall` rows before session summaries drop findings.
`ledger outcome --scan-git` supplies reverted outcomes; statistics associate each
with the latest preceding review of its file and block. Repeated observations
and repeated revert scans count once. A revert is an escaped-bug signal, not a
claim that every change in that file was wrong. Schema failures remain unavailable.
Recall collection alone does not change adaptive routing.
