# macOS Go CI (B1030)

Every CI trigger, including `ci-*` combine pushes, runs six required
`macos-latest` native shards on stable Go and every other Go package.
The native matrix shares Ubuntu’s shard list and `scripts/ci-shards.sh`
round-robin splitter. Shard 1 uses `-race`; the other five do not. There
is no Darwin skip list, excluded shard, optional job, or path filter.

From `native/`, run `go run ./cmd/cf-ci-check` to validate the workflow
without CI. The check refuses missing/optional macOS jobs, a changed shard
matrix, exclusions, skip flags, or a changed race policy. Ubuntu’s existing
coverage guard proves the shared splitter covers the complete native list.

The combine CI must confirm all six Darwin shards and the other-packages
job pass on the actual macOS runner, including shard 1’s race detector.
A local workflow check does not establish Darwin test success. Repository
branch-protection settings are managed by the owner, outside this workflow.
