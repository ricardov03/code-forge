
The native Go runner accepts `_test.go` files and `::TestName` filters.
Both `proof red-green` and the maintainer's `cf-redgreen --base <sha>` first run
the real base. If it cannot compile because API is missing, they share a second
attempt using zero-value stubs for declarations added by the tip. Existing base
declarations are preserved. New packages have all function/method bodies and
variable initializers zeroed; embed directives and initialization functions are
removed. Types and constants retain their declarations. Only an assertion
failure on that stubbed base, followed by GREEN on the restored tip, is PROVEN.
A test that passes on stubs is `RED_INVALID` ("test passes without the code");
panics, skipped/missing tests, unrelated compile errors and unsupported stub
types also remain invalid. Package absence alone supplies no proof.

Signed rows and JSON record `red_kind: stub`, `classification: new_package|new_api`
and `stubbed_symbols`. Close accepts this evidence for high-tier coverage only
with signed Go RED/GREEN evidence and a nonempty symbol list. Ordinary assertion
rows keep `red_kind: assertion`. Stub construction errors include `stub_error`.

A proven Go `revert` row also covers the selected `--test` file; unproven Go rows and node:test revert coverage stay unchanged.

A Go test that already passes on the block base is signed as `guard: true`,
`red: GUARD` after a passing tip run. It remains `proven: false`: a guard does
not supply red→green coverage for changed high-tier source or changed Go tests.
The pre-close lane proof step uses `CODE_FORGE_PROOF_RUN` as the lane run id.

Run the lane proof/review step after the block commit and before `block close`:
`proof red-green` requires an open block. A combine review after close cannot
create missing signed proof; it must use proof collected before close or leave
that lane blocked. Use `lane-review.sh <worktree> <base> --proof-only --block <id>`
with `CODE_FORGE_PROOF_RUN=<run>` and `CODE_FORGE=<binary>` before close. The
default script mode performs the later combine review without rerunning proof;
close and the lane ledger check enforce the previously collected signed rows.

Shipped pack assets below a `pack.yml` remain high tier, including test-shaped PHP templates. The Go revert proof includes them as sources and checks each asset alone at base (or absent when newly added). Only an assertion RED and restored-tip GREEN add that asset to `covers`; an unread asset stays unproven. The signed row records `sources` for this check. Go `_test.go` files remain runner tests.

Go `testdata/` directories are test inputs, including new fixtures: revert proof keeps their tip contents for both RED and GREEN while reverting production sources. Shipped assets below a `pack.yml` retain the independent asset-proof rule above.

Close requires signed proven Go RED/GREEN coverage for every changed `_test.go` file in the owned proof set, independent of the block id or review risk. The row must select that test file (an exact `::TestName` label also matches); a companion file cannot inherit its proof. `RED_INVALID`, missing proof and guard rows do not cover changed tests. Unsigned session telemetry does not set a source file’s tier. If a block owns Go tests, a green gate that skipped its test step, or omitted the step, cannot satisfy close, including when the test gate is disabled.

A late finding is resolved by a later signed `review.approved` row for the current content when the finding records a different content hash. The approval supplies the ruling evidence, provided no later review rejects those current bytes. An approval at the unchanged finding hash, an unsigned approval, or missing re-review leaves `late_unruled`; the sweep’s own approval does not clear its late nit.

For an unproven `_test.go` file, close names its exact command: `code-forge proof red-green <block> --run <run> --test <file>`. It uses the missing file even when the block’s test metadata is absent or lists another test first.
