# Benchmarks

## MVP benchmark

Run `code-forge bench mvp --list`, then use a trusted workflow adapter:

```sh
code-forge bench mvp --driver /absolute/path/to/trusted-mvp-driver --version 0.33.0 --out bench/results/0.33.0.json --timeout 24h
```

Use `--id <frozen-id>` for a single case. The driver receives the project, public
brief and additive read-deny policy as JSON on stdin. It runs the unattended
workflow and returns measured USD, fix rounds, owner interventions, a complete
observed tool transcript and `audit_complete: true` as one JSON stdout object.
See [the driver protocol](../../docs/bench.md#trusted-driver-protocol).

Never show the hidden acceptance or source corpus to a coder. Preserve the
harness's `.code-forge.yml` read-deny entries through initialization and propagate
them to every agent/provider. Wait for all agents to exit before reporting.
Acceptance runs once, outside the project, after coding. A hidden read, missing
audit, edited policy or changed input voids the attempt. This relies on a trusted
adapter and complete transcript; it is not a same-user OS sandbox.

Brief ids include a twelve-character SHA prefix. A changed brief is a new id.
No network or Docker is needed by the frozen suites. Keep scripted test results
separate from real release measurements. Record the first full real run per
release in `bench/results/<version>.json`; existing results cannot be overwritten.
Publish the date, version, sample count and excluded attempts with any rate.
B1079 can use the same brief and adapter protocol for `/code-forge mvp` through
`mvp release`, counting owner actions only after the initial scope approval.

The frozen corpus has three choices: `task-cli-c3da463d97f8` (durable CRUD),
`notes-api-eb45dcdba6b8` (authenticated JSON-lines API), and
`expense-cli-0521e08741b5` (CSV reporting). Each brief is self-contained and asks
for README/public tests. Hidden reference fixtures validate the acceptance only;
never give them to the coding workflow. Keep old ids when adding revised briefs.
