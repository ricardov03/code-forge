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
