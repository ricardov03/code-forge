# MVP mode

## Estimates

Per-block estimates are deterministic and name their source (`default` or `pace`).
The default is `ceil(forecast lines / 10)`, clamped to 8–45 minutes, based on
code-forge's small-block history. After five usable closed blocks in the project's
ledger, pace is total forecast lines divided by total open-to-close wall minutes;
the estimate becomes `ceil(lines / pace)`, with a one-minute minimum.
Intervals follow the report's first dispatch/open to last close. Reopened blocks
without a new close and samples without positive lines or duration are excluded.
These are estimates, not promised completion times. A cut is a snapshot: later
pace measurements do not silently change approved scope.
