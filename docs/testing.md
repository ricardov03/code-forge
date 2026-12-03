# Testing

Worker fixtures register `t.Cleanup` through the shared `b1113FixtureWorkers`
helper (or B553's immediate reap). Scope cleanup to a fresh private HOME or
an exact test binary path. Match process identity before signalling, stop
with SIGTERM, wait for exit and assert no matching live worker or internal
serve remains; use a bounded SIGKILL fallback only for an owned child that
ignores SIGTERM. Never stop by run id alone: other fixtures can reuse it.
The fixture's announcement may already be gone, so registry files alone
are insufficient. CLI fixtures clear `CODE_FORGE_RUN_ID` before launching.

Regressions for fixture helpers run their fixture inside a subtest and assert
shutdown after its cleanup finishes. Keep fallback child cleanup in the parent
test so a failing base proof cannot leak the child. Cover missing PID/registry
files, exact binary scope, and graceful shutdown of recorded children.
