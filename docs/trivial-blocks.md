# Trivial blocks

`block open T1 --run <run> --kind trivial --level L0 --lines 20 --owned src/a.go src/a_test.go --acceptance acceptance.yml` selects a separate L0 coder. The orchestrator still dispatches; it never edits inline. Configure a small, fast model at `levels.L0`.

A first attempt needs risk zero, no high-tier path match, at most two exact owned files, a forecast of 1–40 changed lines and one named test in its acceptance. Rule signals and signed S1 risk can only raise the lane. Directories and globs are refused. `spawn --role coder --run <run> --block T1` uses L0 for this kind.

Close remeasures added plus removed lines, including new files, against the fixed 40-line and two-file caps. Any risk signal, coder escalation or finding ends the shortcut: stop the attempt and reopen the same block as `--kind code --attempt <n+1>` at L1 or higher. A trivial attempt cannot be retried as trivial or downgraded after escalation. Reviews still bind to the exact content hash; critical findings are never waived.

See [warm context and the named/regression gate](trivial-gates.md) and the [full audit and live project switch](trivial-audits.md). B1053 measures speed after the wave combine; no before/after number is claimed here.
