# Offline CLI journey

`TestB1071Journey` exercises a real compiled code-forge binary and real git in
an isolated temporary repository. The fixed brief becomes a facts sheet and
scripted authored plan, passes the lane and plan checks, then opens a block,
changes one document, obtains a scripted review, runs its shell assertion,
commits, closes and lands locally. It checks the resulting content on the
base branch and the closed block state. All model answers come from fake
Claude executables; no credentials, remotes or network services are needed.

Run the single journey from the repository root:

```sh
GOMAXPROCS=4 go -C native run ./cmd/cf-gotest native/cmd/code-forge-native/journey_test.go
```

The Ubuntu native shards include it automatically. Reduced macOS shard-1
runs also add it explicitly so the reduced CI matrix covers the journey. Full
macOS runs execute it once in its assigned plain part among five shards.
Reduced runs use two race halves and add the journey only on shard 1 (B1320).
The task is intentionally one document and one local shell assertion; every
CLI step has a 45-second deadline. The test logs its measured wall time,
including the shared binary build, for CI diagnostics.
