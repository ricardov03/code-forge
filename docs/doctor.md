# Doctor cleanup

`code-forge doctor` includes orphan and old code-forge workers with PID, run,
age and their stop command. Old means ticket inactivity has reached
`worker.max_idle_hours` (default 24, `0` disables). A live owner's worker is
listed when old but is protected from reaping.

`code-forge doctor --reap` prints its cleanup plan and asks `(y/N)` at a terminal.
`--yes` confirms the plan without prompting. Without a terminal and without
`--yes`, it exits nonzero and changes nothing. This mode runs cleanup checks only,
so refusing it cannot launch a diagnostic worker. `--json` formats the plan as
normal doctor rows. `--cwd` selects the project's configuration.

Cleanup stops only this user's code-forge workers with a proven dead owner in
the current HOME. Each signal checks the worker's PID/start identity and the
owner's PID/start identity again; a live owner or unknown identity is protected.
It sends TERM, waits up to two seconds, then KILL if the same worker remains.
Other processes are never selected.

The plan also includes `cf-b753-test-*` and marked `code-forge-staged-*`
directories immediately under TMPDIR. New directories record their owner PID,
precise kernel start token and UID. A dead owner makes one stale; a live owner
protects it regardless of age. Legacy test directories without a marker qualify
after one hour. Unmarked staged directories are left alone because their owner
cannot be established. Before removing any directory, cleanup stops only its
dead-owner workers whose HOME or TMPDIR is inside it; a live-owner worker blocks
removal. Symlink entries are not followed as cleanup targets.

The test binary sweeps stale test directories at startup. On SIGTERM/SIGINT it
releases its registered children, stops its own fixture workers and removes its
private TMPDIR before exiting nonzero. Fixture workers retain the test binary's
owner identity and use a one-second owner grace, so SIGKILL of the test binary
still permits workers with no coder block or ticket to stop themselves.
If a worker exits between the process snapshot and its environment read,
cleanup confirms that its identity is gone before proceeding. An unreadable
live worker or a failed process scan still protects the directory.
If the worker was reparented, cleanup reads its environment again using the
fresh process snapshot and verifies directory ownership before acting.
