# Reviewer case drafts

The worker's next routing-history refresh captures git-reverted reviews and red
gates after a signed approval. Each candidate records the original approval,
source event, and reverted commit pointer. Source snapshots and expected defects
remain for the human to confirm; capture does not run git or another model. Repeated refreshes preserve
existing drafts and do not overwrite human edits. Approval/gate rows must verify;
`ledger outcome --scan-git` outcomes use the matching prior approval and commit time.

These files are triage candidates. Confirm the escaped defect, reconstruct the
original patch, add an expected finding set and difficulty, then manually add a
frozen case to `../cases.json`. The loader reads only that manifest; drafts cannot
enter the scored set automatically. Secret-like paths and redirected draft
folders are excluded. No model is called to create a draft.

Capture currently happens on the next review ticket. Immediate capture at
`gate.red` / scan-git append time requires calls from the gate and ledger writers,
which are outside this lane's edit ownership. A run with no later review ticket
therefore needs that integration to capture its final event automatically.
