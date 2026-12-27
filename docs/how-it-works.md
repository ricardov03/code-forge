# How it works

This page follows one feature from a written brief to a closed block. The skill runs these steps
for you; every step is also a plain CLI verb you can run and inspect by hand.

The steps are:

1. Check the brief, write the plan and answer its open questions.
2. Approve the plan and start a run.
3. Open blocks, write code and review each file.
4. Run the proof and gates, close the blocks and read the report.

See [Step by step](step-by-step.md) for a guided walkthrough.

The optional Go daemon serves status and block waits; Node takes over if it is unavailable.
See [Go engine: native daemon](native-engine.md#native-daemon) for its settings and checks.

## The workflow at a glance

```mermaid
flowchart TD
  brief[/"Brief (plans/name.md)"/] --> facts["facts<br/>L0 delegate checks every claim<br/>on a read-only HEAD snapshot"]
  facts --> author["author --job plan<br/>L3 drafts the plan and the blocks"]
  author --> harden["author --job harden<br/>L3 asks, the human answers"]
  harden --> lanes["jev ask lane --block<br/>one lane per block"]
  lanes --> check{"plan check<br/>green?"}
  check -- no --> harden
  check -- yes --> approve["owner approves the plan<br/>in the harness's plan mode"]
  approve --> start["run start<br/>launches the worker"]
  start --> open["block open<br/>base sha, owned files, level, clauses"]
  open --> coder["coder writes one file<br/>at the level S1 picked"]
  coder --> rf["review-file (queued)<br/>worker: tools → S1 risk → fresh L2 review"]
  rf --> verdict{"approved?"}
  verdict -- "no: fix_now findings" --> fix["fix round<br/>re-check fix hunks only<br/>ladder: climb, L3 patch, cap 4"]
  fix --> rf
  verdict -- yes --> more{"more owned<br/>files?"}
  more -- yes --> coder
  more -- no --> proof["proof<br/>export · gates · red→green<br/>(required for high tier)"]
  proof --> close{"block close<br/>re-measures everything"}
  close -- refused --> fix
  close -- closed --> report["run end · report"]
```

## Step by step

| # | Step | Command | What it produces |
|---|---|---|---|
| 1 | Facts | `code-forge facts --brief plans/<name>.md` | `plans/<name>.facts.md`: every claim tagged VERIFIED, NOT-FOUND or UNVERIFIABLE, each with the command and its output line |
| 2 | Plan | `code-forge author --job plan --brief plans/<name>.md --facts plans/<name>.facts.md` | `plans/<name>.plan.md` plus a list of questions. Refuses without a facts sheet (exit 2) or with a sheet older than the brief |
| 3 | Harden | `code-forge author --job harden --brief … --facts … --draft plans/<name>.plan.md --answers <file> --out plans/<name>.plan.md` | a new draft; repeat until no blocking question is left |
| 4 | Lanes | `code-forge jev ask lane --block B1 --plan plans/<name>.plan.md --state <file>` per block (add `--rules` without Jev) | a `decision` row with the block's lane. The plan's level for the block must match it |
| 5 | Plan check | `code-forge plan check plans/<name>.plan.md` | `plan check: ok (<n> blocks)` or one line per failing rule, exit 1; then `lanes: B1 L1 (jev) · B2 L0 (rules)` |
| 5a | Approval | under the skill: the orchestrator shows the checked plan in the harness's plan mode (Claude Code: EnterPlanMode → ExitPlanMode) | your yes. No block starts before it. A harness without a plan mode shows the plan and waits for an explicit yes |
| 6 | Run start | `code-forge run start --plan --run <run>` | `run <run> started · engine <e> · worker pid <n>`, a per-run signing key, the review worker. With `--mode brief` (briefs, no plan; steps 1–5a are skipped) it prints `· mode brief (no plan)` and writes a signed `run.mode {mode: brief, plan: none}` row; the mode is fixed for the run, and any value other than `plan` or `brief` is a usage error (exit 2). A full brief-mode run, with an outside reviewer, related tests and worktrees: [brief-mode.md](brief-mode.md) |
| 7 | Block open | `code-forge block open B1 --run <run> --level L1 --owned <paths…> --acceptance <file> --brief <file> --lines <n>` (`--kind docs` for a docs block; `--tests <paths…>` names the block's test files for a `{test_files}` gate). In a brief-mode run `--level` may be left out: the rules pick the lane from the owned entries, `--lines` and `proof.tiers.high.paths` (a high, migration or policy/middleware path ⇒ L2; more than 4 entries or 200 lines ⇒ L1; else L0) and a signed `decision` row with `source: rules` names the block and the lane | a `dispatch` ledger row and the pointer `BRIEF <path> lines=<n> sha=<sha8> <<<EOM>>>` for the coder. Refused when an owned path overlaps another open block's. Two open blocks may both own an append-only file (CHANGELOG.md, a docs table) when both name it in `--shared <files…>` (exact paths also in `--owned`); a file only one block shares still overlaps (B994). An owned path with no glob character (`*`, `?`, `{`) owns itself and every path below it: `src/feature` owns `src/feature/a.swift` (not `src/featureX/a.swift`), so it overlaps `src/feature/x.swift` or `src` in another block. A path that is a regular file when the block opens (or when `block claim` adds it) owns only itself, so `src/README` and `src/**/*.mjs` do not overlap; a path not there yet stays a possible directory. A brace entry (`src/{a,b}`) is a glob: each name owns only itself. Block open, claim, rebase, the scope and close gates, proof, the plan check and the worker all use this one rule |
| 7a | Context pack | `code-forge context pack --run <run> --block B1` (with a `context` key in the config) | `<run root>/context/B1.md` and `tokens ~<n>` (`--json`: path, tokens, lines, cut, sha256); a signed `context.pack` row when the pack is new. The orchestrator sends the file with every coder task — see [The context pack](#the-context-pack) |
| 8 | Code | the engine starts the coder with the pointer | the coder replies `ACK <sha8> lines=<n>`, then its facts diff and forecast, then code, file by file |
| 9 | Review per file | `code-forge review-file <path> --block B1 --run <run>`, then `review-file --wait <ticket>` | a verdict packet (or `status: pending` when `--max`, default 90s, passes first: wait again); a signed `review.approved` row when the file converges |
| 10 | Proof | `code-forge proof export B1 --run <run>`, `code-forge gates run --cwd <export dir>`, `code-forge proof red-green B1 --run <run> --test <file>[::<case>]` (the `::<case>` is needed only when the matched runner's argv has `{test_filter}`) | gates measured in a clean export (dependency folders linked, a Composer `vendor` copied; verified on Node and on Laravel with PHPUnit and Pest; red→green verified on Laravel with PHPUnit and Pest through `php artisan test`, on Swift, and on Xcode through `xcodebuild test` on an iOS simulator); one signed `proof` row per proven test. With `--run <run> --block B1`, a gate argv item that is exactly `{test_files}` runs only the block's tests (its `--tests`, else its owned test files), or the full suite above `gates.full_suite_threshold_files` owned files (globs and directories count the tracked and new (not ignored) files they cover; `reason: threshold`) or when none is known or no `--run/--block` is given (`reason: no_tests`); `gate.done` records `scope: related \| full` with `test_count` or the reason. A gate given as `{argv, env}` runs with those variables; code-forge shows only their names, and masks a value of 8+ characters in the gate's own output. A test that is not a `node:test` file is proven through a `proof.runners` entry (match globs, an adapter, an argv with `{test_file}`, `{test_id}`, `{test_filter}` and `{report}`): it runs the entry's argv and reads its JUnit report; the list is fixed in the run snapshot at `run start`, and the `proof` row and the JSON add `runner`, `env_keys` (the entry's env names only) and `failed_tests`, a bounded list of test names (at most 20, each cut at 200 characters, control characters removed); the full list of failed ids (`failed_ids`) is never stored. A Laravel test proves through `[php, artisan, test, "{test_file}", --filter, "{test_filter}", --log-junit, "{report}"]` with `--test <file>::<method or Pest description>`: `{test_filter}` is the case, regex-escaped, and PHPUnit and Pest read `--filter` as a regex, so a Pest description with `( ) [ ] . + ? /` is safe; a test of a class the block added is `RED_INVALID` `import`, from Laravel's plain console and from the JSON summary it prints under an AI agent |
| 10a | Progress | `code-forge status` (`--run <run>` for one run, `--json` for one line) | read-only, at most 10 lines per active run of this repository — see [Checking progress](#checking-progress) |
| 11 | Close | `code-forge block close B1 --run <run> --report <coder report>` | `block B1 closed`, or the reason it stays open. The report needs no ticket line for a file whose current bytes have a recorded review in this block and run. |
| 12 | Report | `code-forge run end --run <run>` then `code-forge report --slug <slug>` | the worker stops; 15 report sections, from `cost_per_block` to `agent_waivers`, then the spend per run and the total |

In fix rounds, the coder may use `code-forge gates run --run <r> --block <id> --changed`
for the fresh TESTS line (B99). Any green gates run with `--run` and `--block` records the
owned file hashes on `gate.done`. This includes runs without `--changed`. Without `--slug`,
these rows go to the run's project ledger. More than 200 owned files means no record.
Unreadable inputs also leave no record. The next `--changed` falls back with `no_baseline`,
unless the text-only rule below applies.

Fail fast before the gate (B392). `code-forge block ready <id> --run <r> --preflight` needs no
gate result and runs in about a second. It lists every close blocker that a gate cannot fix, in
one list: `stale_base` (the block's base branch moved past its recorded base; the detail names
the branch tip sha, the fix is `code-forge block rebase <id> --run <r> --accept-landed`), open
review findings on the current content (`not_approved`, `late_unruled`,
`autopilot_waiver_invalid`), `rule_break` (ledger rows and the transcript scan) and, with
`--report`, `coder_report_failed` (missing review ticket ids, a failed TESTS line). A file with
no review yet is not a preflight blocker, because review runs in parallel with the gate. A check
it cannot decide in Go (for example a transcript that needs the Node rule scan) is printed as
`skipped <check>: <why>` (`skipped` in `--json`), never as a blocker. It exits 0 with
`block <id> preflight clean`, or 1 with the list; `--json` prints one line
`{block, preflight: true, ready, blockers, skipped}`. There is no docs lint in `block ready`.
`gates run --run <r> --block <id>` in Go runs the same preflight first, by default: a blocker
stops it with exit 1, one stderr line per blocker ending in `no gate was run; fix: <fix>`, and
no gate command starts. `--no-preflight` skips it; `--preflight` asks for it explicitly. With
`--auto-rebase` or `--allow-stale-base` the stale base keeps its B363 handling below and the
preflight checks the rest.

`{test_files}` expands to changed tests and stem-paired tests of changed sources.
`{changed_files}` expands to changed lint/format paths. Deleted files count for pairing and
the threshold. Both tokens receive only files that exist now. Each token must be a whole
argv item. It cannot be the command or the only item. Config validation checks these rules.
Without `--changed`, `{changed_files}` is dropped, except on a full-scope
`gates run --run <r> --block <id>` (for example above `gates.full_suite_threshold_files`
owned files), where it gets the block delta: owned files changed since the block base
that exist now; an empty delta drops it (B1387). Outside the text-only rule below, gates
without tokens run as before.

Rows carry `scope: changed`. Fallback rows also carry a reason. The fallback reasons
`no_baseline`, `unpaired`, `threshold` and `no_changes` apply only to `--changed` without
`--run` and `--block` (the plain path); they never apply to
`gates run --run <r> --block <id> --changed`, which uses the Go selection below:

- `no_baseline` uses the normal block scope.
- `unpaired` uses the normal test scope when a changed source has no test pair.
- `threshold` runs the full suite above `gates.full_suite_threshold_files` changed files.
- `no_changes` uses the normal block scope when nothing is left to run.
- `go_only` and `import_graph` are the Go selection below (B399b, B404).

The Go engine (`gates run --run <r> --block <id> --changed`) never runs the full suite and
never hands `--changed` over to Node (B404). A test command with `{test_files}` gets the
selected files there; a test command without `{test_files}` gets them appended as its last
arguments, so it never runs unscoped. Go runs it once with, in this order and without
duplicates:

1. the block's `--tests` entries, its owned and changed tests, and the stem-paired tests of
   its changed sources;
2. for a change under `native/` or to `scripts/build-native.mjs`: `test/compat/go.test.mjs`
   (it runs `go build`, `go vet` and `go test ./...`) and the compat tests named after the
   changed Go files (see below);
3. for a change to a native build input (a `native/` Go file other than `*_test.go`,
   `native/go.mod`, `native/go.sum` or `scripts/build-native.mjs`): every other test that
   builds or runs the native binary, found by its text (`code-forge-native`,
   `cmd/code-forge-native`, `build-native.mjs`, `go-binary.mjs`) or by a `test/` helper it
   imports (B330);
4. every test that imports a changed file, directly or through other files: static
   `import`/`export from`, literal `import()` and `require()`, `new URL('..', import.meta.url)`
   (a directory URL covers the files under it), and a file that names a path in the closure
   by its repository path (a test that spawns `scripts/s.mjs` reaches what that script
   imports). An import of a deleted or renamed changed file still counts. The CLI entry
   `bin/code-forge.mjs` counts as importing every `src/cli/*.mjs` (its router loads them by
   readdir) and the launcher `bin/code-forge` as importing the entry, so a test that spawns
   either reaches every verb module (B373c). The graph is narrow (B427):
   - comments make no edge: a path named in a comment or a JSDoc `import()` type is not read;
     a path named in a `src/` file is data, not an edge;
   - named imports are followed through re-export barrels (`export { a } from`,
     `export * from`): an importer reaches a changed file only through the bindings it imports
     from it. A namespace, side-effect, dynamic or `require()` import uses the whole module;
   - inside an ES module only the exports whose code reaches a changed binding carry the
     change on. Code that runs when the module loads (an initializer with a call, a class, an
     expression statement), CommonJS and a module it cannot split carry it to every importer;
   - `gates.import_graph.stop` lists hub files (paths, `dir/` prefixes or globs) where the
     closure stops: the tests and test helpers that import or name a stop file are selected,
     the product files that import it are not, unless the stop file itself changed. It is empty
     by default; this repository stops at the hubs measured on the B362b+B402 batch
     (`src/session/spawn.mjs`, `src/config/validate.mjs`, `src/worker/loop.mjs`,
     `src/context/pack.mjs`, `src/cli/block.mjs`), which took that batch from 348 of 380 tests
     to 65;
5. `test/compat/config-golden.test.mjs` for a change under `test/fixtures/`, `schema/`,
   `scripts/compat-golden.mjs` or `src/config/` (B409).

Only test files run: a file whose name marks a test (`*.test.*`, `*.spec.*`, `*_test.go`,
`*Test.php`, `test_*.py`, `*_test.py`, `*Tests.swift`). A changed helper, fixture or script under
`test/` (`test/helpers/x.mjs`, `test/helpers/run-suite.sh`) is never run itself and is never a
stem-paired test; it selects, through step 4, the tests that import it or name it by its
repository path (B394).

Tests of any language count, including the stem-paired tests of changed sources (Node's
pairing: `FooTests.swift` for `Foo.swift`, `test_foo.py` for `foo.py`). A selected test that
the test runner cannot take (a PHP test under `node`, for example) is dropped; it never widens
the gate. When nothing is selected, the test gate is skipped and the command never
starts. The result and `gate.done` carry `scope: related`, `test_count` and, on `gate.done`,
`test_files`, with `reason: go_only` for a block with no Node product file and
`reason: import_graph` otherwise. A text-only skip still wins.

A Go block’s `gates run --changed` selects tests declared in changed `_test.go` files,
`TestB<id>...` tests and the names or Go test files in acceptance/`--tests` (B1009). It runs each
selected package separately with an anchored `-run` filter, `-count=1 -trimpath`. If any affected
package has no selected names, the declared gate runs with its ordinary changed-package or
wrapper scope and no inherited name filter; a wrapper with no selectable test files fails
with a request to declare tests. Direct Go vet/build commands also narrow to
the selected packages in named mode. A wrapper receives the filter as `CODE_FORGE_TEST_RUN`; `cf-gotest` honors it
and uses a plain named run with unselected `--shards`. An explicit `--run`
selects the CI process mode instead. Results and `gate.done` carry `tests_only`
(`changed tests only (N tests)`), `test_names`, `test_count` and `packages`. When code-forge CLI flag literals change, named block gates also run `TestB801EveryCommandHasAReference` and `TestB801CommandsJSONCoversTheTable` to check the help-reference contract (B1023). Named block evidence
never substitutes for a land merge gate. CI and the final batch gate still run the full suite.

With `--changed --packages`, a Go project tests only its changed packages (B667). This applies when the test command is
`go test` with the item `./...`, `go.mod` is in the workspace root and
`gates.go_changed_packages` is not `false` (the default is `true`). Then `--changed` replaces
`./...` with the changed packages. Changed `.go` files select their package. A changed
non-Go file beside them selects that package only if its `//go:embed` patterns match
or it is a Go build input (`.s`, `.S`, `.sx`, `.c`, `.h`, `.cc`, `.cpp`, `.cxx`, `.hh`, `.hpp`, `.hxx`, `.m`, `.syso`, `.f`, `.F`, `.for`, `.f90`, `.swig`, `.swigcxx`).
Embed matching includes directives in internal and external `_test.go` packages.
Changed `.go` files embedded as data also select their embedding packages, in addition to their own package when eligible.
Files under a package's `testdata/` select it at any depth. An unembedded sibling
`README.md` selects nothing. In named mode these changes select all existing tests
of the selected packages (B1350), and of their importers for build inputs and files
embedded by non-test code.
A file under `testdata/` that no non-test code embeds, or a file embedded only by
`_test.go` directives, selects only its own package, never its importers, because
importers cannot see another package's testdata or test embeds; a package whose
`_test.go` files name the file's path (relative to that package, such as
`../review/testdata/x_golden.json`, or to the module) or its `testdata` folder's
package-relative path (`../review/testdata`) is also selected with all its tests. Files embedded by non-test code, build
inputs and `.go` changes keep selecting the importers (B1388).
A deleted package directory is dropped.
`go vet ./...` and `gofmt` keep their whole-module argv. With no changed package, the test gate
is skipped with `reason: no_changes`. A change to `go.mod`, `go.sum` or `go.work` runs the full
suite with `reason: go_mod`. The importer packages run too (B723b): every package `go test ./...`
reaches whose build imports a changed package (directly or through other packages, its `Deps`),
or whose `_test.go` files (`TestImports`) or external test package (`XTestImports`) import one
of those. code-forge reads this from `go list -json ./...` in the workspace. When `go list` fails
or lists no package, the gate fails with
`go changed packages: cannot list the importer packages of <packages> ...` and runs no test;
it never falls back to nothing or to `.`. `gate.done` carries `scope: changed`,
`reason: go_packages`, `packages` (the changed packages) and `importer_packages` (the importer
packages, separately); `test_count` counts both. Land merge gates retain this package scope; block close uses named tests by default.

A block is Go-only when every owned path is under `native/`, `docs/`, `plans/` or
`.github/`, is a runnable test file under `test/` (`*.test.*` or `*.spec.*`), is
`CHANGELOG.md` or another `*.md` file, or is `scripts/build-native.mjs`. A Node product
file is any path under `src/` or `bin/`, a `scripts/` `.mjs` file other than
`scripts/build-native.mjs`, `package.json` or `package-lock.json`.

For the compat tests named after a Go file: for
`native/cmd/code-forge-native/a_b_c.go` the names tried are `a-b-c`, then `a-b`, then `a`; the
longest one that matches wins. A compat test `test/compat/[parity-]<name>.test.mjs` matches when
`<name>` is that key or starts with key plus `-`. A file under `native/<package>/` tries the
package name. So `status_direct.go` adds `parity-status-direct`, `status.go` adds
`parity-status` and `parity-status-direct`, and `native/daemon/` adds `daemon`. A file with no
match adds nothing.

`code-forge gates run --run <r> --block <id> --full` is the only way to run a block's full
suite locally: it runs the whole test command with no file list, and the gate carries
`scope: full` and `reason: explicit`. Plain `code-forge gates run` with no `--run` and no
`--block` is the other full-scope path; no block gate or land gate ever runs it. `--full` cannot go with `--changed` (exit 2) and needs `--run` and
`--block`. The full suite otherwise runs in CI.

The orchestrator runs full gates before `block close` (D2).

To overlap reviews with coding, set `review.file_loop: overlap` (`wait` is the default; `watch` uses the commit loop below). Enqueue each green file with `code-forge review-file <path> --block <id> --run <r>` and continue coding. Before the completion sentinel, including in fix rounds, run `code-forge review-file --wait-block <id> --run <r> [--max 90s]`. It reads the workspace scope mirror, the queue and owned changed files; it never runs a review itself. It prints one JSON line `{block, files: [{file, ticket, status, outcome}], done}` with `done`, `findings`, `pending` or `not_queued` per file. Changed content with an earlier ticket gets a new current-content ticket after any unseen findings are delivered; the worker marks an old pending ticket stale at start. Timeout returns exit 0 with `done: false`, `reason: wait_timeout`; wait again. With no live worker for the run the join first starts the run's worker (B826); only when that start fails does it return exit 3 with `status: worker_down` (plus `start_error` and `fix`), always `done: false`, even with completed markers; print the FAILED sentinel. An unreadable scope, ticket or completion marker refuses (exit 1). `done: true` means reviews finished or findings were delivered, not approved: inspect the tickets with `--wait` and fix findings. The close still checks signed approvals independently.

Each file's `outcome` is `approved`, `findings`, `stopped`, `split_required` or `unavailable` from its completion marker, and `null` while `pending` or `not_queued`; a live join queues an owned changed file even if it has no earlier ticket. A `split_required` outcome returns `done: false`, `reason: split_required` and `next` naming the file: the owner raises `review.budgets`, runs `run reload`, then runs `review-file <path> --fresh`.

When a stopped review has findings and the file's current content in the block tree differs
from the stopped review's hash, the join automatically queues a fresh full review at round 1.
It uses the same ticket path as an explicit reopen, writes a signed `review.reopened` row with
`by: auto` and reason `auto-requeue: content changed after stopped review`, and prints one
`auto-requeue <file>: … (ticket <id>)` line on stderr before waiting for the new ticket.
Repeated joins reuse that attempt. A signed review after the automatic restart clears earlier
cap findings; its own findings still count. Unchanged content, fully waived findings, and a file owned
by another open block do not trigger a restart. A waiver of old findings still cannot approve
new bytes. `block land` uses this join before its gates and close. Direct `block close`
also queues changed stopped findings and waits for their new tickets before checking reviews.

`review.exclude` skips generated lock files, including those in scaffolding archives, and Go vendor trees at any depth by default. A Go vendor tree is a `vendor/` directory with a regular `modules.txt` file; a directory merely named `vendor` remains reviewable. Enqueue detects the marker in the checkout being reviewed. A project list replaces the defaults; `[]` disables exclusions. Its repo-relative globs use the ownership matcher (`*`, `?`, `**`, `{a,b}`). Watch and enqueue skip matching files; `review-file <file>` prints `not reviewed (review.exclude <rule>): <file>` and exits 0 without a ticket. The block join lists them with status `excluded` and can finish without their reviews. Ownership, proof and every other close check still apply.

For excluded `package-lock.json` and `npm-shrinkwrap.json`, close parses the JSON and requires every `packages.*.resolved` URL to use HTTPS on a host in `review.lockfile_registries` (default `["registry.npmjs.org"]`), with nonempty `integrity` on each resolved package. Entries with `link: true` or no `resolved` are allowed. Invalid locks refuse `lockfile <file>: <detail>`. Other lock formats receive no safety check. A passing close prints the same `not reviewed` line and writes one signed `gate.review_excluded {block, file, content_hash, rule}` row per excluded file; refused closes write none.

With `review.file_loop: watch` (B104), commit each owned file after its tests are green and continue coding. Watch replaces per-file enqueueing. Before the completion sentinel, including fix rounds, run `code-forge review-file --wait-block <id> --run <r> [--max 90s]`, inspect finished tickets with `--wait <ticket>`, and fix findings. The worker watches the block worktree HEAD (otherwise repository HEAD) and reads owned content from git objects. Watch waits until a later tick sees the same HEAD after 15 seconds of quiet, or 120 seconds since the burst's first unqueued HEAD, then processes only the current HEAD with the same ticket ids as manual requests. Later commits of a file that already has a ticket of this block are held until `--wait-block`. If the last review found problems and the file changed blind, the join does not recheck it. It answers `status: findings` with that ticket and records delivery once. Read the findings with `review-file --wait <ticket>`, fix them, and the next join rechecks the latest content once. A file whose last review approved still queues its latest content at the join. A stopped file with changed content and unwaived findings restarts automatically as described above. Each held file writes one `watch.held {block, file, content_hash}` row per processed head. Older pending tickets are still marked `refused`, `reason: superseded`. A running ticket finishes for its old hash, which cannot approve newer bytes; `--wait-block` joins the current ticket per file. The join reruns a stale, unavailable or round-1 `split_required` review of the current content once. The file stays `pending` until that rerun finishes. No manual `--fresh` is needed. The retry is recorded per ticket across joins. If the rerun is stale again, later joins report `done`; `--wait <ticket>` shows that stale status. `--fresh` refuses a superseded marker; enqueueing that content again removes only its superseded marker so it can run, while a real result stays cached. `queue/watch/<block>.json` stores the last queued commit and pending HEAD; missing or unreadable state restarts at `base_sha` with idempotent tickets. A rewound tick queues nothing and drops the last queued and pending commits so the next tick restarts at `base_sha`. A `watch.skipped {block, reason}` row is written once per reason until a healthy head clears the skip reasons: `unreadable_head` (head, tree or objects cannot be read), `not_descendant` (head does not descend from the block base), `rewound` (head no longer descends from the pending or last queued commit), or `unowned_path` (unowned paths are ignored; owned paths still queue). A skip never fails the block. After a `watch.skipped` row, use `code-forge review-file <path> --block <id> --run <r>` when the file needs a manual review; use `code-forge review-file <fix file> --block <id> --run <r> --answers <ids> --of <source>` for a fix in another owned file that answers findings. Set watch before starting the worker. Without the `review.file_loop: watch` setting, the default `wait` loop performs no watch work or git calls.

The coder's turn ends with `===BLOCK <id> COMPLETE===` or `===BLOCK <id> FAILED: <reason>===`.
Nothing else counts as completion. The final report needs no `reviewed <path> ticket <id>` lines:
`block close` prints one for every file the review gate accepts (approved, waived or answered),
with the queue's ticket. The close prints the reviewed lines, then the `reviewed_by_waiver` lines,
then the `closed` line. With `--report`, a hand line that names another ticket prints
`WARN report ticket mismatch <path>` on stderr when the block closes, and the close goes on. A file
with a `review.waived` finding still gets a line; only a close with every review waived
(`--no-require-reviews`) or `review.external` prints none. The printed line has no `via`: `--json`
and the block's done file carry the lines as `reviewed: [{file, ticket, via}]`, with
`via: approved` for a file with a signed approval, `via: waiver` when at least one of its open
findings was waived (also when the others were answered), and `via: answered` when every one was
answered.

Two cases give a file the gate accepts no line. A file the gate accepts gets no line when the queue
cannot give its ticket (its content changed after the gate read it, or its path cannot be
resolved): the close prints `WARN no ticket for <path>`, or `WARN bad ticket for <path>` when the
ticket is not 24 lowercase hex characters. If the lines cannot be built at all, the close still goes
on, with no line and one `WARN reviewed lines unavailable: <message>`. Like the mismatch WARN, these
go to stderr and print only when the block closes; a refused close prints none of them. The close
refuses `coder report FAILED: no review-file ticket id for <files>` only when, under `--report`, a
file the review gate accepts has no reviewed line from the close and no hand line for it in the
report.

`block ready` and `block close` find review tickets by themselves (B405). Under `--report`, a
changed file with no `reviewed <path> ticket <id>` line, no reviewed line from the close and no
signed approval is credited by the latest done review-file ticket of the same run, block and file
whose content hash equals the file's current content: a queue ticket with a `.done` marker for a
real review (not stale, unavailable or refused). A ticket for older content, another block, or one
not done yet credits nothing, and the check still says
`coder report FAILED: no review-file ticket id for <files>`. Report ticket lines stay optional and
are still accepted. This credit only satisfies the report check; the review gate still decides
whether the current content is approved.

Block land gates run the Go selection above, through `{test_files}` or appended to a test
command without it. The suite wrapper keeps its sandbox and both leak checks for scoped runs.
The full suite runs in CI, or locally only with `gates run --run <r> --block <id> --full` or
with plain `code-forge gates run` (no run and no block).

`gates.extra.invariants` is refused. Earlier versions accepted it, but no engine ran its
script, so the check was skipped without a word. Config validation now rejects the key as
unknown, and `gates run` (with or without `--run`/`--block`, and inside `block land`) exits 2
before any gate runs, with one line: `gates.extra.invariants is not supported`. To run such a
script as a gate, add it to `gates.custom` as `{name, argv}` (B402). `code-forge config fix` (and
`code-forge upgrade`, run in the project folder) removes the key for you and keeps the rest of the file (B791).

### Block help

Every `block <verb>` accepts `--help` or `-h`, prints that verb's usage and exits 0 without
reading run state, prompting or writing anything, even when other required arguments are absent.

### Block acceptance and dependencies

For `block open` and `block amend-acceptance`, `--acceptance <file>` reads a JSON/YAML list of
`{clause, tests}` objects. `tests` is a nonempty list of test ids, for example:

```yaml
- clause: The command prints its usage and exits successfully
  tests: [test/cli/verb-help.test.mjs]
```

The equivalent JSON is `[{"clause":"The command prints its usage and exits successfully","tests":["test/cli/verb-help.test.mjs"]}]`.
Device checks may instead use `{clause, kind: human_check}` without `tests`. A `human_check` clause may also carry `waits_for: "<text>"`, what the human must check (for example `device test on iPhone`); it must be a non-empty string and only `human_check` clauses may have it (`bad-acceptance` otherwise, at `block open` and `block amend-acceptance`). Acceptance files without it behave as before.
For `block open`, `--brief <file>` must name a file inside the repository; it cannot be inline
brief text or a file outside the repo.

The human can correct an open block's snapshotted clauses with `code-forge block amend-acceptance <id> --run <r> --acceptance <file> --reason <text>`. Both terminals and confirmation are required; there is no `--yes`, and an active autopilot grant refuses it. The file follows the same rules as `block open`; invalid or unchanged lists write nothing. One signed `block.acceptance_amended` row records the old and new hashes and the reason. Earlier reviews no longer count, and the next review request or watch tick reviews the new clauses. Coders never run this verb.

UI acceptance may include `kind: human_check` clauses without tests, recorded as `human_checks`. After all code gates pass, `block close` leaves such a block `awaiting_human_check`, prints every check and the next command, and delays its done signal. Status and report list the waiting ids, and `run end` refuses until the human checks the device and types `code-forge block human-pass <id> --run <r> --note "<device check note>" [--proof <existing-path>]` in a terminal, or stops the block. The note is required; `--proof` is optional, and when it is given the path must exist. When omitted, the row records `proof: null`. Human pass records a signed human row and closes it; there is no `--yes`, and an active autopilot grant refuses the verb.

The run's human-check ledger lists every open `human_check` clause of every block that is not stopped: `code-forge run human-checks list --run <r> [--json]` prints each as block, clause id, check text, `waits_for` and the block's `opened_at` (JSON: `{run, open: [{block, clause, check, waits_for, opened_at}]}`). The clause id is `C<n>`, the clause's 1-based place in the block's acceptance list. The open side comes from the run record, so runs opened before this ledger existed list their checks too; the cleared side is signed rows in the run's ledger, so only rows that verify with the run key count: a `block.human_pass` row clears every check it names, and `code-forge run human-checks clear --run <r> --block <id> --clause <C<n>> --note <text> [--json]` clears one clause with a signed `human_check.cleared` row (`block`, `clause`, `check`, `waits_for`, `note`, `by: human`). Clear is the owner's verb, guarded like `block human-pass`: it asks at a terminal (there is no `--yes`), refuses while an autopilot grant is active, refuses a clause that is not open (`human-check-not-open`) and needs an active run. It does not change the block's status; a block awaiting its human check still closes with `block human-pass`. Under an active autopilot grant that allows `human-pass:deferred` (B632, Go engine), `block open` accepts `human_check` clauses, and a block whose every other close gate passes closes as `closed_deferred_human` instead of `awaiting_human_check`: one signed `autopilot.decision` row (`scope`, `block`, `clauses` with `clause`, `check` and `waits_for`, the distinct `waits_for` list) takes the place of `block.awaiting_human_check`, the close prints each deferred check with the owner's `run human-checks clear` command (JSON: `decision_id` and `deferred_human_checks`), and the done signal is written. The clauses stay open: `run human-checks list` marks each `deferred (block closed_deferred_human)` (JSON `"deferred": true`), the binnacle shows one owner line per deferred block, `block ready` names the status, and the block lands, rebases and satisfies `--after` like a closed block. When `run human-checks clear` clears the last open clause of a deferred block, the block becomes `closed` with one more signed row, `block.human_checks_cleared` (`block`, `status: closed`, `by: human`); the text adds `block <id> closed (its last deferred human check is cleared)` and the JSON `"block_status": "closed"`. Without the scope, or with it denied, the close is `awaiting_human_check` as before, and any other blocker still blocks.

The open human checks are the run's final gate (B633, Go engine). `code-forge run end --run <r> [--json]` refuses (exit 1, no record change, no row) while the run has an open `human_check` clause of a block past `open`: a `closed_deferred_human` block (deferred), an `awaiting_human_check` block (awaiting) or a `closed` block whose check has no verified clear row. The refusal names each check and its clear command:

```text
run end: run r-1 has 1 open human check(s); it cannot end until each is cleared:
  B1 C2 "screen looks right" (deferred; waits for: device test on iPhone)
    code-forge run human-checks clear --run r-1 --block B1 --clause C2 --note "<what you checked>"
```

With `--json`, stdout is `{run, ended: false, refused: "human-checks-open", open: [{block, clause, check, waits_for, opened_at, state, clear}]}` and stderr keeps the first line; a run end that succeeds prints `{run, ended: true, ended_at}`. A block still `open` gets the `still has open blocks` refusal, which names the next step (`stop or close each first: code-forge block stop <id> --run <r>`); with `--json` it is one stdout line `{ok: false, error, next}` with that command as `next` (B881), and a stopped block's checks are not open. The autopilot binnacle never reads ready while such a check is open: its status table adds a `Human checks` row (`<n> open, so the run cannot end: <block> <clause>, ...`), and a `closed` block with an open check reads `Closed, but <n> human check(s) open; not ready`, with the clear command as its owner action instead of `Mark block <id> ready and merge it`. With every check cleared, `run end` and the binnacle are as before.

For design first, give the design block an acceptance clause such as `{clause: "Owner approves the design", kind: human_check, approval: design}`. Open it, finish its work and pass its code gates, then close it. The owner approves in their terminal before code blocks open:

```sh
code-forge block open DESIGN --run <r> --level L1 --kind docs --owned docs/design.md --acceptance design.acc.yml
# Finish the design and pass its code gates, then:
code-forge block close DESIGN --run <r>
# The owner checks the design and runs this in their terminal:
code-forge block human-pass DESIGN --run <r> --note "Design approved"
code-forge block open CODE --run <r> --level L2 --owned src/feature.mjs --acceptance code.acc.yml --after DESIGN
```

`--after <id> [<id> ...]` requires every named block in the same run to be `closed`. Under the run lock, open refuses with `after-not-done`, naming every blocker and its status (`open`, `awaiting_human_check`, `stopped`, or `not in run`), and creates no rows or worktree. With `--json`, it also prints `{block, event: "refused", code: "after-not-done", message}`. Naming the new block itself refuses with `bad-after`; duplicate ids are removed. The entry and `dispatch` row record `after: [ids]` only when supplied. A later attempt checks dependencies again only if that call supplies `--after`.

`--after-outcome <step> [<step> ...]` waits for pipeline step outcomes in the run's project root (the main checkout, never the block worktree). Each outcome must exist, have status `approved`, and pass `outcome check`. The flag is repeatable; duplicate step ids are removed. Missing or invalid pipelines and unknown step ids refuse with `bad-after-outcome`; an outcome that is not ready refuses with `outcome-not-ready`, naming the step and first problem. Both refusals exit 1 and create no rows or worktree. With `--json`, stdout is `{block, event: "refused", code, message}`. On success, the entry and `dispatch` row record `after_outcome: [{step, sha256}]`, hashing the accepted outcome file's bytes. With both dependency flags, `--after` is checked first and both must pass. See [pipelines.md](pipelines.md) for an example.

### Small blocks and proof

Small changes can use `block open <id> --kind light`. A light block may change at most `light.max_files` owned files (default 5) and `light.max_lines` added plus removed lines (default 300). Its reviews go in one batch, and its gate runs only the block tests (`{test_files}` in the test command). If close refuses with `light-limits`, stop the attempt and open the same id again with `--kind code --attempt <n+1>`.

Red→green: each new or changed test must FAIL on the old code first (red), then PASS on the new code (green). A red caused by an import, compile or crash error proves nothing; the red must be an assertion failure.

The run lock is a directory next to the run record (`<run>.lock`), shared by the Go and Node verbs, with a 5 s wait. A Go verb writes `owner.json` (pid, process start token, verb) inside it while it holds the lock and removes both on release. A Go verb that waits on a lock whose owner process is gone (or whose pid now belongs to another process) breaks it once, prints `code-forge: broke stale run lock (pid N)` on stderr and takes it; a lock with no owner file (an older binary or a Node holder) is broken only when it is older than 10 minutes. A lock whose owner is alive is never broken. So a verb that crashes while holding the lock no longer blocks every later verb (B423).

### Checking progress

`code-forge status` (B64a) is how the orchestrator checks progress, instead of reading logs or
polling the coder's transcript. It is read-only: it writes no ledger row and no file beyond the
breadcrumb every verb writes, and it never takes the run lock, so it never blocks a worker or a
block verb (nor waits on them). It shows every run that is not ended of the current repository,
with one blank line between runs, in at most 10 lines per run.

- **Which runs**: runs of the current checkout, then runs of its other checkouts (the main
  checkout and linked worktrees). Each group is newest first.
- **Same project folder**: a project in a subfolder sees only that subfolder in other checkouts.
- **The mark**: line 1 of a run from another checkout ends with ` · worktree <workspace>`.
- **Hidden**: ended runs, other repositories, and workspaces that are gone or have no readable
  git folder.

A run with ten open blocks, two closed and one stopped:

```
run <run> · active · plan · spent $1.20+? of $5.00
B1 open L1 · openai/<model> · gate timeout (test) · findings 1
B2 attempt-2 L2 · - · gate pass · findings 0
B3 open L1 · - · gate none · findings 0
B4 open L1 · - · gate none · findings 0
B5 open L0 · - · gate none · findings 0
B6 open L1 · - · gate none · findings 0
B7 open L1 · - · gate none · findings 0
… +3 more blocks
closed 2 · stopped 1
```

- **Line 1**: the run, its status, its mode (`plan` or `brief`) and the spend: `run status`'s
  spent_usd with 2 decimals, followed by `+?` when at least one session has no known price (its
  cost is not in the sum), or `$?` alone when the ledger cannot be read. ` of $<budget>` shows
  only with `budget.usd` set.
- **One line per open or in-attempt block**, in block id order: its state (`open`, or
  `attempt-<n>`), its level, the model of its latest coder session row (`-` when the ledger names
  none), its last gate run and its open findings — the number of review findings the close gate
  (`checkBlockReviews`) would refuse today. The gate field is printed as `gate pass`, `gate fail
  (<gate>)` (the failing gate named by the last `gate.red` of that run), `gate timeout (<gate>)`
  (that gate exceeded its time limit; rerun with a higher timeout), `gate fail` (a failed run
  with no named gate) or `gate none` (no gate ran yet).
- **`… +<k> more blocks`** is the last block line when the blocks do not fit.
- **`closed <a> · stopped <b>`** shows only when either is non-zero. It is printed LAST, but it
  keeps its place in the 10-line cap ahead of block lines: when the lines do not fit, block lines
  are dropped first, never this one.

With no such run it prints `no active run` (exit 0). `--run <run>` shows that run, even ended; an
unknown run exits 1 (`status: no run record for <run>`), and a usage error (an unknown flag, an
argument) exits 2. `--json` prints exactly one line, `{"runs":[{run_id, status, mode, spent_usd,
unknown_usd_sessions, budget_usd, blocks: [{id, state, level, model, gate: {result, name},
findings}], more, closed, stopped}]}`, with every open block (no cap) and `more` always 0;
`gate.result` is `pass`, `fail` or `none`, and `gate.name` is the failing gate's name, or null for
`pass`, for `none` and for a fail with no named gate; `spent_usd` and `unknown_usd_sessions` are
null when the ledger cannot be read. A run from another checkout also has a last key
`worktree`, its workspace path. Transcript and diff text are never printed.

Without `--run`, an ended run or another project's run usually costs only a short read of the start
of its record. A record that cannot be read is left out and named on stderr
(`warning: run <run>: its record cannot be read (<cause>); status leaves it out`), unless its start
already shows that it is ended or belongs to another project; the exit code stays the same.

Every block verb also takes `--json`. On success stdout is exactly one line,
`{"block":<id>,"event":<event>,…}`:

| Verb | `event` | Other fields |
|---|---|---|
| `open` | `open` | `level`, `asked`, `source` (`flag`, `rules` or `autopilot`), `kind`, `attempt`, `base_sha` (full), `tests` (count), `worktree` (`{path, branch, reused}` or null), `brief` (the pointer or null) |
| `attempt` | `attempt` | `attempt` |
| `rebase` | `rebased` | `old_base`, `new_base` |
| `claim` | `claimed` | `path` |
| `close` | `closed` | `status`, `reason`, `close_event` (or null); when a file passed as reviewed by waiver also `reviewed_by_waiver` (`[{file, content_hash, status, findings, by}]`); with `--remove-worktree` also `worktree` (`{removed, path, branch}`; a block with no worktree refuses `--remove-worktree` as a usage error, exit 2); with `hooks.on_block_end` set also `done_file` when the close ended the block (closed or stopped) — see [When a block ends](#when-a-block-ends-the-done-file-and-the-hook) |
| `stop` | `stopped` | none; with `hooks.on_block_end` set, `done_file` |
| `waive` | `waived` | `finding`, `file`, `by` |

On failure the exit code and stderr are unchanged. A close the gate refused prints
`{"block":<id>,"ok":false,"reason":<text>}`; every other refusal (a usage error, a block not
open, a cancelled `--no-require-reviews`, a failed worktree removal) prints one line
`{"ok":false,"error":<the stderr text>,"next":<command or null>}` (B872, for every verb's
`--json`). Without `--json` the output
is byte-identical to before.

### When a block ends: the done file and the hook

A block ends when `block close` closes it, when `block close` stops it (a pin event or
`ledger.tamper`), or with `block stop` (B64b). Every end writes `<run root>/blocks/<id>.done.json`
— the run root here is the run's state folder, `~/.code-forge/runs/<run>/`, next to the run record
(never the temp folder that holds the context packs) — after the end's ledger rows, atomically (a
temp file in the same folder, then a rename); a later end of the same block overwrites it. Its
absolute path is in the hook's `CODE_FORGE_DONE_FILE` and in `done_file` of `close --json` and
`stop --json` (with the hook set). A close:

```json
{"block":"B1","run_id":"r1","status":"closed","event":"block.close","reason":null,"commit":"<sha>","spent_usd":1.25,"unknown_usd_sessions":0,"findings":0,"at":"<iso time>"}
```

A `block stop`:

```json
{"block":"B2","run_id":"r1","status":"stopped","event":"block.stop","reason":"not needed","commit":"<sha>","spent_usd":0.25,"unknown_usd_sessions":1,"findings":1,"at":"<iso time>"}
```

- `status` is `closed` or `stopped`.
- `event` is `block.close` for a close that closed the block, `block.stop` for `block stop`, and
  the close's own event (`worker.replaced`, `ledger.tamper`, …) for a close that stopped it.
- `reason` is null for a plain close; otherwise the stop reason, redacted.
- `commit` is HEAD of the block's worktree, else of the repository; null when it cannot be read.
- `spent_usd` and `unknown_usd_sessions` come from the block's own ledger rows, computed as
  `code-forge status` does; both null when the ledger cannot be read.
- `findings` is the count of open review findings, as `code-forge status` counts them; null when
  the ledger cannot be read or the count fails.

The file never holds transcript text, diff text or secrets. If it cannot be written, the result,
exit code and stdout stay the same (with the hook set, `done_file` is then null) and stderr adds
`warning: done file not written: <reason>`.

The owner can also set a command that runs at every block end:

```yaml
hooks:
  on_block_end:
    argv: [osascript, -e, 'display notification "block done"']
    timeout_s: 60     # 1–600, default 60
```

It is read from the run's config snapshot and fixed for the run (`run reload` refuses a change).
It runs once per end, after the done file and outside the run lock: no shell, cwd = the repository
top level, stdin closed, output discarded, and its process group killed at `timeout_s`. Its env adds
`CODE_FORGE_RUN`, `CODE_FORGE_BLOCK`, `CODE_FORGE_BLOCK_STATUS` and `CODE_FORGE_DONE_FILE` (the
empty string when the done file was not written). It runs even when a later step of the verb
(`--remove-worktree`) fails. One signed
`hook.ran {block, hook, argv0, exit, signal, timed_out, duration_ms}` row per block end records it,
also when the hook fails, times out or is not found (`argv0` is the basename only; `exit` is null
unless the hook exited; `signal` names the killing signal, `SIGKILL` on a timeout, else null).
A hook that does not exit 0 only warns, in one of these forms:
`warning: on_block_end hook exit N`, `… timed out`, `… not found` (argv[0] does not exist),
`… signal <NAME>`, or `… failed to start (<error code>)` (any other spawn error, a missing
repository folder included). If the `hook.ran` row itself cannot be written, stderr adds one more
line, `warning: on_block_end hook row not written (<error code>)` — an error code only, never
message text. With the hook set, `close --json` and `stop --json` add `done_file`
(the absolute path, or null when it was not written); without it, nothing changes (no hook, no row,
the same output). The hook runs outside coders. `.code-forge.yml` is non-ownable (the same
guard as `review.external.required`) with the hook set — also when `hooks.on_block_end` is the
only key that guards it — and the close gate flags a coder transcript line that runs the hook (its
argv[0] basename plus argv[1] when present and not blank, both trimmed; argv[1] is one literal
token even with spaces inside, so such an argv[1] never matches a transcript line, which is split
on spaces) as `rule_break … code-forge-on-block-end-hook`. The orchestrator waits for the done file or the hook
instead of polling. A done file from an earlier end of the same block stays after a reopen, so it
counts only when its `at` is later than the current dispatch; if no fresh done file appears by the
time the coder agent reports, the orchestrator runs `code-forge status` once.

### The context pack

With a top-level `context` key in `.code-forge.yml` (B63a), every coder task carries the same
project rules, lessons and commands:

```yaml
context:
  rules: [CLAUDE.md, docs/conventions.md]   # paths relative to the repository root, in order
  skills: [skills/project/SKILL.md, "skills/stacks/**/SKILL.md"] # exact paths, never text
  lessons: docs/lessons.md                  # one file
  commands:                                 # argv lists, each optional; never run by code-forge
    build: [npm, run, build]
    test: [npm, test]
    lint: [npm, run, lint]
    format: [npm, run, format]
  max_lines: 300                            # default 300, at least 20
```

`code-forge context pack --run <run> --block <id>` writes `<run root>/context/<id>.md`:

- a header: run, block, level, owned files, test files (from `--tests`) and, for a worktree
  block, its path and branch;
- the commands, as argv text in POSIX shell quoting (a token with anything but letters, digits
  and `_@%+=:,./-` is single-quoted, an embedded `'` written `'\''`, and an empty token shown as
  `''` — though the config refuses an empty token), so a pasted line expands nothing; each line
  goes through the same secret redaction as the rules and lessons. A control character (a newline
  included) in a token, a rules or lessons path, or an owned or test file name is refused ("contains
  a control character"), so no value can forge a line of the pack;
- selected skill paths (see [matching rules](coder-inputs.md#skill-paths-b1033)), then each rules file and the lessons file, each headed by its path (an empty or whitespace-only file
  gives its heading alone).

The header also carries generated rule sections: the forbidden list, `## git rules (code-forge)`
(B797) and `## test budget (code-forge)` (B923): run only the test names you add or change
(`go test <pkg> -run '^(TestA|TestB)$' -count=1 -p N`), no package-wide, full-suite or stress
(`-count=N`) runs unless the owner asks; GitHub CI is the full gate. N is
`gates.coder_test_parallel` (default 2). `code-forge spawn --role coder --block <id>` adds the same
rule to the coder prompt as one `Test budget (code-forge):` line.

Over `max_lines` the lessons are cut first, then the rules files from the last one backwards; each
cut section ends in `[cut: N lines dropped]`. The header, commands and skill paths are never cut; skill paths count against the same cap, and a header plus paths that cannot fit is a context error. It prints
the path and `tokens ~<n>` (bytes / 4, as for review packets), or with `--json` one line
`{"path":…,"tokens":…,"lines":…,"cut":…,"sha256":…}`. A new pack writes a signed `context.pack`
row with the fields `{block, path, sha256, tokens, lines, cut}`. A second pack with the same
content writes no row and prints the same output: the check is against the block's last
`context.pack` row (same sha256 and path). The ledger is read before anything is written. The new
text goes to a temp file, the row is appended, and only then is the file renamed into place: a row
that cannot be appended removes the temp file and leaves an earlier pack as it was (exit 1,
"nothing was written"); a rename that fails after the row says the row was already written.

Coders may run `context pack` themselves; `.code-forge.yml` stays non-ownable, so a coder cannot
change what goes into it.

Rules and lessons are always read from the main tree, never from a block worktree. A missing file,
an absolute path, a `..` segment or a symlink that leads out of the repository is refused (exit 1,
naming the key and the path; a broken symlink is judged by where it points: outside is refused as
outside, inside as missing), and so is a config without `context` or with a bad `context` value;
nothing is written then. A file name that merely starts with `..` (`..notes.md`) is inside.

The review packets carry the same rules and lessons in their project-rules slot (at most 60 lines,
the rules first, then `### lessons`, trimmed together under that one cap), read from the main tree
when the ticket is reviewed. A rules or lessons file that is missing, outside the repository or
unreadable at that moment makes the ticket `unavailable` with `reason: context-unreadable` (see
the review results below); the result's `message` and the `review` line name the key, the path and
why (B1196). `review --staged` (the pre-commit hook) reviews an index snapshot: it copies each
rules or lessons file the index does not hold (git-ignored or untracked) from the main tree into
that snapshot, and the files' bytes are part of its pass-cache key. Without a `context` key the
packets are exactly as before.

`context` is not authority: code-forge reads the live config for it, not the copy fixed at
`run start`, and `run reload` accepts a change to it (the next review ticket uses it; the next
`context pack` reads the live config directly). The pack's run root still comes from the run's own
snapshot (`tmp.root` is fixed for the run).

### One worktree per block

With `proof.isolation: worktree` (B62a), each block gets its own git worktree on its own branch.
`block open` runs `git worktree add <dir>/<block> -b <branch> <base>` before the block is recorded:

- The tree goes in `proof.worktree.dir`, resolved from the repository top level. The default is
  `../<repo-name>-worktrees.noindex` on macOS and `../<repo-name>-worktrees` elsewhere, beside the
  repository; `<repo-name>` is replaced with the basename of the repository top level. Spotlight
  skips the `.noindex` directory. First use of the macOS default creates a missing
  `.metadata_never_index` marker without overwriting one. Other platforms, explicit directories,
  and retained old directories are unchanged.
- The branch is `proof.worktree.branch`, default `forge/{run}/{block}`. Only `{run}` and `{block}`
  are filled in, and git must accept the name.
- The tree starts from `proof.worktree.base`, else the block's base.

An existing run with worktrees in the old default directory keeps using it for new blocks;
each block keeps its recorded path. To migrate, finish or end the runs, then
`mv ../<repo-name>-worktrees ../<repo-name>-worktrees.noindex`, or remove the old folder when no
longer needed. Never move live worktrees. macOS `doctor` warns about an effective worktree
directory outside `.noindex`. Temp packets stay in `$TMPDIR/code-forge/…`: the default macOS
`$TMPDIR` under `/private/var/folders` is already excluded from Spotlight indexing.

The block records `worktree {path, branch, base_sha}`, and a signed `worktree.created` row comes
before `dispatch`. The open prints `worktree <path> · branch <branch>`. If the tree cannot be made, the
open is refused and nothing is recorded:
- the branch already exists (checked again just before the tree is made, so a branch made in
  between is refused, never deleted),
- something is already at the path,
- the base is not a commit,
- the name or the block id is invalid, or
- `git worktree add` fails (a branch it made is deleted again).

If the open fails after the tree was made, the tree and the branch it made are removed again.

A re-open with `--attempt` reuses the same tree and branch, and the block keeps the tree's base; a
`--base` naming another commit is refused. For an open worktree block, `block rebase <id> --run <run>`
rebases its branch onto its recorded base branch's head and updates both recorded bases. Commit or
clean the tree first. The rebase replays first and refuses only a real conflict (B431): when main
changed owned files, the block's commits are still replayed onto the new head. On a clean replay the
base moves, the signed `block.rebase` row lists those files as `upstream_owned`, the plain output adds
`upstream_owned: <files>` and each changed owned file is queued for review again; no human verb is
needed. A real conflict (main and the block changed the same lines) restores the old head and refuses
with one line, `rebase-conflict: block <id>: replay conflicts in: <files>; nothing changed: …`; rebase
the block worktree onto its base branch by hand (`git rebase <branch>`), resolve those files, then
run `block rebase` again: the block's commits then replay cleanly. `CHANGELOG.md` has one extra rule: when
main and the block only added lines (none removed or changed), the replay keeps both, main's lines
first; a removed or changed line in the conflicted region stays a `rebase-conflict`. A repository
`.gitattributes` with `CHANGELOG.md merge=union` does not bring back a line the block removed: the
replay turns git's union driver off and keeps union only for other files marked `merge=union`. The
same rules apply to `review-file --rebase-check`, `block rebase --accept-landed` (a commit outside
the run's closed blocks is named `upstream_owned` instead of refused) and the rebase of each block in
a batch `block land`. Run the gates again after rebasing: earlier green rows no
longer satisfy close. With an opted-in run snapshot (`rebase.approved_binary_sources` non-empty) and an active signed
`rebase:accept-identical` grant, `block rebase <id> --run <r> --accept-identical <file> --source <path-or-ref:path>`
can clear one changed owned binary without a terminal: its bytes must equal a configured approved
source file or a regular blob on the recorded base branch. A mismatch refuses without recording
clearance; text stays on re-review. A signed `rebase.accepted` row names autopilot, the grant,
source and both SHA-256 hashes. The setting cannot change by reload or temporary approval.
A block without a recorded base branch cannot rebase. A tree that is gone (removed,
or its directory deleted by hand) is added back at the same path on the same branch; a tree left on
another branch or a detached HEAD refuses the re-open.

For a closed candidate that has not landed, after rebasing its checkout onto the newer main,
run `block rebase <id> --run <run>` (or `--head <new-base>`). This moves the recorded base to
the recorded base branch's tip by default, without an owner verb. The new base must be an
ancestor of that branch and already contained in the checkout; every commit in the old-to-new
range is therefore reachable from main, including commits touching owned files. The signed
`block.rebase` row records both bases, `upstream_owned`, `by: agent` and `reason: landed-on-main`.
Only owned files main touched become stale and are queued for fresh review, even when their
bytes are unchanged; other approvals stay valid. Main's other changes fall outside the new
block diff, so close and land no longer call them `unowned_change`. Landed and stopped blocks
cannot use this path. Open blocks keep the replay paths above. Run the gates again before land.

In a worktree of code-forge itself (a tree with `native/go.mod` and `scripts/cf-release.sh`; B760), a
`block rebase` that moves the tree's HEAD across a change to `native/**` (or, in an older tree,
`scripts/build-native.mjs`) then rebuilds the tree's native binary in Go, as
`sh scripts/cf-release.sh build-native --host` does (B408, B575), because the tree's
`./bin/code-forge` runs that binary. A failed build exits 1 with one line naming `native-rebuild-failed`;
the rebase stands, and the line gives the command to rebuild by hand.

`block open <id> --attempt N` (N > 1) restores paths from the block's earlier signed
`block claim` rows alongside `--owned`. `block attempt` keeps those claims too. Both print
`kept claims: <n>`; a retry does not require claiming those paths again.

Two open blocks that each have a worktree, at different paths, may own the same path. A block without one is checked
against every other open block as before. `block close <id> --run <run> --remove-worktree` removes
the tree after a successful close with `git worktree remove` (never `--force`) and keeps the branch.
It writes a signed `worktree.removed` row. A tree whose directory was already deleted by hand
refuses the close itself (see below). A tree with uncommitted or untracked files stays where it
is, with a `worktree.remove_failed` row and exit 1, and the block stays closed. Without the flag the
tree stays. Coders may not use the flag. code-forge pushes only when `block land` is told to
(`--push` or `land.push`, below), and never deletes a branch except one a failed open made itself.

`code-forge block land <id> --run <run> --report <file> --transcript <file> [--max <dur>] [--merge] [--no-merge-gate] [--push] [--watch-ci] [--json]`
joins the block's reviews and, at the same time, runs `gates run --run <run> --block <id> --changed`
in its recorded worktree. When the tree changes during the join, the gates run again. Land closes
only when the join is clean and the gates pass. When both fail, one stop message names both.
A finding or a gate timeout stops the gate process group, and land never closes or merges.
Then it runs the normal close checks with the report and transcript. It stops at the first
failure with exit 1, the step, findings or gate output or close refusal, and the next command.
A close awaiting a human check also stops before merging. Each land, pass or stop, writes one
signed `land.timing` row with `join_ms`, `gates_ms` and `merge_gate_ms` (null without a merge
gate). A reused merge gate also records `merge_gate_reused: true` and the full tree id in
`merge_gate_tree`. Per-gate times stay in `gate.done`.

`--max` sets the total review wait, defaulting to `30m` (also accepts `90s` or `1500ms`).
Land makes up to three join attempts while a held findings round remains open, sharing that
deadline across attempts. Completed findings stop the land. When the wait expires, land stops
at `join` with `wait_timeout` and a `next:` land command with a larger `--max`.

Before joining, land automatically claims changed paths outside the block's ownership, queues
their reviews in the block worktree, and waits. `block close --auto-claim` does the same;
plain close still refuses unowned changes. Each auto-claim prints one line and writes the
normal signed claim row with `auto: true` and reason `auto-claim: changed outside owned files`.
Findings stop the operation. A path owned or claimed by another open block refuses with
`unowned_change` naming that block, even when the blocks have separate worktrees.
Paths under `.git/` or `.code-forge/`, and paths outside the repository, are never auto-claimed.

With `--merge`, after the block closes, land creates a temporary detached worktree at the current
base branch HEAD under the run's worktree root. It merges the block branch there with
`git merge --no-ff --no-edit`. The main checkout must be clean and on the recorded base branch.
The block worktree must be clean too.

The Go engine can reuse a green full gate run for this exact merged Git tree. The saved evidence
must match the resolved gate configuration and environment (its Node slot is `none` since B690d). The full run must
include a test gate that ran and passed. Partial, skipped, cancelled, timed-out or flaky results
cannot authorize reuse. Old stamps that do not bind the exact tree cannot authorize it either.
Reuse prints `merge gate: reused green full suite on tree <tree-id>` with a 12-character tree id.
When the block's own last gate (the `--changed` gate land just ran, or an earlier one) ran green on
a clean tree that equals the merged tree, and it ran every configured gate and every test file
the merge selection below would pick (or the full suite), the merge gate runs nothing and prints
`merge gate: reused green gate on tree <tree-id> (gate_reused)`; `land.timing` and the `--json`
`landed` event carry `merge_gate_reason: "gate_reused"` (B393). A block on an older base merges
into a new tree, so its merge gate still runs.

Otherwise, land runs the configured gates in the trial with the Go selection above, taken from
what the merge changed (`HEAD^1..HEAD` of the trial) and the block's tests and owned files; it
never runs the full suite (B404). A test command without `{test_files}` gets the selected
files appended as its last arguments, the same as `gates run --changed`; it never runs
unscoped. A passing run prints
`merge gate: scoped tests passed (<n> files, <reason>, <s>s)`; with nothing selected it prints
`merge gate: no test selected (<reason>); test gate skipped`. A merge with no test command
still refuses with `test gate unavailable: configure gates.test before merging`.
A red suite or conflict stops at `merge-gate`. It names the first ten failing TAP tests
(or gate diagnostics) or the conflict files, and prints a `next:` action.
Before join, gates and close, `block land --merge` merges the block's head into the base branch in
memory; a conflict land cannot resolve (with `land.auto_resolve: false`, every conflict) stops there with `merge conflict with <base> found before
close; the block stays open and main is unchanged: <file> (<kind>), ...`, a signed `land.conflict`
row and `next: code-forge block rebase <id> --run <run>` (B814), so no close row is written.
A merge conflict whose files are all append-only is resolved by land itself (B795,
`land.auto_resolve`, default on), in the trial merge and again in the merge into main, which must
give the tree the merge gate checked: `CHANGELOG.md` keeps main's lines, then the block's new ones,
one `### Kind` heading per kind and no repeated entry; a file in `land.auto_resolve.tables`
(default `docs/native-engine.md`) merges row by row, and a row both sides only added sentences to
keeps both sets, main's first (B890); a `land.auto_resolve.generated` file keeps
main's copy and its argv runs again (code-forge's own `.code-forge.yml` lists
`docs/reference/commands.md`, `commands.json` and `config.md` with their generators, B815). A merge git finishes without a conflict that
would repeat a `### Kind` heading in `CHANGELOG.md`'s `[Unreleased]` is folded into one heading per
kind, every line kept, before the merge commit (B813). The two cases that dropped blocks from the 2026-11-19 batch (B800's `### Added` onto a train that already had one, and B877 and B870 each appending a sentence to the `gates run` row) are kept as fixtures: both sides land, one heading per kind (B936). A batch rebase and `block rebase` replay only the block's own commits: one main already has by patch-id (an earlier block's commit the branch carried) is dropped, and the merge-tree precheck checks the same replay; a `land.auto_resolve.generated` file both blocks added or changed is run again in the rebase instead of parking the block (B938). Land prints `merge: resolved append-only conflicts: <files>`
and writes a signed `land.resolved` row. Any other conflict aborts the merge, so main is unchanged,
and stops with `merge conflict land cannot resolve by itself; main is unchanged: <file> (<kind>), ...`
and `next: git -C <main> merge --no-ff --no-edit -- <branch>`; a signed `land.conflict` row lists
the files with their kinds and the next step.
Land removes the temporary worktree on success or failure. It checks that both merge parents
and the main checkout stayed unchanged before the real merge. A failed check leaves main unmerged.
`gates.merge_gate` defaults to `true` in the run config. Setting it to `false`, or passing
`--no-merge-gate`, skips the merged-suite check and prints a warning.
It never forces or switches main's branch. Success ends with
`block <id> landed`. Without `--merge`, it closes and prints `block <id> closed; merge: <cmd>`
without changing the base branch, plus a hint that the merge gate runs only with `--merge`.

`code-forge block land <id> <id>... --run <run>` lands several closed blocks as one batch, in the
given order. Before any rebase or gate, land checks every block with `git merge-tree --write-tree`
against the running result of the blocks before it (B397). A block that would conflict is parked:
land prints `block <id> parked: block_rebase_conflict (<files>)` (`--json`: `event: parked`,
`reason: block_rebase_conflict`, `files`), runs no gate for it and leaves its branch as it was; the
other blocks go on and the signed `land.batch` row lists it under `parked`. The precheck and each
rebase resolve the append-only kinds above by themselves (B795); a parked block also prints
`next: git -C <block tree> rebase <base>` (`--json`: `conflicts` with each file's kind, and `next`)
and writes a signed `land.conflict` row. When every block
conflicts, nothing lands and land exits 1 naming each block and its files.
Each block is rebased onto the trial merge of the blocks before it. Every block
runs its own changed gates with the Go selection above (`gate.done`). Then the merge gate runs once
on the merged trial tree with the selection for the union of the batch: the blocks' tests, owned
files and every path the batch changed. It prints
`merge gate: <n> selected test files (<reason>, <batch reason>)`, or
`merge gate: no test selected (<batch reason>); test gate skipped` and every block lands; it never
runs the full suite (B404). `--json` emits a `merge_gate` event. When the merge gate fails, land
tests trial prefixes to name the first failing block, lands only the blocks before it and prints
`block <id> not landed (after <culprit>)` for each later block. The batch reason is `go_only` when
no block owns or changes a Node product file (`src/**`, `bin/**`, `scripts/**/*.mjs` except
`scripts/build-native.mjs`, `package.json`, `package-lock.json`), else `node_product`; a `go_only`
batch whose selection holds `test/compat/go.test.mjs` runs it (B407). The signed `land.batch` row
records `merge_gate_reason`. A test command without `{test_files}` gets the selection appended
here too; it never runs unscoped.
In a Go project with package scope (B667), each block tests only its changed packages and their
importer packages (B723b). The merge
gate then runs ONE full `go test ./...` on the merged trial tree, before any push, unless
`land.require_ci: github` already proved the same tree green (B980). In that case it prints
`merge gate: tree <tree> is the tree green CI proved at <sha>; full suite skipped`
and reuses that result. Otherwise it prints
`merge gate: full go test suite once for the batch (B667)`; `--json` emits a `merge_gate` event
with `reason: full_suite`. A red full suite lands nothing and pushes nothing from the failing
part of the batch: land tests trial prefixes as above, and a prefix lands only after its own green
full suite.
A merge refusal leaves the block closed; correct the checkout
and use the displayed next command. `--json` emits one JSON line: `event: landed` or `closed`
and the merge command, or `event: refused` with `step`, `reason` and `next`.

**Main first: push and CI watch (B430).** Work belongs on `main`, so land can push it. With
`--push` (single block: together with `--merge`; a batch needs no `--merge`), or with
`land.push: true` in the run-start config, land runs `git push origin <base>` from the main
checkout after a successful merge and prints `pushed <sha> to origin/<base>`. A batch pushes once,
after it releases the block locks and the run lock, when at least one block landed. A rejected push
(the remote moved) keeps the local merge, stops at step `push`, queues one heal item of kind `land`
in `~/.code-forge/heal/<run>.jsonl` (B429 queue; `argv` = `block land <ids> --run <run> --merge
--push`, `cwd` = the main checkout), prints `heal: queued <id>` and exits 1. When every named block
has already landed and push is wanted, `block land` only pushes main, so `code-forge heal run` can
re-run that argv. Inside a heal retry (`CODE_FORGE_HEAL_RETRY` set) a failed push queues nothing
new; the heal runner updates its own item.
Land never fetches, rebases or force-pushes. `--watch-ci` (needs `--push` or `land.push`) then
starts `code-forge ci watch --sha <sha> --run <run>` as a detached child, logging to
`~/.code-forge/heal/ci-<sha>.log`, prints `ci watch: started for <sha>; log <path>` and returns at
once; land never waits for CI.

**One fix block for a red combined tip (B963).** When the batch merge gate is red on the
combined tip, `block land` reads every failing test of that suite (Go `--- FAIL` lines and
subtests, packages that failed to build, TAP `not ok` lines, the node spec summary), maps each
test to its suspect blocks (a block id in the test name, a changed file or Go package of a block,
else the bisect culprit, else every block of the batch) and records ONE found block of the run
(`autopilot found`, source `land`, severity `customer-breaking`: a red tip stops the run's own
lands, so the fix joins this run, not the B921 backlog). Its brief lists every failing test with its suspects and
each block's changed files, so one coder fixes all of them in one reviewed, gated block; nobody
hand-commits on the combined branch. The land prints `land: fix block <id> queued for the red
combined tip …` (JSON: a `fix_block` event). The same red seen again counts as that finding seen
again and queues no second block.

**Free disk (B961).** Before a land, a gates run or a run start, code-forge measures the free
disk where the project lives. Under twice `land.min_free_gb` (default 15) it removes Go build cache
files unused for 24 h (Go touches a cache file each time it uses it, so running builds keep
theirs); under `land.min_free_gb` it refuses with the next step and runs nothing. `doctor` has a
`free disk` row. `land.min_free_gb: 0` turns it off.

**Before main moves: local checks (B1278).** `land.local_checks` runs named shell
commands (`/bin/sh -c`) once on the merged tip in a temporary worktree, after the merge
gate, including when green CI lets that gate skip its suite. The working directory is the
repository root and `CODE_FORGE_LAND_TIP` is the full commit SHA that will reach main.
The run-start config snapshot controls the commands; omission runs nothing.

```yaml
land:
  local_checks:
    parallel: 2
    commands:
      - name: macos-shard-1
        run: sh scripts/ci-local.sh shard 1
```

At most `parallel` commands run at once (default 2, minimum 1). Give every command a
unique name using letters, digits, dots, underscores or hyphens, starting with a letter
or digit. Each command's output goes to
`<main checkout>/.code-forge/tmp/land-checks/<tip sha12>/<name>.log`.
The log starts empty for each command invocation and appends stdout and stderr
writes, preserving both streams when pipeline processes write concurrently.
Land prints `local check <name>: ok|FAIL exit=<n> <seconds>s log=<path>` or one
`local_check` JSON event per command. All commands must pass; a failure or land timeout
stops at `local-checks` with the failed names and logs, leaves main and the remote
unchanged, marks no block landed, and removes the temporary worktree.
This repository runs five macOS shards with `scripts/ci-local.sh` before land.
Shards 1 and 2 split the race set, then run plain tests; shard 5 includes the
other Go packages. CI uses all five on main and `ci-*` pushes and the two race halves on
reduced runs (B1320). Native parts use 3 processes on Linux race and 2 on macOS;
local macOS shards default to 2 (`TEST_PROCESSES=1` lowers it).
See [testing](testing.md#run-cmdcode-forge-native-in-shards) for the trial and command (B1321).

**After the merge: land.after (B960).** `land.after` (default `[]`) lists shell commands that
`block land` (single or batch) runs with `/bin/sh -c` in the main checkout, in order, after the
merge on main and before the push, for example `node scripts/build-native.mjs --host` and
`npm run -s docs-block -- stamp`. Their changes to tracked files are committed on main in one
commit, `land.after for <ids>: <commands>` (untracked files stay untracked), and the line
`land.after: ran <command>` / `land.after: committed <sha>` is printed. A command that fails stops
the land at step `after` (exit 1) with the command and its last output lines: main keeps the
merge, the later commands do not run and nothing is pushed. Every block a land merges gets one
signed `block.landed` row (`block`, `main`, `after`, `after_commit`), shown as **Block landed** in
the autopilot full log, with or without `land.after`.

**No big files (B986).** Land refuses commits that add a file over `land.max_file_mb` (default 5,
the B606 size limit of the main npm package; `0` turns it off). `block land` (single or batch)
stops at step `size` before the merge, main unchanged; a push (main with `--push`/`land.push`, and
the `land.require_ci` CI branch) checks the commits the remote does not have yet
(`git rev-list --objects <tip> --not --remotes=<remote>`) and refuses before anything is sent,
naming each file and its size and the fix (`git rm --cached <file>`, `.gitignore`, amend). A
refused main push keeps the local merge and queues no heal item: a retry would fail the same way.
The binaries a `go build` in `native/` writes are in `.gitignore`.

**Require green CI (B765).** Opt in with `land.require_ci: github` in the run-start config (default
`off`: nothing changes). Then `block land --merge` and a batch land merge a block only when GitHub
CI is green for the block branch's own tip sha. Before anything is merged or written (a batch: for
each block, before any rebase), land runs `gh run list --commit <sha> --limit 100 --json
databaseId,status,conclusion,name,event` with `gh` from `PATH` and its existing login (no new token; none
is printed); `land.ci_workflow: ci.yml` adds `--workflow ci.yml`. Each workflow passes, per event
that ran it (`push`, `pull_request`, …), when one of its completed runs for that event concluded
`success`, `skipped` or `neutral` (a rerun counts). A red `push` run is not covered by a green
`pull_request` run of the same sha (B956): the land needs every workflow to pass for every event
and names the red one as `CI (push)`. It prints `ci: tip <sha8> green (<n> runs)`. A red run, a failing `gh` call or no `gh` on
`PATH` stops the land at step `ci` with exit 1 (`--json`: `event: refused`, `step: ci`); nothing is
merged and no state is written. A red refusal names the failed jobs (`gh run view <id> --json jobs`)
and its next command is `gh run view <id> --log-failed`. **Docs-only tips (B1190).** A tip with no CI run yet, or with runs still going and none red, lands with no CI wait when every commit since its nearest first-parent ancestor with green CI (at most 20 commits back) changes docs files only; land prints `ci: CI for tip <sha8>: docs-only since green base <sha> (<n> commit(s), CI green on the base): <files>`. Docs files are `docs/**` except `docs/reference/`, root `*.md` and `skill/**/*.md` except `skill/scripts/`; a path with a `testdata`, `fixtures`, `golden`, `vendor` or `node_modules` folder never counts. The files must also pass the docs checks CI runs (the B690b no-project-names sweep; for `CHANGELOG.md` the `[Unreleased]` shape and no line added under a released version). Any other file, a failing docs check, a red tip or a red base keeps the rule above. `block open` treats a docs-only base on a green ancestor as green the same way and prints the same note with `base`.

Both batch land and single-block `block land --merge` skip the block's local test gate
when its tip is the sha CI proved green (B910, B979). Lint, types and format still run.
A batch waits for CI without holding block locks (B803). After a rebase makes a new sha,
the blocks before it can land first; the changed block waits for CI in the next round.
The CI-stopped block keeps its rebased tip and base when the preceding prefix lands,
including after a CI refusal, so a retry proves that same tip. Other unlanded
rebases are restored to their original tips and bases (B1007).
A tip that moves during the wait is refused at `ci`. A final check requires the proved
sha before main moves, and a batch's landed marker records it as `ci_sha` (B804).

Short network failures in CI reads retry three times in all, with backoff (B806).
PR creation and closure first check whether a failed request took effect before retrying,
so they do not create a second PR or close one twice (B981). Land finds old CI PRs past
the newest 200 with a `head:` search whenever that page is full, even if it has matches.
Results are combined by PR number so recent and older matches are kept. A full search page falls back to each exact
branch name with `gh pr list --head` (B805, B981).

**Newest base, rebase before CI (B942).** A new block with a worktree and no `--base` or `proof.worktree.base` starts from the newest base branch: `block open` fetches `origin <branch>` and takes the local tip when it contains origin's, or origin's tip (by sha; the local branch never moves) when it contains the local one. A repository without an origin, a detached HEAD or a fetch that fails keeps the local HEAD. Local and origin tips that diverged refuse with `base-diverged` and the `git log --left-right` next step; nothing is recorded. The context pack's git rules and a coder spawned with `--block` say: rebase on the newest base branch just before the CI push. `block ready` lists `stale_base` (fix `code-forge block rebase <id> --run <r> --accept-landed`) while the base branch moved past the block's base.

**Never build on a red base (B920).** Before anything is recorded, `block open` reads the CI of the base a new block builds on (`gh run list --commit <base>`, `--workflow <land.ci_workflow>` when set). With `land.require_ci: github` a red base refuses the open (exit 1, `base <sha8> CI is red (...)`, next `gh run view <id> --log-failed`), and so does a base with no CI run or with CI still running (next `code-forge ci watch --sha <base>`); fix main first or open on a green commit with `--base <sha>`. A red base whose only red jobs are macOS jobs that got no runner, plus the `test-times` failure they cause, counts as green when a valid signed local macOS proof for it exists; without one the refusal also names the `code-forge ci mac-proof` command (B1416). The proof also covers a base whose CI is still running only because macOS jobs wait for a machine (B1418). With the gate off a red base or a base with no run prints a `warning:` line and the open goes on; no `gh` on `PATH`, or a `gh` that cannot answer (no GitHub remote), says nothing. A review-only block opened by `review --staged` or the commit/push hooks skips this check when `CODE_FORGE_REVIEW_ONLY_BLOCK` equals the block id: it has no coder and builds nothing (B1392). A re-open keeps its worktree's base and is not checked again. `spawn --role coder --run <id> --block <id>` checks the block's recorded base the same way before the coder starts, since the base may have turned red after the open: with the gate on a red, unchecked or still-running base refuses the spawn (exit 1, `spawn: base ...`), with the gate off it warns (B982).

**No human between a rebase and green CI (B796).** With `land.require_ci: github`:

- A tip with no CI run and no open CI pull request at that tip is pushed, never forced, to
  `land.ci_remote` (default `origin`). When the tip fast-forwards the newest open CI branch
  (`<land.ci_branch_prefix><block>`, default prefix `ci-`, block id in lower case) it goes there and
  that PR updates. After a rebase it does not, so the tip goes to a new branch `ci-<block>-<n>` with
  a draft PR "Replaces #N (rebased onto <sha8>)", and each replaced PR is closed with "Replaced by
  #M". Output: `ci: pushed tip <sha8> to origin/ci-b7-2 over ssh`, `ci: opened draft PR #M for
  ci-b7-2`, `ci: closed #N (replaced by #M)`.
- The land then waits for CI on that exact sha up to `land.ci_wait` (default `30m`; `off` reads CI
  once). It polls with backoff (10 s doubling to 1 min) and prints one line a minute:
  `ci: waiting for tip <sha8> (running: CI), 3m10s of 30m0s`. Green lands; red refuses at once; at
  the limit it refuses with `tip <sha8> CI not green after 30m0s (...)` and next command the same
  `block land` call, so running it again resumes the wait. Nothing is merged before green.
  A job GitHub never starts is reported as no runner and started again at most twice; land keeps
  waiting within `land.ci_wait` (with `off`, it returns a waiting refusal).
- A push over SSH (the CI branch, and main with `--push` or `land.push`) that fails on SSH
  authentication (`communication with agent failed`, `Permission denied (publickey)`, ...) is retried
  once over HTTPS with the gh credential helper (`git -c credential.helper= -c
  credential.helper='!gh auth git-credential' push https://<host>/<path> ...`). It prints
  `push: origin over ssh failed (<reason>); retrying once over https with the gh credential helper`
  and `push: https push to <url> worked`. No token is printed.
- After the block lands, its open CI pull requests are closed with "Block <id> landed into <base> at
  <sha8>" (`ci: closed #M (block <id> landed)`); a failure there only warns.

An autopilot that runs `block land` gets all of this with no extra step.
A red run can still land when it is red only on known main reds: set `CODE_FORGE_CI_RED_BLOCKS` to
the comma-separated fix blocks and `land.ci_red_list` to a list file (relative to the main
checkout). Each line is `<block> <regexp>` (Go regexp, matched against a failing test name); blank
lines and `#` lines are skipped:

```
# known reds on main
B705 ^test timed out$
B763 ^TestB755SecondSweepFast$
```

Land reads `gh run view <id> --log-failed` of the newest failed run of each red workflow and takes
the top-level failing tests (`--- FAIL: <name>`, `✖ <name> (<n>ms)`, `not ok <n> - <name>`, `panic:
test timed out`; indented subtests are dropped). It prints each as `<name> -> <block>` or `<name> ->
NO BLOCK`; one `NO BLOCK`, or a failed log with no test name (a setup or build step red), refuses.
The landing block is always dropped from `CODE_FORGE_CI_RED_BLOCKS`: a block never covers its own
red.

`land.regenerate` (B959b) is a list of shell commands a batch land (`block land B1 B2 ...`) runs
once, in order, with `sh -c` in the main checkout after the merge and before the push, for the
generated docs and recorded pins the landed blocks changed (`sh scripts/cf-release.sh regen-docs`).
What they change is one commit on main (`regenerate after landing B1 B2`, `regenerate: committed N
files as <sha>`); nothing changed is no commit (`regenerate: nothing changed`). The main checkout
must be clean. A failing command stops the land at step `regenerate` before the push; main keeps
the landed merge. Default `[]`.

`land.require_main_ci: true` (with `land.require_ci: github`, B962) also judges the base branch: before
the tip check, land reads the newest completed push run of the base (`gh run list --branch <base>
--event push --status completed --limit 1`, `land.ci_workflow` applies) and refuses at step ci while
it is red: `main CI is red (CI: failure, push run <id> at <sha8>); failing tests:`, each top-level
failing test of its failed log as `<name> -> <block>` or `<name> -> NO BLOCK`, then the fix (`fix main
first, or name the fix blocks of its reds in CODE_FORGE_CI_RED_BLOCKS with lines in
land.ci_red_list`), next `gh run view <id> --log-failed`. It lands only when blocks are named and no
test is `NO BLOCK` (`ci: main red only on known reds (B9), landing allowed`). Here the landing block may cover the red: landing the fix is how a red main turns green.
A green run prints `ci: main push run <id> green (<sha8>)`; a base with no completed push run passes
with a note.


B1345: When GitHub's only red jobs are macOS jobs with zero steps and a
`not acquired by Runner` annotation, plus `test-times` diagnostics solely for
the macos lane and those missing shards, land and `ci watch` accept a signed
local proof for the exact commit before spending any rerun. Linux jobs must
be green; a macOS job that ran tests and failed still blocks. Create the proof
on this Mac with `code-forge ci mac-proof --sha <full-sha> --cwd <worktree>`.
The worktree must be clean with HEAD equal to that SHA. The command runs all
five local shards, then `sh scripts/ci-local.sh check <records>`, and signs a
record with the existing per-user hook signer under the main checkout's
`.code-forge/ci-proofs/<sha>.json`. It records shard exits and seconds, check
exit and summary, host and time; a failure produces no proof. Keep that
ignored directory local. Missing, changed or wrong-SHA proofs retain the
existing rerun/refusal behavior and eligible refusals name the proof command.
Acceptance prints `ci: <n> macOS job(s) got no runner; accepted local macOS proof
<path> for <short sha> (B1345)` (stderr with watch `--json`). `release check`
and the base check of `block open` take the same decision for every red run of
the sha: the `ci` check passes with that line, and the open prints it and goes on
(B1416).

B1418: The same proof covers a push run that is still going, so nobody waits for
GitHub to give up macOS jobs. Land, `ci watch`, `release check`, the base check of
`block open` and the test gate of `block close` accept it when every other job is
completed and green, each of the five macOS jobs is green, got no runner, or waits
with no machine and no steps, and the job list is complete: it names every job of
that commit's workflow file that does not need a macOS job. Only `test-times` may
be missing. They print `ci: <n> macOS job(s) still wait for a machine; accepted
local macOS proof <path> for <short sha>; test-times did not run yet (B1418)`. A
macOS job that runs now, or ran and failed, still blocks, and so does a workflow
file that cannot be read. Without a valid proof nothing changes. No command cancels
or reruns the waiting jobs. When an older run of the workflow is red and a newer one
still goes, `release check` says that CI is still running, not that it failed.

B1419: The CI gate of `npm run release` is the `ci` answer of `release check`, built from the
checkout that is released, so it takes the same proof for the same commit and refuses the same runs.

`code-forge ci watch --sha <sha> [--run <r>] [--timeout 30m] [--cwd <dir>] [--json]` polls
`gh run list --commit <sha> --json databaseId,status,conclusion,name` every 30 s, with `gh` from
`PATH`. When every run is completed and each concluded `success`, `skipped` or `neutral`, it exits 0;
a run that is still going counts too when the signed local macOS proof covers it (B1418).
Before reporting failure, a job with no steps and a `not acquired by Runner` annotation is
reported as no runner and started again at most twice. A single runnerless job uses `--job`
only if every other non-green job has completed and started at or after it ended. Several
runnerless jobs use `--failed` only if every other job is green. The watch excludes runnerless
log lines only within their own run, preserving same-named failures in other runs.
`--json` records `{run, job, attempt}` in `no_runner_reruns`. The watch keeps going.
Otherwise it reads `gh run view <id> --log-failed` (first 200 lines) of each failed run, names the
failing jobs (`<workflow> / <job>`) and tests (`--- FAIL: <name>`, `not ok <n> - <name>`,
`✖ <name>`), takes the block ids (`B<n>`) from the subjects of `git log --format=%s <sha>^..<sha>`
(the commit and the commits it merged), queues one heal item of kind `ci` with those block ids
(`argv` = `ci watch --sha <sha> --cwd <dir> [--run <r>]`; needs `--run`, else it says the item was
not written) and exits 1. No CI run for the commit after 5 minutes exits 2 with `no CI run for <sha>`; runs still
going at `--timeout` exit 3. A failing `gh` call is retried until the timeout.

A GitHub API rate-limit reply (`gh` stderr with `rate limit`, as in `HTTP 403: API rate limit
exceeded`) is never read as a CI result (B448). `ci watch` asks `gh api rate_limit` (free; it does not
count against the limit) for the reset time and waits until then; when that gives no reset it backs
off 60 s, doubling to 15 min. Each wait prints one stderr line `ci watch: GitHub API rate limit; retry
at HH:MM UTC`. When the next retry falls past `--timeout` it stops with status `rate_limited` and exit
4 (`GitHub API rate limit, gave up watching <sha> ...; CI result unknown, not a CI failure`) and queues
no heal item. Polling stays at one `gh run list` call per 30 s, with the last wait cut to the timeout
before one final check. Only one `ci watch` runs per repo and
commit: it holds a code-forge lock file (the shared lock files, keyed by repo top and full sha) while
it watches, and a second start prints `another ci watch is already watching <sha>; not starting a
second one` (status `already_running`) and exits 0 without calling `gh`. A watch that died leaves no
block: its lock is broken on the next start.

Gates, reviews and the close check of a worktree block run in its tree (B62b):

- `gates run --run <run> --block <id>` runs the gates with the tree as cwd, and `{test_files}` and the
  full-suite threshold count the files there. Its rows name the tree (`worktree: <path>`). A `--cwd`
  other than the tree is refused (exit 2) and no gate runs. In a worktree of code-forge itself, when
  `native/bin/<os>-<arch>/code-forge-native` is missing or older than `native/go.mod` or any non-test
  `native/**/*.go` file, the gates first rebuild it in Go (as `sh scripts/cf-release.sh build-native --host` does); the gate
  JSON then carries `native_rebuilt: true`. A failed build exits 1 naming `native-rebuild-failed`, and no
  gate runs (B408).
- `review-file` queues in the main tree, where the worker runs, but the worker reads the file and
  its diff against the block's base in the tree. The ticket names the tree, and so does the packet. A
  change made only in the main tree is never seen. The tree is part of the ticket id. A recorded tree
  that is gone, or no longer on the block's branch, refuses `review-file` (exit 1, nothing queued).
- `block close` runs no gate. It measures the changed and unowned files in the tree against its
  base, committed and uncommitted. Changes in the main tree or another block's tree never count, and
  inside the tree nothing is exempt: a file a sibling block owns, or one dirty in the main tree at
  open, is unowned there too. Paths under a `.code-forge/` folder (any depth) are never measured, in
  the tree or the main tree (B829). A tree that is gone, or not on the block's branch, refuses the close;
  nothing is recorded until it is restored.
- A run record save over `caps.run_record_warn_mb` (default 2 MB, `0` turns it off) prints one line
  `WARN run record <run> is <size>, over caps.run_record_warn_mb (<bound>); largest keys: ...` naming
  the largest keys (for example `blocks.B3`). The save still happens and a large record still reads (B829).
- `proof export` and `proof red-green` read the block's files and base in the tree, and run the
  red→green proof in an export built from the tree (kept under the main tree's `.code-forge/export`),
  so the tree itself is never changed.

None of these pushes, merges or checks anything out: the work stays on the block's branch, and the
main tree's HEAD and index do not move.

### Lanes and the plan check

The plan author writes a level for each block, but the level is not its choice. For each block the
orchestrator asks System 1 for the lane (`jev ask lane --block <id> --plan <plan>`) and the answer
is written to the ledger. Without a Jev key, `--rules` answers from facts in the state file (files
changed, lines added, migration, policy or middleware paths, a high-risk path, keywords). `plan
check` then refuses a block with no recorded lane, or a level that differs from it:
`block B2: level L2 differs from the recorded lane L1 (jev)`. Every verb uses the project
root's config and ledger, so it can run from any folder of the project. The project root is the
nearest regular `.code-forge.yml` up to the git top level, else the git top level. Outside git, the
search stops at your home folder, and a `.git` in your home folder (a dotfiles repo) does not count.

Acceptance clauses in a block row are numbered `(1) … · (2) …` (or separated by `;`); `plan check`
checks each one. A clause citing a claim the facts sheet does not mark VERIFIED needs a line in the
section "Acceptance clauses the facts sheet cannot back": a list item that names the block, the
claim and the word `tolerance`, for example
``- B3 `--flag` (F4, UNVERIFIABLE) — tolerance: the test reads the help fixture``.

The plan must also use the template's exact section headings. A heading that is close but not exact,
at the right place, passes with a `WARN` that names the exact heading.

### Cost and the budget

Every session row in the ledger carries a `usd`: the cost the claude CLI reported (its own estimate
from list prices, not a bill; the row says `cost_source: reported`), else an estimate from a price
table. An unknown price stays `usd: null` and is not in the sum. With `budget.usd` set, each new session
first adds up the run's spend: at 50% and 80% one warning each, at 100% the session is refused. `run status`
and `report` show the spend; `ledger add coder --usd <n>` adds spend code-forge did not see.
Sessions that run together each reserve their estimated cost first, so they cannot spend past the
budget together (see [Several files at once](#several-files-at-once)).

The orchestrator watches the spend during the whole run, not only at the end: it reads
`code-forge status` (or `run status`) after every block close and records cloud or hand-run coder
spend at once. When the budget stops work, it shows you the numbers and waits. Only you raise
`budget.usd`, at most once per run. See [getting-started.md](getting-started.md#set-a-budget).

### Outside review rounds

When a PR also gets an outside review (a human reviewer, or a review bot on the PR), record its
rounds and findings once it is done:

```bash
code-forge ledger outside-review --run <run> --pr 12 --rounds 3 --findings 7 \
  --link https://github.com/<owner>/<repo>/pull/12 --block B1 --block B2
```

It writes one signed `outside_review {run, pr, rounds, findings, link, blocks}` row in the run's
project ledger and prints `outside_review pr 12 · rounds 3 · findings 7 · blocks B1, B2`. `--pr` is
a positive integer, `--rounds` and `--findings` are 0 or more (plain decimal with no sign or leading zeros), `--link` is an
`https://` or `http://` URL of at most 2048 characters with no whitespace (masked like every secret
code-forge knows before it is stored), and each `--block` (repeatable, duplicates dropped) must be a
block of that run. A wrong flag exits 2 and an unknown run or block exits 1; neither writes a row.
Calling it again for the same PR replaces the earlier numbers in `report` (the ledger keeps both
rows). It is an orchestrator or owner command; coders never run it.

`report` shows it as its 14th section, `outside_review`: per PR, sorted by number, the outside
rounds and findings next to `code_forge_usd`, what code-forge spent on the PR's blocks in that run
(the same totals as `cost_per_block`; sessions with no known price count 0 and are counted in
`unknown_usd_sessions`). In the terminal it is one line per PR —
`PR #12 · 3 outside rounds · 7 findings · code-forge $3.75 (+1 unknown) · B1, B2` — or
`outside review: none`; `--json` and `--export` (`outside_review.json`) carry it as data.

The report adds block wall time and human-check wait beside dollars, and appends `run_time` as its 16th section with each run's elapsed time, spend and block counts plus a whole-repo/site total in text, `--json` and `--export`. Stopped blocks have `stopped: true`, wall time from their first dispatch to their stop, and no human wait; a later dispatch clears the stopped status, and a later completion still uses the first dispatch. The block table shows `completed`, `stopped` or `open`. Only string run ids appear in `run_time.runs`. Rows without one are counted in optional `outside_runs: {usd, rows}` (omitted when none); they add no runs or wall time, while `total.usd` includes their spend. The text table prints `outside runs: $<usd> (<rows> rows, no wall time)` before the total when present.

### Changing the config mid-run

The 15th report section, `agent_waivers`, lists each agent waiver and whether a human unwaived it. The human can run `block unwaive` to undo earlier agent waivers for a finding. Human waivers remain in force. `block ack-waivers` lists and acknowledges the counted agent waivers. Both commands ask at a terminal and have no `--yes`. Set `review.agent_waivers.require_ack: true` before run start to require an acknowledgement before close. A new or removed waiver needs a new acknowledgement. Run reload cannot change that policy.

`run start` takes a snapshot of `.code-forge.yml` into the run record, and the worker reviews with
that snapshot. To change the config while blocks are open (a model swap, the review topology),
edit the file and run `code-forge run reload --run <run>`:

- the file is validated first; an invalid file is refused and nothing changes;
- it prints the changed key paths (never the values) and writes a signed `run.reload` ledger row
  with those paths and the old and new snapshot hashes; no change prints `no config change` and
  writes no row;
- open blocks stay open with their attempt numbers; review tickets already queued finish on the
  config they were enqueued with, new tickets use the new one, and the worker picks it up without
  a restart;
- `project.slug`, `engine`, `tmp.root`, `keys`, `system1.key`, `review.external`, `proof.isolation`, `proof.worktree`, `context.require_coder_tests` and `version` are fixed for the run:
  a change to one is refused with the key's name. End the run and start a new one to change them;
- every `context` key except `context.require_coder_tests` is live: a change to the coder context
  pack is accepted, and new review tickets carry the new rules and lessons.
  `context.require_coder_tests` is fixed (it changes what `block close` needs);
- while an autopilot grant is active, a change to any limit key (budgets, thresholds, review caps,
  escalation, proof, System 1, `autopilot.*`) is refused. Only you change one, with
  `code-forge autopilot approve`.

### When you step away: autopilot

You can let a run go on while you are away. `code-forge autopilot start` grants a delegate (a
fresh closed-book L2 or L3 session) a few of your decisions for a set time: waive a warning or a
nit, one extra fix round, the coder level. Every other question that would reach you waits for
you. One live log (a Claude Docs page in Claude Code, or two Markdown files elsewhere) records
every decision for your return. See [autopilot.md](autopilot.md).

**Close decisions under autopilot (B390).** While a grant is active, an agent (no terminal) may run
`code-forge block close <id> --run <r> --decide --reason <text>`. It decides for you only:
- a transcript rule_break hit (a false hit): one signed `rule_break.accepted {by: autopilot, grant_id}`
  row; the gate counts it only inside a signed `autopilot.grant` window of the run;
- a warning (major) or nit (minor) finding the grant's `waive:<severity>` scope allows: one signed
  `autopilot.decision` row and one `review.waived {by: autopilot}` row, the same rows as `autopilot waive`.

A critical finding, a ledger `rule_break` row, a review cap, an invalid autopilot waiver and
unacknowledged agent waivers stay with you: the close exits 1 with
`block close: cannot decide under autopilot: <why>; nothing was recorded`. So do scope warnings,
and `close.require_human` unless the grant allows `close:routine`. Before those rows, one signed
`close.decision {block, actor: autopilot, grant_id, reason, rule_breaks: [{rule, line}],
findings: [{file, finding, severity, decision_id}]}` row records the decision; then the normal close
runs. Review them with `code-forge decisions list [--run <r>] [--json]` (all runs without `--run`;
a row with no valid MAC is marked `UNVERIFIED`). Without a grant, `--decide` still needs you at a
terminal. Today only the Go engine counts an autopilot `rule_break.accepted` row; a close handed to
Node still refuses the hit (it fails closed).

### Review only

`code-forge review` runs steps 6, 7 and 9 on changes you already have, then stops the block and ends
the run: no facts, plan, coder or proof, and the block is never closed. The files are the ones
changed since the merge base with the default branch (or `--files`). See
[review-only.md](review-only.md).

### Review per file, in detail

When a coder finishes a file it runs `review-file`. The **worker** (started by `run start`, never
by a coder) serves the ticket:

Each worker writes one registry entry in `<repo>/.code-forge/workers/<pid>-<start_time>.json`
(0700 directory, 0600 files), outside the ticket queue.
The first worker also writes `queue/worker.json` for older readers. Its timer beats both files,
and a clean stop removes its announcements. When no registered worker is live for an active run (it died, or left
after `worker.idle_exit_minutes`), `review-file` (enqueue with `--run`, `--wait`, `--wait-block`) and `run start --reattach`
start the run's worker as `run start --add-worker` does: the same lock, the same `review.workers` limit, the same pin,
so four coders at once start one worker (B826). `worker_down` means that start failed too; the answer carries
`start_error` and `fix: code-forge run start --add-worker --run <r>`. An ended run answers `worker_down` and starts nothing.
An unreadable or malformed registry entry blocks a new worker. Doctor names its path.

A ticket the Go worker cannot serve fails only that ticket (B884). The worker writes its done marker
with `status: "unsupported"` and the reason, one signed `review.unsupported` row (ticket, block, file,
reason, redacted), and goes on serving. The file stays unreviewed: `block ready` and `block close`
add the reason to its `unreviewed` line, with the fix `code-forge review-file <file> --block <id> --run <r>`
once the cause is fixed (or the owner's waive or `--decide`). An autopilot grant or approval the
worker cannot read skips only the autopilot checks, with one signed `worker.autopilot_unsupported` row.
Every worker exit writes a signed `worker.exit` row with its reason and detail (`signal`, `idle`,
`handover`, ...). A worker that `run start` launched keeps the last 50 lines of its stderr in
`<repo>/.code-forge/logs/worker-<pid>.log` (the newest 20 logs are kept). When no pinned worker is
live, the `worker.down` blocker names the last exit and the fix `code-forge run start --add-worker --run <r>`.
`run status` uses the same probe (B885): `worker_live` is true when a pinned worker runs with the
start time its pin recorded, and `workers` lists each pin with `pid`, `alive` and `started_at`
(`worker_pinned` only says a pin is recorded). With pins and none alive, `run status` and `status`
print `run <r>: no live worker; fix: code-forge run start --add-worker --run <r>` on stderr and
`doctor` shows the same text as a `run-worker` WARN row.

SIGTERM or SIGINT stops a serving worker, cancels its running reviewer sessions,
and terminates their process groups (TERM, then KILL after two seconds). The worker
releases ticket locks and its announcement and records a signed `worker.exit` with
reason `signal`; stopping does not consume an unavailable review ticket.

After the last block closes or stops, the worker and its internal serve exit after
`worker.idle_exit_minutes` without run activity (default 15; `0` disables). Explicit
`worker.idle_exit_hours` remains the fallback when minutes is absent. Queued or
running tickets and new run ledger rows defer exit. Open blocks and unknown block
states keep the completed-lane idle policy from exiting. Independently,
`worker.max_idle_hours` stops a worker after 24 hours without ticket activity,
even with open blocks (`0` disables this cap). A queued or running ticket
protects it. Review-started workers retain the owner PID and start identity: when
that owner dies, they exit after a two-minute grace if every unfinished block is
explicitly marked `review_only` by the review flow, or there are no blocks. Unknown
states and ordinary coder blocks defer this owner-death exit. The worker writes a
signed `worker.exit` reason of `owner-dead` or `max-idle` and stops its internal serve.
The owner-death check also runs at orphan cleanup's stop checkpoints, so a
background-priority sweep does not defer the grace until the whole scan ends.
`CODE_FORGE_OWNER_GRACE=1s` shortens the owner grace for isolated fixtures. A run with no blocks also exits after the idle
interval. While preparing its first block, an external coder can keep it alive
by touching `<run temp root>/coder.heartbeat` more often than the idle interval.
The worker uses the file's modification time as run activity; missing or stale
heartbeats allow exit. The run temp root is `<tmp.root>/<run>` when configured, otherwise
`$CODE_FORGE_TMP_ROOT/<run>` when that variable is absolute, or the OS temp
folder's `code-forge/<run>`. No new flag or config key is required. Each idle
exit writes one signed `worker.idle_exit` row and removes its worker heartbeat;
`review-file` automatically starts a replacement worker for the next ticket.
`sweep` uses the same minutes-first timeout resolver and idle deadline; full
`doctor` also lists dead-owner or over-cap workers and stale test/staged directories
with cleanup commands (see [doctor cleanup](doctor.md)), and
`status` hints when all open branches are merged so you can end the run.

1. **Tools first.** The project's gates on that file. Red ⇒ `tools_red` back to the coder, no model review.
2. **S1 scores risk** 0–3 (path rules first). Low confidence ⇒ S2 picks the depth.
3. **Depth by risk** (multimodel off, the default; at or below `review.single_reviewer_max_risk`,
   default 1, it is always one reviewer):

   | Risk | Review |
   |---|---|
   | < 1 | one fresh L2 session, `quick` lens |
   | 1 to < 2 | one fresh L2 session, `full` lens |
   | ≥ 2 | two blind L2 sessions (correctness lens, contracts-and-security lens) plus an L3 judge |

   With `review.multimodel: true`, a file whose risk is above `review.single_reviewer_max_risk`
   gets two L2 reviewers from two providers, blind to each other, and an L3 judge **from a third
   provider** rules on both reports. Lower-risk files keep the table above. Docs and contract
   blocks never use multimodel review unless `review.multimodel_for_docs` is on.
4. **Triage.** Findings from a single reviewer go to S1 `defect`: fix now, batch to an L3 ruling,
   or log as a nit. A critical finding is always fix now: neither S1 nor the ruling makes it a nit.
   A judge's findings are final.
   Before triage, a finding is **pre-existing** only when its cited lines are all unchanged
   against the block base and the reviewer sets `true_at_base: true`: the same defect
   exists at base (B1210, B1337). False, null or missing keeps it with the block, including
   an unchanged line made stale by changes elsewhere. A pre-existing finding opens no fix round and needs
   no waiver. It is written as a signed `review.pre_existing` row. At `block close` it goes to the
   backlog: the run's found list (`autopilot found --list`, source `review`, state `backlog`) and
   `.code-forge/next-release.md`. The close summary lists it. A pre-existing critical is also
   printed loudly on stderr (`PRE-EXISTING CRITICAL …`), even under `--json`; it never blocks the
   close. A finding with no line ref, on a changed line, in a new file, or with no known block
   base keeps today's behaviour. A finding that cites a line past the end of the file, or a file
   that cannot be read, also stays with the block (B1219). In dual and consensus mode the judge's
   `true_at_base` is the one that counts (B1408): the judge sets `true` only when every reviewer who
   raised the finding said `true`.

Every reviewer packet carries the block's acceptance clauses (from `block open --acceptance`) under
"Acceptance clauses", so the reviewer checks the change against what it must do. The clauses are
redacted and cut to fit the packet budget; a block whose clauses cannot be read is still reviewed,
with `(acceptance unavailable)` in their place.

The `quick` lens uses `review.budgets.quick_in` (default 6,000 tokens); other reviewer lenses use
`review.budgets.full_in` (default 32,000, about 4 bytes a token). When a non-Markdown file's quick
diff packet is over budget, the engine plans again at risk 1 for the same block kind. If that
plan is `full`, it rebuilds the packet and runs one full L2 session when it fits. The file's
risk stays unchanged. Its `review.plan` row records both `depth_unconstrained` and `depth_chosen`
as `full`, plus `step_up: {from: 'quick', tokens_in, budget}` with the original quick packet's
size and budget; the review result's `depth` is `full`. If the full packet is still too large,
the result is `split_required` with that packet's `tokens_in` and `full_in` budget, with no
session. A second plan that is not `full` keeps the original stop. Fitting quick files and
risk-1 files keep their existing plans with no `step_up`; Markdown keeps section splitting,
and rechecks already use `full_in`.

The review engine, fix-loop recheck and worker send an optional `## paired` section after
`## context`, before moved code and the diff. Candidates are the block's owned changed peers
plus its explicit `test_files` (`block open --tests`), including tests whose stems differ.
Missing or unreadable pairs are skipped; no pairs means no section. A test named there exists;
use `needs_file` when its body matters. The section lists test names or exported symbols, at most
40 entries per file and 120 characters per entry, redacting secret-looking and registered values.
Pairs match stems for `.mjs`/`.ts` (`.test`, `.spec`, or the `test/` tree), PHP (`FooTest.php`),
Go (`foo_test.go`), Python (`test_foo.py` or `foo_test.py`, with a non-empty stem), and Swift (`FooTests.swift`). The whole section is
capped at `review.budgets.full_in / 16` tokens and is
dropped first when the packet exceeds its budget. It never causes `split_required` and never
cuts the diff; without paired input the packet bytes stay the same.

For `needs_file`, the attachment helper can accept an untracked file when the caller supplies
it in both the owned and changed concrete file lists of the same block and tree; the worker
and review engine now pass these lists on the request path. It refuses
unowned, unchanged, git-ignored and secret paths, and fails closed on a git error. Without those
lists it attaches tracked files only. The reviewer can request a paired file's body when its
name and summary are insufficient; all existing path and read-only checks still apply.
Only repo-relative paths inside this repo can be attached; absolute paths and files in other
repos are refused. Up to ten requested entries are handled independently. Invalid paths get
an anonymous refusal line without their path text, read errors get `(error: <ErrorClass>)`,
and usable files still attach for one additional round.
A policy refusal also starts that second round, even when no file body can be attached.
The reviewer sees the refusal line and can finish from the evidence it has.
For a missing path, a not-found reply lists up to ten existing tracked repo paths with the
same basename, with registered secrets redacted and secret-like paths excluded. These are
paths only: the reviewer must request an exact path before its body can be attached through
the normal checks. A candidate list permits another session, up to two not-found replies
across all reviewers and split sections of one file review. An exact request after the second
reply can still attach. At the limit, usable attachments or policy refusals still permit their
normal final round, without candidates. A missing path with no eligible same-name tracked
file gets a "path does not exist" reply instead (B1384): the path, then "this path does not
exist; no tracked file has this name; review with what you have or ask for another exact path".
It shares the same two-reply limit. After the limit, a request whose only unusable entries
include a missing path runs one last session with the packet, any retained attachments and the
note "the requested file(s) are not available; review with what you have"; that session's
verdict is the result. A `needs_file` in that last session, or a request with no attachments,
policy refusals or missing paths (only invalid paths or non-files), leaves the review
`unavailable` with `reason: needs_file-refused` and `approved: false`.
The session summary and the worker's signed review result store `needs_file_requested` as at
most ten redacted paths of at most 200 characters each. `needs_file_errors` holds read error
classes. These diagnostics store no file content. The worker's `review.result` ledger row
keeps only sessions with needs-file diagnostics. Each stores `lens`, `status`, `needs_file_round`,
`needs_file_requested` and `needs_file_errors` when present. Finding text stays out of this row.

When the second round's session times out (`unavailable: timeout`), the Go worker writes one
signed `review.needs_file_timeout` ledger row with the ticket, the lens, `requested_paths` (the
stored redacted paths), `attempt: 1` and `retry: true` (B627). The next ticket for that file reads
the row back and its reviewer starts with those files already attached, in a new session with its
own timeout clock, so it need not ask again. The attach applies the same refusals as the round.
Its session summary and the `review.result` row's sessions carry `needs_file_carried: 2`, which
uses up the retry. If the retry times out too, a second row has `attempt: 2` and `retry: false`,
and later tickets for the file start plain again. Only signed rows of the same run, block and file
are read. An engine call without a worker ticket writes no such row.

Over budget, drop `## paired` first, then shrink the context to minimal
(`review.context.min_context_lines`), then trim the rules digest from the end. The diff is never
cut. A diff alone over budget gives `split_required`: the file is not reviewed, and the result
says how large the packet was (`tokens_in`) and what the budget is (`budget`). A Markdown file
(`.md`, `.markdown`) is reviewed **section by section** instead: its diff is cut at the headings
(a `#` inside a fenced code block does not count), consecutive sections share a packet while it
fits, and each packet is reviewed like a file of its own. The file is approved only when every
section is; findings are
merged with ids such as `S2.F1` and go through the normal fix rounds, whose rechecks are split the
same way. An oversized heading section is split again at paragraph boundaries, then at diff
lines for a long paragraph. Deleted files and files without headings use this fallback too.
Every diff line keeps its original coordinates; no content is truncated. Each recheck finding
belongs to one part. A single diff line (or the fixed lens and required hints) that cannot fit
still returns `split_required` with the section heading; raise the review budget for that case.

Each file is reviewed alone, so code a block **moves** from one file to another would look like a
deletion to the first file's reviewer. The worker lists the block's other changed files (owned by
the block, diffed against the same base) and compares their lines, with no model call: a run of
removed lines that shows up as added lines in another file of the block (compared trimmed, with
whitespace collapsed, ignoring blank and brace-only lines; at least 3 matching lines, or at least
120 matching characters) is named in a `## moved code` section, just before the diff — for example
`- base lines 4-10 removed here were added in src/b.mjs lines 3-9 in this block.`, and the reverse
note in the other file's packet. The reviewer is told not to report the removal itself, only stale
references or imports. The section is extra text: every hunk is still in the packet, and
`reviewed_hunks` is checked as before. It is in round 1, every recheck (computed from the diff
against the base, not the fix hunks) and the judge's packet, lists at most 12 ranges, and counts
toward the packet budget. A Markdown file reviewed section by section gets, in each section's
packet, only the moves that sit under that section's headings (none, no section). The other
files are listed and read once per review (a file the block deleted counts, all its lines removed), and a file that cannot be read gives no hint. Code
moved inside one file (removed in one place, added in another) is not detected.

A change that **edits code-forge's own answer schema**
(`native/session/finding.schema.json`) has a second schema the reviewer cannot see: it only has
the one the running engine passes to the model. Each other reviewed file's packet then carries an
`## answer schema in this change` section before the diff, with the tree's schema as one line of
compact JSON, shown as data (B1395). The reviewer uses it to check what the file says about the
schema, and still answers by the built-in one; the engine also checks every answer against the
built-in one. The base commit's copy must hold code-forge's `$id`, so other projects get no
section. A schema that is not valid JSON, or larger than 1/8 of `full_in`, is named but not shown,
and over the packet budget the section is dropped. The judge's packet
carries the same section (B1404), with `judge_in` in place of `full_in`: a schema larger than 1/8 of
`judge_in` is named but not shown, and the section is dropped when the packet is over `judge_in`.

A **deleted** owned file is reviewed like any other change (B74): `review-file <path>` on a file
that is gone queues it at the content hash `deleted`, and its packet gets a `## deleted file`
section before the diff. It says the file is deleted and lists the tree paths that still name its
basename (one `git grep` in the working tree the diff is read from, untracked files included: at
most 20 paths, sorted, never the deleted path itself or a secret-like path; a name with a control
character is never printed, only counted in `(<n> more not listed)`), so the reviewer checks for
dangling references. No match says `no references found`; a grep that fails, or a basename
shorter than 3 characters, says `references not checked`. Only a file whose path is absent from
the tree counts as deleted: a changed binary file never gets the note. It is a hint, not an exemption: a grep cannot prove nothing depends on
a file, so a deletion still needs a signed approval (or a waiver or answers exit) to close, and an
approval at `deleted` stops counting when the file comes back.

A **test that reads source text** proves text, not behaviour (B92). When a reviewed test file
reads a source file (a quoted path ending in a source extension such as `.mjs`, `.ts`, `.swift`
or `.py`, not under a `fixtures` dir) and asserts on text with a contains or match call
(`includes(`, `contains(`, `toContain(`, `toMatch(`, ...), its packet gets a `## test-quality`
section before the diff, in each reviewer's round-1 packet and the judge's. Rechecks get the lens
rule but no `## test-quality` section. The section names the file and
the flagged line numbers (at most 10, the rest counted), never the file's text. It is a hint, not a
finding: it comes from a text match, writes no ledger row and changes no gate. The lens rule tells
the reviewer to check those lines and raise such a test as a `warning` unless the file it reads is
a fixture. A docs file, a test that reads a `.md` file, a test that never asserts on text and a
file that is not a test get no section, and so does a read whose call holds a `fixtures` path
segment in any string literal, such as `join(dir, 'fixtures', 'a.mjs')`, or that names a name
bound to such a literal (`const FIXTURES = join(__dirname, 'fixtures')`). A read call split over
lines by a formatter counts when its path is on one of the 3 lines after the call while the read
call's own `(` is still open; the call's line is the one listed. A name bound to a source path
counts too, when its value is that path (the literal alone, or passed straight to `join` or
`resolve`), with modifiers and a type (`private val X`, `const val X`, `private static let X`,
`private static final String X`, `private const string X`, `export const X`).
The section counts toward the packet budget; a file with no flag gets no section. Over the budget
it is treated like any extra: the context shrinks, then the digest is trimmed, and when the diff
plus the extras alone are over budget the file is `split_required`, with no session.

A review counts only if the process exited 0, the JSON is valid, `reviewed_hunks` match the packet
exactly, and the output is long enough (`review.min_tokens_out`, default 120). A clean pass
(`passed: true`, no findings, a summary) needs only 40 tokens, whatever the diff size. Anything else is `review.unavailable`, never approval.

`unavailable: context-unreadable` (B63a) comes before any session: a rules or lessons file named
by `context` is missing, outside the repository or unreadable, or the `context` value is bad. No
session runs and the ticket's packet directory is removed. The worker does not retry it; the
ticket is done with that signed result. Running `review-file` on the same content again is a
fresh attempt (`retry: true`) every time, with no cap, so once the file is back the file is
reviewed normally.

An invalid JSON or schema answer from a reviewer or judge is a **broken answer**, not a
disagreement or a negative verdict. With fallback models configured on the level and no explicit
second-level rule, the same packet retries once on that model, then falls back to the next
distinct runnable model in the level's configured fallback ladder (B168). Each model gets at
most two attempts; a valid answer, including a valid negative answer, ends this recovery.
When the ladder is exhausted, the result stays unavailable. An explicit second-level rule uses
the policy described below.

An answer that still does not match the finding schema is `unavailable: schema`. The ledger keeps a
structural diagnosis of that answer (`review.schema_invalid`: its keys, their types and the schema
errors, or where it stopped being JSON), never its text, so the miss can be explained. A schema
miss and a timed-out attempt are both broken results, counted together per packet, level and role:
one miss plus one timeout is two. Asking for a file again after `unavailable` re-runs the same
packet. At that packet's second broken result, if the ticket has a second level, the worker tries
the same packet **once** on it and writes a `review.schema_fallback` row (`trigger: schema` or
`trigger: timeout`). The ticket's second level is `review.second_levels.<level>`, or for a routed
ticket the rule's `second` (an L2 rule's `second` does not apply in consensus mode). Its answer
goes through the same checks, and its approval is a normal one. If it fails too, the file stays
unavailable. That packet never gets another second-level try. Without a second level nothing is
tried and no `review.schema_fallback` row is written. The try is refused when `budget.usd` is
reached, never runs in consensus mode, and is refused for Codex unless
`review.allow_open_book_codex` is on.

A session that runs past `review.session_timeout_s` (default 300 seconds) is killed. The trigger
is the packet's second broken result, whichever kind it is (a second timeout, or a timeout after a
schema miss): with a second level, that level is tried in the same ticket, at once. Without a
second level, a timed-out session is started once more on the same model, and when that one
times out too the file is `unavailable: timeout`. Each timeout
leaves a signed ledger note with a cleaned tail of its stderr, to explain the hang, and the
packet's hash. Notes without that hash (written before this rule), unsigned notes and the second
level's own notes are never counted. While a long session runs, the worker keeps writing a
heartbeat, so `review-file --wait` never reports a live worker as `worker_down`.
At each poll tick the worker checks that its authoritative run record still exists; removing the record or its HOME stops it cleanly without taking another ticket.

**When the reviewer is still unavailable** (B629). `review.on_unavailable` is a list of other
routes (`model`, optional `provider`, `effort` and `level`, as in a `review.routes` rule; the
provider defaults to the level's, then the top-level one). When a reviewer session is still
unavailable after all of the recovery above (a timeout, a provider down, a failed spawn), the Go
worker tries these routes in order for that session. Before each step it waits
`review.on_unavailable_backoff_s` (default `[0, 30, 120]` seconds: the first step at once, the
last value repeats, at most 3600 each; `[]` never waits) and writes one signed
`review.unavailable_fallback` row: `ticket`, `file`, `from_provider`/`from_model`,
`to_provider`/`to_model`, `reason` (`timeout` or `exit`), `attempt` (the step) and `waited_ms`.
A route with a closed-book provider for the role, or one the session layer cannot run, is
skipped with `skipped: closed-book` or `not-runnable` and no wait. The first route that gives a
valid review ends the walk (the session's `schema_fallback` names `review.on_unavailable` and
the route). A broken answer (a schema miss) also ends it. When every route fails, the session is
`unavailable` as before. Consensus slots and fix-loop rechecks do not walk the chain.
`run reload` takes a change to `review.on_unavailable` or `review.on_unavailable_backoff_s` as a
review-only change (like `review.routes`), even when a frozen key also changed on disk, and a live
worker uses the new chain from its next ticket (B650).
`validate` checks each route: a model that is not a known id of the route's provider (its own,
else its level's, else the top-level one; `known_extra` and seen-in-cache count) is a
`review-on-unavailable-invalid` error (exit 1), and an `openai` route gets the
`closed-book-on-openai` warning a `review.routes` rule gets (B651).

A route that timed out on two tickets in a row in a run is **benched** for the rest of that run
(B321). Each ticket that a route only timed out on writes a signed `review.route_timeout` row
(`level`, `provider`, `model`, `streak`); the second in a row also writes `review.route_benched`.
Later tickets leave a benched model out of the level's ladder (its first fallback that is not
benched becomes the primary, else the first `review.on_unavailable` route that is not) and out of
`review.on_unavailable`. A level with nothing else keeps the benched model as the last resort. A
success of the route on another ticket writes `review.route_reset` (`was_benched`) and ends the
streak; `run start --reattach` (its signed `worker.reattach` row) clears every bench. The state
lives only in the run's signed ledger rows, so a worker restart keeps it.

**A substitute review under autopilot** (B630, Go only, no Node parity). When the review is
still unavailable after the `review.on_unavailable` chain and the run has an active autopilot
grant, the worker asks the grant for scope `review:substitute`. Without the scope it writes one
signed `autopilot.decision` row to the owner (`acted: false`, once per file and content) that
names the owner's command (`code-forge autopilot start --run <run> --until <time> --delegate L2
--allow review:substitute`) and leaves the file unavailable, to retry when its provider answers
again. With the scope it writes a signed `autopilot.decision` row (`decision: substitute`, the
failed providers, the reason, the substitute's provider and model) and runs one closed-book
review on the first configured route whose provider none of the failed sessions used. The
`review.result`, `review.round` and `review.approved` rows it leads to carry `source:
substitute`. `block close` counts that approval only under the active scope, with the decision
row and green gates; otherwise it refuses with `substitute_review`. With no active grant nothing
changes.

The order in one ticket is fixed: (1) the built-in recovery (the `levels.L2` ladder, the
same-model timeout retry, `review.routes`, `review.second_levels`), then (2) the
`review.on_unavailable` chain with its backoff and `review.unavailable_fallback` rows, then (3)
the substitute review. A chain route that answers ends the walk and no substitute runs. The
substitute runs only when the chain is used up, so its `autopilot.decision` row comes after the
chain's rows, and its `failed_providers` include the chain's providers. Routes benched by the
route bench are out of the ladder and the chain; the substitute's own session goes through the
same route watch. A reopened file (`block reopen --file`) gets the normal recheck round, never a
substitute.

**The owner's digest of autopilot acts** (B635, Go only, no Node parity). `code-forge autopilot
digest --run <r> [--json]` lists every signed autopilot act of the run that the owner has not
ratified or reverted: deferred human checks (`human-pass:deferred`, while the block is still
`closed_deferred_human`), substitute reviews (`review:substitute` decisions that acted), waivers
by autopilot and counted agent waivers (until a human `review.unwaived` row), temporary config
changes (approvals still active) and grant extends and until-done ends. Each row has a stable id
(`dg-` and the first 12 hex digits of its source row's MAC), the kind, block, time, why, and the
exact `ratify` and `revert` commands. `autopilot ratify <id> --run <r>` and `autopilot revert
<id> --run <r>` are the owner's: a yes at a terminal (no `--yes`), refused while an autopilot
grant is active. Each writes one signed `autopilot.ratify` or `autopilot.revert` row (`digest_id`,
`kind`, `source_event`, the block, file, finding, decision or approval it names, `by: human`),
and the row leaves the digest. Revert also undoes the act: a deferred block goes back to
`awaiting_human_check` (a signed `block.awaiting_human_check` row); a waiver gets a signed
`review.unwaived` row, so neither the gate nor the agent-waiver count uses it any more; a
substitute approval no longer counts at close and `review-file <file> --fresh` re-runs its review
instead of keeping it; an approval's window ends now and its old value is restored as at its own
end. An extend or until-done end has nothing to undo once its grant ended: ratify only. Ratify
also works on an ended run; revert needs an active run, except a temporary config change.

### How code-forge picks the reviewer

By default, code-forge scores the L2 model and its fallbacks using this project's ledger across
runs from the last `review.adaptive.window_days` (14): availability × (1 − waived finding share)
÷ median session seconds. Timeouts, schema errors, exits and silence kills lower availability.
Models below `min_sessions` (10) keep their configured order; with no history the configured
reviewer is used. An `explore` share (0.1) gives a less-measured candidate a turn, deterministically
from the ticket id. `doctor` shows each model's session count, median,
availability and waived share. The worker signs the chosen model and reason in `review.route`.
`review.adaptive.enabled: false` restores legacy routing exactly. There is no default size route;
review packets are capped at 32k tokens.

A matching explicit L2 route joins the candidates with configured priority at cold start;
`pin: true` forces it when that provider can serve the reviewer role. Adaptive selection
filters closed-book-incompatible providers before ranking, exploration and retry reuse
(B1027): Codex candidates are skipped unless `review.allow_open_book_codex` is true.
A compatible configured route or fallback runs immediately, with no failed Codex session
or backoff. A previously recorded incompatible choice is replaced by a fresh signed
`review.route` row; later retries reuse the latest compatible choice. If no compatible
candidate remains, the ticket is unavailable (`route-invalid`), never approved.
The following routing details describe legacy mode with adaptive selection
disabled. With adaptive selection on, L2 routes contribute candidates and each primary choice
gets a signed row with its reason.

A big file can go to another model with a longer timeout, without editing `.code-forge.yml` for
each file. Set `review.routes` once: in each rule `min_lines` and `model` are required, and it may
set `level`, `provider`, `effort`, `fallback`, `session_timeout_s` and `second`. A rule's level
decides which sessions it changes: an L2 rule (`level: L2`, the default) changes only the
reviewers' model, and in consensus mode only slot A — slot B stays `review.second_levels.L2`; an
L3 rule (`level: L3`) changes only the judge's model. The worker counts the file's lines at the
reviewed state (the bytes in the review packet): newline bytes, plus one for a last line without
one. Rules compete only within their level: among the rules of one level, the one with the
largest `min_lines` at or under that count wins; two rules with the same level and `min_lines`
are refused. Left out, an optional key gets: `provider` the top-level `provider` (the rule
replaces the level entry, so the level's own `provider` is not inherited), and validation checks
the rule with that same provider; `effort` none (the CLI's default); `fallback` none;
`session_timeout_s` nothing (the rule does not count in the timeout); `second`
`review.second_levels` for the rule's level. The timeout is one value for every session of the
ticket: the largest `session_timeout_s` among the matched rules that set one (a matched rule
without one is left out of that max), else `review.session_timeout_s`. The second-level try uses
the rule's `second` instead of `review.second_levels`, except for an L2 rule in consensus mode.
The worker writes one signed `review.route` row per routed level (the level, the rule's
`min_lines`, the file's `lines`, provider, model, timeout and second model) before the first
session, and never twice for one ticket. The second model is null when the rule's `second` is
not used, which includes an L2 rule in consensus mode, because slot B is not the rule's.
A deleted file is never routed. With no `review.routes`, or no rule that matches, the
review runs exactly as before. `run reload` accepts a change to the key.

For example, send files over 400 lines to a long-context reviewer, leaving files of exactly
400 lines on the normal reviewer. `min_lines` is inclusive, so the threshold is 401:

```yaml
review:
  routes:
    - min_lines: 401
      level: L2
      provider: anthropic
      model: claude-opus-5-5
      session_timeout_s: 600
```

Choose the long-context model available to your project. Fallback lists in `levels.L<n>`,
`review.routes` and a route's `second` must contain `{provider, model}` objects, with optional
`effort`, rather than model-name strings. For example:

```yaml
levels:
  L2:
    provider: anthropic
    model: claude-sonnet-5
    fallback:
      - provider: xai
        model: grok-4.7
```

A cached round-1 `split_required` ran no session and counted no round. Plain `review-file`
re-queues it with `retry: true`, and `review-file --fresh` re-queues it too (B110), keeping the
same ticket id. After a budget change and `run reload`, the worker re-plans with the live config.
If it still does not fit, it returns `split_required` again with no session or cost. A recheck
stop (`status: stopped`, `stopped: split_required`) has a `review.cap` row and still needs
`block reopen` or `block waive`: plain review returns it cached and `--fresh` refuses
`fresh-needs-reopen`.

### Answering a finding from another file

Sometimes a finding on one file is fixed in a different file of the same block: the reviewer of
`src/a.mjs` says a case is untested, and the test goes in `test/a.test.mjs`. The coder then runs
`review-file test/a.test.mjs --block B1 --answers W1,W2 --of src/a.mjs` (at most 10 ids, none
twice; `--of` names the source because finding ids are numbered per file). The request is its own
ticket kind, whose id covers the source, its hash and the ids, so it never collides with the
answering file's normal review ticket. Nothing is queued unless the block owns both files (`answers-not-owned`), they are two
different files (`answers-same-file`), and every id is still open on the source's current content
(`answers-not-open`: an id already waived or answered there, an id open only on an older version,
the proof finding or an id of unknown severity is not open). This first check reads the
block's review rows by the close's own rules, without the run key, so a reviewed, reopened or capped
file is checked in Go and never handed over (B992). A bad id list is `usage`. The worker
checks the same again, with the signed rows, and asks one fresh L2 reviewer, with the findings, the source lines around
each and the answering file's diff against the block base (all of it when the file is new), whether
each finding is resolved. The worker reads each file once and builds the packet from those bytes,
so the answer is bound to exactly what the reviewer saw (a file gone by then is
`answers-file-missing`; a file changed since the request is `stale`). Every `resolved` answer is a
`review.answered {block, file, content_hash, finding, by_file, by_hash, ticket}` row (the source
and its hash, the answering file and its hash; see `skill/references/ledger.md`) signed with the
run key, which only the worker holds; the close ignores a row that is unsigned or wrongly signed. Anything else (no answer,
a broken one) is `not_resolved`, and a failed session is `unavailable`: retry it, it is not a
verdict. If the ledger write fails part way, the same request again finishes the job with one row
per finding. At the close an answer clears its finding the way a waiver does, but only while
neither file has changed since, and it can clear a critical. The close line then reads, for
example, `block B1: src/a.mjs reviewed_by_waiver (answered W1, W2)`, and the
`gate.review_waived_all` row lists the ids under `answered`. The answering file still needs its own
approval, and the source's fix-loop state is left as it was.

### Several files at once

The worker keeps a **pool** of review tickets. `review.parallel_tickets` (1 to 16, default 6, clamped to the native process cap) is
its size. Tickets start oldest first. When one ends, the next pending one starts at once. There
is no batch to wait for.
More parallel tickets raise the spend rate. With `review.fair_share: true` (default false), each
free slot goes to the block with the fewest running tickets, with oldest first for ties.

More workers can serve the queue. Set `review.workers` (1 to 4, default 1). The orchestrator adds a
worker to a live run with `code-forge run start --add-worker --run <id>`. Each worker is pinned by pid and
start time; close checks that each result came from a pinned worker. Plain `run start`
(including `review --staged`) retries a failed start-time probe once when the pid is
alive and no known start time was announced. If both probes fail for a live pid,
it reports that the start time could not be read instead of calling the worker dead.
A new worker that cannot be pinned is stopped only when its process identity can be verified.

A process keeps its identity when the time zone changes. Worker entries, pins, locks and pid entries
hold a `start_token` that does not depend on the time zone, beside `start_time`, the local text that
older versions read. A record without a usable token also matches when its text differs from the live
one by a time zone offset (whole quarter hours, at most 26 hours). That match only keeps a process or
a lock alive. `run end` and `review` stop such a process only when its command is the worker of this
exact run; otherwise they leave it running and name its pid, and `sweep` leaves such a child running too.

Ticket claims and locks for files, blocks and the budget row now hold across processes.
Lock files live in `~/.code-forge/locks`. A dead owner's lock is broken using its pid and
process start time, comparing its bytes again under a per-key break mutex before removal.
An unreadable or malformed lock blocks its key until a human removes it.
`code-forge doctor` names each bad lock by path.
A break mutex left by a crashed process blocks its key until a human removes it, and doctor names it.

- **Same-file rule.** The same file (in the same block) is never reviewed twice at once. If the
  coder edits a file while its review runs, the new ticket waits. A ticket for another file takes
  the free slot.
- **Block lock.** Two steps run one at a time per block: the budget row and taking a file's
  L3 rung, once per file. Two workers cannot take the same file's rung twice.
- **Provider limits.** Every provider has a session limit, `review.provider_concurrency`
  (defaults: anthropic 4, openai 2, xai 2). A session waits for a free slot of its provider. A
  big pool never opens more sessions than the provider allows.
- **Backoff.** A rate-limited session waits about 2 seconds, then about 6 (give or take 30%),
  then tries the same step again. It does not retry at once. Only a rate limit waits like this. A
  session that lost its connection ends as `unavailable` with the reason `network`, and the next
  model in the level's fallback list starts at once. With no fallback, the session ends there.
- **Half-done work.** When a coder session stops like this after it changed files in a git work
  tree, the next session is told: its prompt ends with the names of those files and asks the
  coder to read them before it edits. A file that was already changed before, and that the session
  did not touch, is not named. The session row keeps the list as `leftover_files`.
- **Budget reservation.** With `budget.usd` set, each session reserves its estimated cost under
  one lock after it takes its provider slot. It gives the reservation back when its row is written
  or it fails. Sessions that start together cannot spend past the budget. A refusal says how much
  running sessions hold and what this session's estimate is.
- **A crash stays small.** A ticket that throws is that ticket's `unavailable` result. The others
  keep going.
- **Stop.** On `run end` or a stop, no new ticket starts. Tickets that are running finish. Tickets
  still queued stay on disk for the next worker.
- **Change the size mid-run.** `code-forge run reload --run <run>` changes the pool size. Queued
  tickets keep the config they were queued with.

With `review.parallel_tickets: 1` the worker reviews one file at a time, as before.
`code-forge doctor` shows the effective numbers in its `review concurrency` row.

### Fix rounds and the escalation ladder

```mermaid
flowchart TD
  r1["Round 1<br/>full tiered review"] --> done{"open fix_now set<br/>empty?"}
  rn["Round 2+<br/>fix hunks only"] --> done
  done -- yes --> approved["review.approved (signed)"]
  done -- no --> cap{"round ≥ 4<br/>(review cap)?"}
  cap -- "yes, rung unused" --> rung["L3 rung, once per file<br/>patch ≤ 80 lines, owned files"]
  cap -- "yes, rung already used" --> stopcap["stopped: review_cap<br/>the human decides"]
  cap -- no --> trig{"heavy round, stall,<br/>or 2 rounds at this level?"}
  trig -- no --> rn
  trig -- "yes, below L2" --> up["fresh coder one level up<br/>(L0→L1→L2)"]
  up --> rn
  trig -- "yes, at L2, rung unused" --> rung
  trig -- "yes, at L2, rung used" --> stopx["stopped<br/>the human decides"]
  rung --> pc{"patch_check review"}
  pc -- clean --> approved
  pc -- "closed no old finding" --> stopp["stopped: l3_patch_exhausted"]
  pc -- "closed one, but round ≥ 4" --> stopcap
  pc -- "closed one, round < 4" --> rn
```

- **One fix round per block.** After the coder's first COMPLETE, wait until every `review-file`
  ticket of the block is answered and the block's tests ran; then send ONE fix message with every
  failing test (name and first error line) and every open finding (by file and id). Never one
  finding or one file at a time. A finding that arrives after that message waits for the next
  round. In that round the coder fixes, runs the block's tests, follows the selected file loop on
  every changed file, and prints its `TESTS` line. In fix rounds, follow the selected loop: `wait` uses
  `code-forge review-file` and `--wait`, `overlap` enqueues each green file, and `watch` commits each
  green file. Both `overlap` and `watch` run `code-forge review-file --wait-block <id> --run <r>` before
  the sentinel. The per-file cap still counts per file: one block
  round is one round for each file it touched. The chart above shows the rounds of one file.
- Round 1 reviews the whole file packet. Round 2 and later review **only the fix hunks** and the
  open findings. S1 `resolved` at or above `thresholds.findings.resolved` closes only nits.
  Critical, warning, missing and unknown severities stay for the recheck reviewer. Each S1 answer
  at or above the threshold writes a signed `review.s1_resolved` row with the finding id, severity,
  probability, threshold, round and outcome `closed` or `to_reviewer`, before the round rows.
  A failed row write retries with `ledger_write_failed` and cannot approve the file.
- Only real rechecks count toward the cap, per-level ladder and stall rules (B111). An unchanged
  recheck runs no session and writes no `review.round`; it returns `reviewed`, `approved: false`,
  `reason: 'no-fix-hunks'` with the open findings and unchanged round counters. An answer that
  skips a `resolved` entry for an open finding in its packet is a schema miss. It follows the
  normal fallback: when eligible (the packet's second broken result), that schema miss tries the
  second level once. A successful second-level answer is accepted; only a failed second-level
  try, or no available second level, leaves `review.unavailable` and retry. An unavailable recheck
  closes nothing, counts no round and never stalls. Markdown packets check only their section's
  listed findings. A misquoted `resolved: false` is sent back once in the same round for just
  that packet's misquoted findings, with the current lines. Only an uncontradicted explicit
  `resolved: true` closes a finding; duplicate answers that disagree keep it open. The quote
  check drops its added context window first to fit the packet budget, and keeps the finding
  open if it still cannot fit. A failed quote check retries without closing findings or counting
  the round. A `review.stale_finding` row records `outcome: resolved|open`; both sessions' tokens
  count in the round. Approvals tied to legacy stale rows without an `outcome` key
  are not stored or reused by the approval cache and do not prove staged bytes,
  including cache provenance. Matching uses run, file, round and block when the
  stale row names one; explicit outcomes keep the normal rules (B1335). A real `resolved: false` still counts and can stall. An unchanged `patch_check`
  still stops with `l3_patch_exhausted` (B73). The worker's recheck session summary shows `status`,
  `tokens_in`, `tokens_out`, and `reason` for a string status other than `ok`; missing status is
  `null` with no reason.
- After each round with findings still open, the **cap is checked first**
  (`review.max_rounds_per_file`, default 4):
  - round 4 still open and the file has **not** used its L3 rung ⇒ the rung fires;
  - round 4 still open and the file's rung is **already used** ⇒ `stopped: review_cap`.
- **A heavy round climbs at once.** Below L2, a round that leaves 2 or more open warnings (or any
  critical) moves the next fix one level up (`escalation.after_rounds_with_warnings`, default 1;
  `escalation.warning_threshold`, default 2).
- Below the cap, the open `fix_now` set must shrink every round. If it does not, that is a
  `review_stall` and the coder climbs at once; two rounds at one level
  (`escalation.review_rounds_per_level`) also climb.
- **L2 is the highest running level for a coder.** A coder never climbs past L2. At L2 the next
  step is the **L3 rung**: one fresh L3 session writes a patch of at most 80 lines inside the owned
  files. The rung fires **once per file**; a later trigger in that file stops instead.
- **After the patch** comes a `patch_check` review: clean ⇒ the file is approved; the patch
  closed none of the findings that were open before it ⇒ `stopped: l3_patch_exhausted`; round at
  or over the cap ⇒ `stopped: review_cap`; otherwise the fixes continue at L2. A patch that closed
  at least one old finding is progress even when new findings in its fix hunks keep the open set
  from shrinking (the findings are compared by id). The rung stays spent: a later stall at L2
  stops.
- **When a file stops**, the block cannot close. The stop names its ways out: `review-file`'s
  `stopped` answer carries
  `exits: ["block reopen", "block waive", "review-file --answers", "re-decompose"]`, and the
  close's `review_cap` and `unreviewed` details for a stopped file end with the same list. Take
  them in this order:
  1. **Fix, then `block reopen`.** Fix the file, then the human reopens its review (next bullet).
  2. **`review-file --answers`.** The fix belongs in another owned file, such as a missing test
     (see "Answering a finding from another file" above).
  3. **`block waive`.** The human waives each open finding:
     `code-forge block waive <id> <finding-id> --run <run> --file <path> --reason <text>`.
  4. **Re-decompose.** You split the block or plan the work again.

  **Agent waivers.** The orchestrator may run `block waive --yes` only for a recorded warning or nit finding,
  with evidence, and a fresh judge must agree. A coder never runs either verb.
  Critical and unknown-severity findings need the human terminal path.
  Unknown and unrecorded findings also refuse with `waive-yes-critical` (exit 1).
  The reason must cite an existing repo-relative path with `:<line>` or `:<start>-<end>`, an existing test file, or
  a numbered acceptance clause of this block. Files must exist in the block's tree. The clause
  number must be within its acceptance clause count. Missing evidence refuses with
  `waive-yes-no-evidence` (exit 1). The judge is not called.
  One fresh L3 judge gets the recorded finding, reason and current file bytes, plus numbered
  windows for the reason's line citations. Up to 10 valid citations are attached in reason order,
  with ±10 lines of context and at most 80 lines each, clipped to the file. Missing files and
  paths outside the repository (including symlinks out) are omitted. It never resumes
  the file's reviewer session. An `agree` writes one signed `review.waived` row with `by: agent`,
  the recorded severity, reason, `verdict: agree` and `judge_reason`. A disagreement or broken
  answer writes no waiver. It exits 1 with `waive-yes-disagreed` and prints the judge's reason.
  The finding stays open. A signed agent agree counts for `reviewed_by_waiver`, with `by: agent`.
  Unsigned or tampered agent rows never count. `block close` prints one line per signed agent
  waiver: file, finding, reason and verdict. When there are agent waivers, `--json` adds
  `agent_waivers: [{file, finding, severity, reason, verdict}]`.

  **Agent reopens.** `block reopen <id> --run <r> --file <path> --reason <text> --yes` needs no terminal or prompt.
  All ordinary reopen checks run first. Evidence follows the agent waiver rule above, including
  the numbered citation windows. An open review with findings can also be reopened by an agent:
  its reason must cite an existing repo path with a line or line range. A bare test file or
  acceptance clause alone does not suffice for an open review. The file may have unchanged
  content, and critical findings are eligible for the judge's decision. Agreement queues a fresh
  full review and records `from: open`, `by: agent`; it does not approve or waive the findings.
  Missing evidence refuses `reopen-yes-no-evidence` (exit 1). A second verified agent reopen
  for the same block and file in a run refuses `reopen-yes-limit` (exit 1). Neither calls the judge.
  A fresh L3 judge gets the stop reason, last findings, reason and current file bytes.
  Disagreement or an invalid answer refuses `reopen-yes-disagreed` (exit 1), prints the judge reason,
  and leaves the review unchanged with nothing written. Agreement removes the done marker and writes
  one signed `review.reopened` row with `by: agent`, the reason and `verdict: {verdict, reason}`.
  There is no severity restriction. The human path still works after the agent limit.
  Close prints `agent reopen <file>: <reason> (verdict: agree)` for each agent reopen.
  JSON adds `agent_reopens: [{file, reason, verdict}]` only when nonempty.

  **Human confirmation.** Without `--yes`, `block waive` still asks for confirmation at a terminal
  and writes `by: human`. Without `--yes`,
  the orchestrator prints the exact command with the human's reason; you run it in your own terminal.
  The orchestrator never answers a human confirmation prompt. With stdin or stdout not a terminal it exits 2:
  `block waive needs the human at a terminal to confirm; nothing was recorded (--yes works only for a recorded warning or nit finding, with evidence)`.
  `block reopen` without `--yes` also needs human confirmation. With no terminal it exits 2:
  `block reopen needs the human at a terminal to confirm; nothing was recorded (--yes works only with evidence and agreement from a fresh judge)`.
  Neither refusal writes a row or removes a done marker. Both verbs validate the file and block
  before asking. A waive also checks ownership and that the finding is recorded. A no or cancel
  records nothing. Under an active autopilot grant these human paths still ask. The existing
  `autopilot waive` path still writes `by: autopilot`.
  The prompt checks only that stdin and stdout are terminals; a pseudo-terminal passes it, so it does not prove a human (`skill/references/security.md` §3).

  **One human step per block.** The human can run `forge block close <id> --run <r> --decide --reason <text>`.
  It shows every waivable finding, unacknowledged agent waiver and acceptable transcript hit in one numbered list.
  One yes writes the same signed human rows as the single verbs, then runs a normal close. A no writes nothing.
  It has no `--yes`. At a terminal it is refused while an autopilot grant is active (B390 below). Set `close.require_human: true` to make every
  close need this terminal confirmation; an active `close:routine` grant lets a routine block close without it
  (all files approved, a green gate row, no waivers, no transcript hits). Otherwise close refuses with `close-not-routine: <reason>`.

  **False transcript hits.** The human runs `forge block accept-hit <id> --run <r> --rule <rule-id> --line <n> --transcript <path> --reason <text>`.
  It checks that the run and block exist and the readable transcript reports that rule on that line before asking.
  A missing hit is `accept-hit-no-such-hit` (exit 1). Bad forms are exit 2.
  It uses the same terminal confirmation as the human waiver path and has no `--yes`.
  No terminal is exit 2. A no or cancel writes nothing. A yes writes one signed
  `rule_break.accepted {block, rule, line, line_sha256, reason, by: human}` row.
  Close verifies the signature and matches the run, block, rule and SHA-256 of the exact line text.
  A joined log can move the line without changing the match. Other hits and ledger `rule_break` rows still refuse.
  Close prints `accepted rule_break <rule> transcript line <n>: <reason> (by: human)` for each hit it used.
  Its JSON adds `accepted_hits: [{rule, line, reason}]` when a hit was accepted. The verb is coder-forbidden.

  When a signed review round on the current bytes left findings and every finding it left open is
  waived or answered, the file counts as reviewed (`reviewed_by_waiver`, never approved) and the
  block can close with a signed `gate.review_waived_all` row (see the next table). Two things are
  not exits. `block attempt` never resets review state: a stopped file stays stopped. And
  `review-file --fresh` re-runs only a result that never counted as a review (`stale`,
  `unavailable`, round-1 `split_required`, or a refusal such as `other-run`); on any stop it is
  refused, a recheck `split_required` stop included. A `tampered` state is not a stop and has none of these exits: only the owner's `block close --no-require-reviews` gets past it.
- **Reopening a stopped or lost file.** A human may restart the review of a stopped file (any stop
  reason) or a lost one: `code-forge block reopen <id> --file <path> --run <run> --reason <text>`.
  For stopped findings whose content changed, the block join and direct close restart automatically as
  described above; unchanged or fully waived files keep their existing ticket.
  Only a stopped file needs content that differs from what its stop reviewed (every stop records
  that content's hash in the signed state); a lost state file (one the ledger cannot rebuild) is
  reopened on its current content. For a legacy stop without a hash or matching verified
  `review.cap`, reopen accepts only when the current hash has no verified `review.round` of
  this run/block/file. It records `from_hash: null`, and the worker checks the same condition.
  Otherwise change the file and reopen, or the owner can use `block close --no-require-reviews`;
  waivers at an old hash cannot clear unreviewed current bytes. It is on the coder forbidden
  list. Without `--yes` you run it in your own terminal after a yes, as above. It clears the cached result for the current content, then writes one signed
  `review.reopened` row (`by: human` or `by: agent`, naming the file's latest state seq). There is at most one
  such row per state seq: a retry on the same content finds that row and writes no second one,
  and a reopen on other content at the same seq is refused. The next `review-file` then starts over: round 1, a
  full review, up to `review.max_rounds_per_file` rounds at L2 again. The row works once. The
  file's L3 rung stays spent if it was used. After a verified human or agreed agent reopen and a fresh signed
  review of the current bytes, the old cap ids are cleared. An agent row must have a valid MAC and
  `verdict: {verdict: agree, reason}`. The fresh review’s own findings still
  count. If the content is changed back to what the stop reviewed before the next `review-file`,
  the stop repeats. Refusals write no row and exit 1:
  `reopen-same-content` (the content is still what the stop reviewed: change it or waive;
  for unknown stop content with a verified round at the current hash, change the file and reopen,
  or the owner can use `block close --no-require-reviews`), `reopen-tampered` (the state does not verify),
  `reopen-not-stopped` (no state, or an open or complete one), `reopen-block-not-open` (the block
  is stopped or closed), `reopen-not-owned` (the block does not own the file), `unknown_block`
  (the run does not know the block, as for `block waive`; this and `reopen-block-not-open` are
  checked before anything else is read), `reopen-config` (the run's config snapshot or `tmp.root`
  cannot be read), `reopen-already-recorded` (a row for this state seq already names other
  content: run `review-file`, or the content changed since that reopen) and `reopen-write-failed`
  (the row was not written). A
  missing `--file` or `--reason`, or a path that is not a plain repo-root-relative one, is `usage`
  with exit 2.

Other escalation triggers, first rule wins: attempts at a level used up
(`escalation.retries_per_level`, default 2), review rounds at a level used up
(`escalation.review_rounds_per_level`, default 2), a security-sensitive block (starts one level
higher, at most L2), and an S2 ruling. A docs or contract block is never coded below
`levels.coder_floor_docs` (default L1): `block open` raises the level and the `dispatch` row says
`trigger: docs_floor`.

### What `block close` re-measures

| Claim | Checked by |
|---|---|
| only owned files touched | every changed or new file since the block's base must be in its `owned_files`, unchanged since `block open` recorded the tree, owned by another block of the run that is still open, or still exactly what a closed block's gate approved; anything else refuses `unowned_change <file>` (`block claim` it, or put it back). Files under a `.code-forge/` folder at any depth (the repository top level or a subdirectory workspace's own) are never changes, whatever `.gitignore` says, so keep transcripts and reports there; `block open` never records them in `tree_at_open` either, so a proof export with a copied `vendor/` or the queue tickets cannot grow the run record (B829). A file a closed block of the run owns is accounted for while it is exactly the content that block's gate approved. A file an open sibling block owns is left to that block's gate: the close cannot tell which coder wrote it, so it prints a `WARN` line naming each such file |
| every file reviewed | the files are every owned file changed since the base plus every owned file with any review row for this block (so work committed before `block open` or done in another worktree is still checked, with a WARN naming the likely cause); an owned entry with no glob owns the paths below it; a block with no such file refuses `no_changes`, which only the owner's `--no-require-reviews` (confirmed at a terminal) lifts. Files matching `review.exclude` are `excluded`, never `unreviewed`, and write signed `gate.review_excluded {block, file, content_hash, rule}` rows only on a passing close. Excluded npm locks must pass the HTTPS registry and integrity check (`review.lockfile_registries`); other lock formats receive no safety check. Ownership and every other check still apply. Each remaining file needs a **signed** `review.approved` row for its current content hash, and no later review of that same content that did not approve it. A later review that left findings open refuses `not_approved <file> <finding>` per finding until it is fixed and approved again or waived; a critical finding only by the human's `block waive`. A file with no approval refuses `unreviewed <file>` unless it is **reviewed by waiver**: a signed `review.round` row exists for its current hash (a session really reviewed these bytes — a repeated stop or an `unavailable` result never counts), the latest refusal row is signed, carries `content_hash` equal to the current hash (a row with no hash never qualifies), and names at least one finding, and every finding it names and every open id of the file's `review.cap` rows is waived or answered (a critical waiver only by the human, an autopilot waiver only when its grant covered it, an agent waiver only with a signed `verdict: agree` for warning or nit). Such a file is reported `reviewed_by_waiver`, never approved; the close prints `block <id>: <file> reviewed_by_waiver (<ids>; by <human\|autopilot\|agent>)`, `--json` adds `reviewed_by_waiver`, and one signed `gate.review_waived_all {file, content_hash, findings, by}` row per such file (`findings`: the sorted ids) is written just before `block.close` — none when the close is refused |
| tests green | the gates, run again |
| clauses covered | every clause names a test that exists and passed; S1 `scope` on the other hunks |
| size | net lines against `--lines`: over 1.25 × stops the block and asks for a split |
| no rule break | a grep of the coder's transcript for forbidden commands and paths |
| high tier proven | every changed **high-tier** file has a signed red→green row with `red_kind: assertion`. Light-tier files: optional |
| rows genuine | every gate-relevant row's MAC verifies; the live worker matches the pinned pid |

`--no-require-reviews` lifts the per-file review rows and `no_changes` (never `unowned_change` or `unproven`). Only
the owner may use it: it asks for a yes at a terminal (stdin and stdout must both be terminals), has no `--yes`, and is refused while an
autopilot grant is active. It leaves a signed `gate.reviews_waived {by: human}` row.

When an outside reviewer reviews each block, set `review.external: {required: true, name: <reviewer>}`
in `.code-forge.yml` before `run start`. `run start` refuses `required: true` with a missing or blank
name. It writes a signed `review.external` row with the name, and `run reload` refuses to add,
remove or change the key. Then `block close` does not check the per-file review rows or the
report's ticket ids. It needs no terminal and it works while an autopilot grant is active. When the
block closes, it writes a signed `gate.reviews_waived {by: config, reviewer}` row just before
`block.close`. A refused close writes no such row. `unowned_change`, `unproven`, `no_changes`, the
transcript grep and orphans in the registry still refuse. While the key is
on, `block open` and `block claim` refuse an owned entry that covers `.code-forge.yml`, so a coder
cannot own the switch. To find the key, `block open`, `block claim` and `block close` read the
run's config snapshot. A snapshot that does not match its hash refuses them with
`config-snapshot`, with or without the key.

Every coder brief asks the coder to run the block's test command and print one line,
`TESTS <command> exit=<n>`, just before its `===BLOCK <id> COMPLETE===` sentinel. `<command>` must
not be empty, and `<n>` is a decimal 0–255 with no leading zeros (`exit=0`, never `exit=00`); a
non-numeric, signed or out-of-range value does not count. The line is matched after trimming, and
only a line that is exactly the `TESTS` line counts, never one quoted in prose. The last `TESTS`
line after the previous sentinel of any block and before the block's sentinel wins, so a line from
an earlier attempt or from another block never carries over.

To make that line a close check, set `context.require_coder_tests: true` in `.code-forge.yml`
before `run start`. `block close` reads it from the run's config snapshot only, and `run reload`
refuses to change it. With it on, `--report` is required, and `block close <id> --report <file>`
refuses (exit 1, the block stays open, no `block.close` row) with one of the messages below. The
check runs before the other close checks, so a refusal here writes no row, not even the
`--no-require-reviews` waiver row:

- `coder report FAILED: context.require_coder_tests needs --report` (no `--report`);
- `coder report FAILED: --report cannot be read`;
- `coder report FAILED: no ===BLOCK <id> COMPLETE=== sentinel` (the block's last sentinel in the
  report is missing or FAILED);
- `coder report FAILED: no TESTS line` (none in that sentinel's segment);
- `coder report FAILED: TESTS line malformed: <line>` (a line starts with `TESTS ` but is invalid,
  including text after `exit=<n>`; the line is cut to 120 characters);
- `coder report FAILED: TESTS exit=<n>` (the exit is not 0).

`--no-require-reviews` and `review.external` waive reviews, not tests: the check still runs. A
close that passes writes a signed `coder.tests {block, command, exit}` row (the command redacted)
under the run lock with the other close rows, only when every other check passed: after any waiver
row, just before `block.close`. With the key false or absent, close ignores the line and writes no
such row.

A file is **high tier** when S1 risk ≥ 2, when it matches `proof.tiers.high.paths`, or when it is
security-sensitive. Everything else is **light tier**.

### Test queue

Several coders, the land line and your own terminals can all start tests on one machine. To keep
them from slowing each other down, every `gates run` that runs a test command first takes a slot
in one machine-wide FIFO queue under `$HOME/.code-forge/queue/`. There is no daemon: each run
writes a ticket (pid, process start time, kind, label) and checks the queue under a file lock.

- **Full** runs (full test scope, no reuse) need no other full or changed holder.
- **Changed** runs (changed, related or text-only scope) share up to
  `N = max(1, min(cores / 4, free GB / 2))` slots. Free memory is what the system can give without
  swapping: free, speculative, purgeable and file-backed pages on macOS, `MemAvailable` on Linux.
- **Named** block gates have a separate FIFO lane with `max(1, cores / 4)` slots. They pass full
  and changed holders and waiters regardless of load, subject to the 1 GB memory floor beside
  any holder (B1009).
- Big runs start in arrival order. A changed run may pass waiting full runs only while a full run could
  not start anyway and a changed slot is free, and at most `N` times in a row.
- While another big run holds a slot, a big run starts beside it only when the 1-minute load is below the
  core count and more than 1 GB is free. When nothing holds a slot, the first waiter starts at once:
  the load is then not the queue's, or was left by the run that just ended.
- A ticket whose process died, or whose pid now belongs to another process, is removed at the next
  check, so a killed run frees its slot within 2 seconds.

A waiting gate prints `queued #k (holders: …)` and, once it starts, `queue: admitted after …`;
`code-forge status` shows `queued #k (gates <block>)` under the run. `code-forge queue` lists
holders and waiters with their wait times (`--json` for scripts). Wrap any other test command in
`code-forge queue run [--kind full|changed] -- <cmd>` so it waits its turn too. Processes inside a
slot get `CODE_FORGE_TEST_QUEUE_HELD=1`, so a nested gate never waits on its parent.
`CODE_FORGE_TEST_QUEUE=off` turns the queue off.

### Rules the orchestrator keeps

These come from real runs. The skill states each one (`skill/references/`):

- **Never relax a rule alone.** The orchestrator, and the autopilot delegate, never change, relax
  or remove a limit, threshold, budget, gate, forbidden command or review requirement, and never
  patch a check to make it pass. When a limit blocks work, it stops, shows you the data, proposes
  options and waits (rule R17).
- **Plan approval in plan mode.** A checked plan is shown to you in the harness's plan mode before
  any block starts.
- **Levels come from the lane.** A block's level is the lane recorded with `jev ask lane`, never a
  category the plan author picks.
- **Climb early.** A heavy round climbs the coder at once; a coder never spends three rounds at one
  level.
- **One fix message per block.** See "One fix round per block" under
  [Fix rounds and the escalation ladder](#fix-rounds-and-the-escalation-ladder).
- **L0 never codes docs or contracts.** Those blocks start at `levels.coder_floor_docs` (L1).
- **Review cost is bounded.** One reviewer for risk 0–1; no multimodel review for docs blocks.
- **The close report is the tool's.** The close names each reviewed file and its ticket itself; a coder's hand line is only checked, never recorded.
- **Cost is watched all the time.** `budget.usd` per run, spend read after every block.
- **Coders do not push unless you said so.** `autonomy.coder_may_push` and
  `autonomy.coder_may_open_draft_pr` default to false, and `init` asks both (default no; the
  draft-PR question only after a push yes). Whatever the setting, a branch is handed back, pushed
  or put in a PR only after the block's checks and independent reviews pass (conditions (1)–(4) in
  `skill/references/code.md` §7, "The PR contract"). With push off a coder never pushes or opens a
  PR: it hands back its branch, and you or the orchestrator push it and open the draft PR. With push
  on and draft PR off, the coder may push its branch and hands back its evidence; you or the
  orchestrator open the draft PR from the pushed branch. With both on, a coder may push and open a
  **draft** PR itself. Marking it ready stays with the orchestrator, merging with you.

## Who does what

| Role | Level | Session | Started by |
|---|---|---|---|
| Orchestrator | the session you talk to | your own | you, through the skill. **It never codes, reviews or judges.** It dispatches, re-measures and records |
| Facts delegate | L0 | read-only shell, a read-only snapshot of HEAD plus `--sources` | `code-forge facts` |
| Coder | L0, L1 or L2 (the lane S1 picks) | the project tree | the engine (Solo, harness subagent, or `code-forge spawn`) |
| Reviewer, re-check | L2 | closed book: empty cwd, packet on stdin | the worker |
| Judge | L3 (a third provider in multimodel mode) | closed book, one turn | the worker |
| System 2 | L3 | closed book, one turn | the worker, `code-forge s2` |
| Plan author | L3 | closed book, one turn | `code-forge author` |
| L3 rung | L3 | a patch ≤ 80 lines, once per file | `code-forge spawn --level L3 --role coder` |
| System 1 | Jev, a small fast classifier model from TypeSafe (outside the ladder) | an API call, typed answer + probability | the worker or the orchestrator's own CLI call, never a coder |

Closed book means an empty folder, the packet on stdin and no tools. Codex (provider `openai`) always
has a shell, so it is refused for the reviewer, judge, System 2 and plan author unless
`review.allow_open_book_codex: true`. Codex coders and the facts delegate are unchanged.

**The levels:**

| Level | Typical work |
|---|---|
| L0 | facts, triage, trivial edits |
| L1 | a plain feature that follows an existing pattern |
| L2 | money, dates, tenancy, migrations, concurrency; also every file review |
| L3 | plan, harden, judge, System 2, the one-time patch rung. **Never a running coder level** by default |

`code-forge resolve L2` prints what a level maps to on your machine: provider, model, effort,
fallback, CLI.

**System 1 and System 2.** S1 is Jev (TypeSafe). It answers typed questions (`lane`, `risk`,
`security_sensitive`, `next`, `scope`, `defect`, `resolved`) in about half a second with a
probability. Default bands: confidence ≥ 0.90 with a clear margin ⇒ S1 acts; 0.60 to 0.90 ⇒ S2
checks the answer; below 0.60 ⇒ S2 decides alone. Without a Jev key, deterministic rules answer
what they can and S2 answers the rest (`system1.fallback: rules`, the default).

## Where state lives

| Place | What is in it | Committed? |
|---|---|---|
| `.code-forge.yml` (repo root) | provider, level matrix, review mode, gates, proof settings, key **references** | yes |
| `plans/` (`project.plans_dir`) | brief, facts sheet, plan, answers, block records | yes |
| `.code-forge/` (repo) | review queue (`queue/`), review results (`reviews/<run>/`), run mirror and coder logs (`runs/<run>/`), measurement exports (`export/<block>/`; `block close` deletes a closed block's export unless `proof.export.keep_after_close: true`, and `proof export prune --apply` deletes the ones no active run holds, B1223) | no |
| `~/.code-forge/runs/<run>.json` | the **authoritative** run record: active blocks, base sha, owned files, the pinned worker | no |
| `~/.code-forge/runs/<run>.key` | the per-run signing key, mode 0600 | no |
| `<code-forge home>/runs/<run>/review-state/<block>/` (default `~/.code-forge`) | each reviewed file's signed fix-loop state (round, level, open findings, stop), dir 0700, files 0600. Outside the temp root, so a temp sweep does not lose it. Every save also writes a signed `review.state` anchor row to the ledger, and the anchor carries the state (`state_body`). A file still at the old temp-root path is moved here on its first load only when it matches the file's latest `review.state` anchor; one that does not match is `tampered` and stays where it is. A missing one is rebuilt from that anchor (a signed `review.state_restored` row); an anchor with no `state_body` (an older run, or a state over 64 KB) leaves it lost: `doctor` warns, and the file needs the human's `block reopen` | no |
| `~/.code-forge/ledger/<slug>.jsonl` | the ledger: append-only, one JSON row per event | no |
| `~/.code-forge/logs/`, `installs.json`, `cache/` | init logs, the error log (`errors.jsonl`) and the last command names (`breadcrumbs.json`), where the skill is installed, model catalog cache | no |
| run temp root | `<tmp.root>/<run>/`, default `<os tmpdir>/code-forge/<run>/`. Empty cwds for closed-book sessions, the facts snapshot, pid registry. Swept by the next `run start` | no |

A new session takes over from the run record, then `code-forge ledger tail --slug <slug>`, then
the plan file. See `skill/references/continuity.md`.

## Security in short

- **Keys only where they are needed.** `.code-forge.yml` holds references (`env:NAME`,
  `keychain:<name>`, `op://…`, `user`), never values. Keys resolve in this order: environment →
  OS keychain → 1Password (cached for `keys.cache_hours`: whole hours, default 8, at most 24;
  `keys set --op … --cache-hours <1-24>` sets the stored expiry for that one key) → ask at setup.
  On every read the CLI, worker and doctor cap a cached key at `keys.cache_hours` (8 when unset),
  so lowering it shortens an existing cache at the next read, and a longer `--cache-hours` only
  holds when the config allows it; only a reader that passes no hours (the setup wizard) caps at
  the 24 h maximum. They resolve only in the worker and the
  orchestrator's own CLI calls. Under 1 hour left, `keys list` (one stderr `WARN` line with the
  `keys set <name> --op <ref>` command; the index keeps the `op://` reference, never a value) and
  `doctor` (a `WARN` keys row with a fixed text, no reference) warn. When the cached key expired
  and 1Password does not answer, `jev ask` ends with one line naming the expiry time and the exact
  `code-forge keys set jev --op <ref>` re-link command.
- **Coders get no keys.** A coder process receives neither the Jev key nor the signing key.
- **One forbidden list, rendered per harness.** Force pushes, `git reset --hard`, `git stash`,
  `rm -rf` outside `.code-forge/`, reading `~/.code-forge/runs/`, starting a worker, `run start`, `run reload`,
  `block waive`, `block reopen`, `autopilot`, writing review results, and more. It becomes each
  CLI's own deny rules (`--disallowedTools` for Claude, an execpolicy rules file plus prose for Codex), is copied into
  every brief, and is grepped from every transcript at `block close`. A hit is a `rule_break`.
- **The Codex coder's sandbox.** A Codex coder writes only in the project tree
  (`-s workspace-write`, with `$TMPDIR` and `/tmp` excluded). That is profile `workspace`, the
  default: no key gives today's argv. `coder.sandbox.profile: toolchain` adds one `--add-dir` per
  `coder.sandbox.add_dirs` entry, for a build cache or a package store. An entry is refused
  (`sandbox-dir-refused`) when it is `/` or your home directory, or is, holds or sits inside
  `~/.code-forge`, `~/.codex`, `~/.ssh`, `~/.gnupg`, `~/.aws`, `~/.config`, `~/Library/Keychains`,
  the run's temp root or the session `CODEX_HOME`, so `~/Library` is refused too. `~/` expands
  against HOME, each entry becomes an absolute realpath, and a symlink is judged by its target.
  `profile: full` runs `-s danger-full-access`, which turns the Codex sandbox off: the coder
  writes anywhere you can, with network as the CLI allows, and like the Claude coder only the
  deny rules, the transcript grep and the gates limit it. The argv keeps the `$TMPDIR` and `/tmp`
  exclusion flags, which Codex ignores there. Under `workspace` or `full`, `add_dirs` is unused
  and `validate` warns `sandbox-dirs-unused`. The Claude and Grok coders do not change.
  `doctor` prints no `coder sandbox` row without the key, one INFO row with it, a WARN row for
  `full`, and a no-effect INFO row only when a Claude or Grok coder is configured. The key is fixed for the run: `run reload`
  refuses a change, and `spawn --role coder --run <r>` stops with `sandbox-changed` when the live
  value differs from the run's snapshot. Without `--run`, spawn reads the live config.
- **Signed rows.** Every gate-relevant ledger row carries an HMAC made with the per-run key. A
  forged, edited or stale approval is refused, and a replaced worker stops the block.
- **Closed-book reviews.** Reviewers, judges, System 2 and the plan author get no tools. Codex
  cannot run that way, so it is refused for those roles (`validate` warns, `doctor` fails its
  isolation row) unless you set `review.allow_open_book_codex: true`.
- **A local, cleaned error log.** Failed verbs are logged on your machine with flag names only,
  never values, and with paths, project names and 1Password references replaced. Nothing is sent
  unless you run `logs report` and say yes. See [privacy.md](privacy.md).
- **Same-user boundary only.** A process running as your OS user can read the key file. The
  signature makes tampering deliberate and visible; it does not make it impossible. `doctor`
  prints `signer: same-user boundary only` on every full run. For a real boundary, run coders as
  a second OS user or in a container.

Details: `skill/references/security.md`.

<!-- B1011 -->
Evidence passes require the owner's opt-in `human_check.autopilot` section before
`run start`; the entire section is frozen and `run reload` refuses changes.
Defaults: `enabled: false`, `require_proof: true`, `proof_dirs: []`,
`exclude_waits_for: []`, `require_separate_prover: true`. Enabling requires a
non-empty list of proof roots; v1 refuses `require_proof: false`.
Human-check clauses may set `approval: design|device` (only on `kind: human_check`).
Design approvals remain owner-only. See [the opt-in example](../examples/autopass.yml).

With the frozen owner opt-in and an active `human-pass:evidence` grant,
`block auto-pass <id> --run <r> --proof <file> --note <text>` verifies green gates,
current file approvals and separate QA evidence, then clears non-design checks
without a terminal. `--clause C<n>` may be repeated; `--dry-run` lists every check
without writes. Partial passes preserve remaining owner checks. See
[Auto-pass on green evidence](autopilot.md#auto-pass-on-green-evidence) for the
proof header and path restrictions. Every pass is signed as autopilot, with the
proof and evidence hashes; the human verbs retain their guards.

Autopilot evidence passes appear separately in `run status` and `run human-checks list` (`auto_passed`), the binnacle, and the full log. `run human-checks audit --run <r> [--json]` re-hashes each signed pass’s proof and evidence (`ok`, `changed`, `missing`). The owner can revoke one clause, or all passed autopilot clauses of a block, with `run human-checks reopen --run <r> --block <id> [--clause C<n>] --note "<reason>"`. This needs an active run, terminal confirmation and no active grant; there is no `--yes`. Its signed `human_check.reopened` rows make the checks open again. An unlanded closed block returns to `awaiting_human_check`; a landed block stays closed and needs a stop or fix. Open checks hold `run end` in either case. Reports mark autopilot completions `autoPassed: true` with `humanWaitMs: null`.

When a lane predates a release, the CHANGELOG union driver merges by release section: new lane entries stay in `[Unreleased]`, while unchanged shipped entries stay in their released section (B1021).

<!-- B1035 -->
Spend checks emit one `budget.warn` ledger row at each reached 50%, 80% and
100% threshold (`threshold`, `scope`, `budget_usd`, `spent_usd`). The run
budget uses `scope: run`; autopilot caps use `coding` or `review` and carry
`grant_id`. The binnacle timeline and full log show one warning per row.
Ledger rereads suppress repeats across processes; a new grant gets new
category thresholds. Legacy run `budget.warning` rows count as the 80%
warning. Crossing several thresholds at once records each. Reservations do
not count as spent. The run still refuses new sessions at 100%, and each
category retains its configured `stop_at` (even when below a warning).

## Automatic mode at run start

`code-forge run start --task plans/cart.brief.md` reads the task brief and checks
risk, understanding, containment and whether another coder could resume from its
git diff. It prints the selected mode and reason and signs `run.mode_auto`.
Uncertain, missing or failed classification selects plan mode. The task file is
relative to the workspace root and is limited to 64 KiB; larger files select plan.

Owner choices `--brief`, `--plan` or `--mode brief|plan` bypass classification,
even when `--task` is absent or unreadable. Mode flags cannot be combined. The
selected mode remains fixed for the run. See [brief mode](brief-mode.md).
