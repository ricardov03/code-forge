
The native Go runner accepts `_test.go` files and `::TestName` filters.
A proven Go `revert` row also covers the selected `--test` file; unproven Go rows and node:test revert coverage stay unchanged.
A Go test that already passes on the block base is signed as `guard: true`,
`red: GUARD` after a passing tip run. It remains `proven: false`: a guard does
not supply red→green coverage for changed high-tier source. Lane review runs
these proofs with `CODE_FORGE_PROOF_RUN` set to the lane run id.

Run the lane proof/review step after the block commit and before `block close`:
`proof red-green` requires an open block. A combine review after close cannot
create missing signed proof; it must use proof collected before close or leave
that lane blocked. This script deliberately refuses missing/open-block proof
instead of reopening a block or changing its acceptance.
