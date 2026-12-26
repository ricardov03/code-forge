# Machine memory admission

Go helper runs (`cf-gotest`, including shards, and `cf-redgreen`) join the machine
queue before compiling. Selected tests use a names slot; explicit unfiltered
runs use a full slot; selected-file vet uses a changed slot. A child inherits
`CODE_FORGE_TEST_QUEUE_HELD=1`, so a nested gate does not wait on its parent.
The queue is selected from the caller's HOME before installing a clean test HOME.

On macOS, the probe reads `vm.swapusage`, `vm.compressor_bytes_used` and
`hw.memsize` through sysctl without cgo or helper processes. Swap usage above
80% or physical compressor usage above 25% of RAM serializes queued work:
a lone run can start, while a second waits, even with reclaimable memory.
The thresholds are strict: exactly 80% and 25% do not trigger pressure.
Missing pressure counters preserve the existing load/free-memory fallback.

New coder sessions wait for the same pressure to clear before starting, with one
exception (B1399): a coder starts at once when macOS reports normal memory
pressure (`kern.memorystatus_vm_pressure_level` is 1) and no other coder session
is alive on this machine, in any repository. At warning (2), critical (4) or an
unknown level, and on Linux, only the limits above decide. A foreground coder
waits up to its session timeout (30 minutes when unspecified) and repeats the
reason every 30 seconds. A background coder waits at most 20 seconds, or its
shorter timeout. Then it is refused: nothing starts, and the error gives the
readings and the next step. The wait line and the refusal name the pressure
level and say if another coder is running: yes, no or unknown. `caps.coders` stays
the dispatch ceiling. Reviews and previews do not take this wait. Queue-off and
already-admitted children bypass admission, including test fixtures.

"Alone" is decided by a kernel file lock on `~/.code-forge/queue/coder.lock`.
Each coder that starts at a known level, with or without pressure, holds a shared
lock for its whole session. A coder over the limits must first get the exclusive
lock. A second lock, `coder.gate` in the same folder, lets only one coder at a
time make that try, so at most one of several simultaneous starts passes. The
model CLI inherits `coder.lock`: a detached coder keeps it after
`spawn --background` returns, and the kernel frees it when the session ends or
crashes. Both files stay on disk; do not delete them while a coder runs. If a
lock or the folder fails, the limits decide. If `coder.lock` or the folder fails,
a coder that starts without pressure prints one line saying that other coders
cannot see it.

Limits of this check: it does not see a coder started with the queue off, at an
unknown level, by an older code-forge, or by a harness subagent. A process that a
coder left running can keep the lock. Then the normal limits stay in force until
that process ends.

This repository's `gates.types` is:

```yaml
types: [go, -C, native, run, ./cmd/cf-gotest, --vet, "{changed_files}"]
```

`--vet` maps selected Go files to unique packages, then runs `go vet -p 2`
inside a changed slot. Non-Go selections do nothing; no selection refuses
instead of vetting the module. Use `gates run --block <id> --changed` in lanes.
For customer projects, keep a stack-appropriate command or provide a scoped
wrapper using `{changed_files}`. New-project init defaults remain unchanged;
this maintainer wrapper is not a shipped project runner.
