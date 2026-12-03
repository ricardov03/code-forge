# Types gates and changed sources

`{changed_files}` carries the block's changed sources independently of its test
selection. Related tests and pairing fallbacks affect `{test_files}`; they never
replace or truncate the source list. An explicitly full scope still drops the
changed-file placeholder.

For this repository, `go -C native run ./cmd/cf-gotest --vet {changed_files}`
vets only packages named by selected Go paths. A block with a changed Go source
and no test file therefore still runs vet for that package. Empty vet selections
continue to refuse rather than silently running all packages or passing.
