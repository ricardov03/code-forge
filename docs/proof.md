
The native Go runner accepts `_test.go` files and `::TestName` filters.
A Go test that already passes on the block base is signed as `guard: true`,
`red: GUARD` after a passing tip run. It remains `proven: false`: a guard does
not supply red→green coverage for changed high-tier source. Lane review runs
these proofs with `CODE_FORGE_PROOF_RUN` set to the lane run id.
