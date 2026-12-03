# MVP release measurements

The first full **real-model** corpus run per release is recorded as
`<version>.json`, following `schema/bench-mvp-results.schema.json`. These files
are evidence: the harness refuses to replace them. Do not commit fake benchmark
numbers or treat scripted tests as product measurements.

After combine registers the MVP handler, the release operator runs:

```sh
code-forge bench mvp --driver /absolute/path/to/trusted-mvp-driver --version 0.33.0 --out bench/results/0.33.0.json --timeout 24h
```

The trusted adapter contract and metric definitions are in
[docs/bench.md](../../docs/bench.md). The driver executable must already implement
the actual unattended workflow and usage/transcript accounting. No real models
are invoked by lane tests. The B1079 adapter later uses the same inputs for the
full `/code-forge mvp` acceptance run. Keep voids and failures in published JSON,
and disclose all exclusions when reporting a first-pass rate.

The initial corpus is frozen at `task-cli-c3da463d97f8`,
`notes-api-eb45dcdba6b8`, and `expense-cli-0521e08741b5` (n=3).
The release command above runs all three. A selected B1079 run may add
`--id task-cli-c3da463d97f8`; disclose that n=1 when publishing it. Deterministic
reference/broken fixtures are checked by `TestB1070FrozenCorpus` and only write
results to temporary test directories. There is intentionally no fabricated
`0.33.0.json` in this directory.
