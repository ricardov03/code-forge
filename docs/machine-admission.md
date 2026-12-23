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

New coder sessions wait for the same pressure to clear before starting. A
foreground coder waits up to its session timeout (30 minutes when unspecified)
and repeats the reason every 30 seconds. A background coder waits at most 20
seconds, or its shorter timeout. Then it is refused: nothing starts, and the
error gives the readings and the next step. `caps.coders` stays the dispatch
ceiling. Reviews and previews do not take this wait. Queue-off
and already-admitted children bypass admission, including test fixtures.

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
