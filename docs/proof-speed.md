# Go proof builds

The maintainer `cf-redgreen` helper compiles each selected package once per
side with `go test -c -vet=off -trimpath -p 2`, placing binaries in its proof
temp directory. It runs selected names from each binary with `go tool test2json`
and the shared Go proof classifier. Each binary runs from its package directory,
so relative test fixtures work as they do under `go test`.

| Case | Base compile | Tip compile | Required evidence |
|---|---|---|---|
| New test file, existing API | One | One | Assertion red on base, pass on tip |
| New package or API | One, after preparing zero-value stubs | One | Assertion red on stubs, pass on tip |
| Unsupported stubs or unrelated base build error | At most one attempt | One | Invalid red; never proven |
| No new test names | None | None | `NO_NEW_TESTS`, no proof claim |

Absent tests never mean proven. Stubs keep declarations/types while discarding
function bodies, variable initializers and embeds. A passing, skipped, panicking
or unbuildable stub test is invalid evidence. Missing declarations are prepared
before the first base build, removing the earlier failed compile/retry cycle.

One names slot in the machine queue covers preparation and both sides. The
helper does not add an implicit vet pass or build the selected tip package just
to infer new variable types. Name lookup uses metadata-only `go list -find`;
type inference loads export data for imports and checks the package's AST.
Dependency export data may need a dependency build, shared by Go's build cache.

The signed `code-forge proof red-green` entry point keeps its existing runner
and signing lifecycle. Both tools share `native/redgreen` classification and
zero-value stub preparation, and the unchanged B1103 parity test checks their
proof verdicts. Per-side binary reuse here applies to the maintainer helper.
