# Trivial coder lane (B1041)

Use `block open --kind trivial --level L0 --lines <1..40>` only for risk zero with no high-tier path match, at most two exact owned files and one named acceptance test. Dispatch a separate small L0 coder; R2 stays in force. Never let the orchestrator code inline.

Close remeasures two files and 40 added-plus-removed lines. Any finding, S1 signal or coder escalation ends this attempt: stop and reopen as `--kind code --attempt <n+1>` at L1 or higher. Do not retry trivial, shrink ownership or waive a critical to stay on the fast path. Preserve red→green proof and exact-hash signed review.

Follow the [warm pack and gate workflow](trivial-gates.md) and [audit/off-switch guard](trivial-audits.md).
