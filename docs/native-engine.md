# Go engine

The Go `proof red-green --flake N [--load K] [--child-fault <command>=<fault>]` path measures repeated assertion RED and N/N GREEN for a selected Go test file, signs its counts and current hash, and stops its owned load on exit or interruption. See [flake proof](proof.md#flake-fixes).

For a test-only block whose product fix is already in the block base, use
`code-forge proof red-green <block> --run <r> --test <file[::case]> --red-base <git-ref>`.
The ref must resolve to a commit and be an ancestor of the block base. RED keeps
current tests, testdata and fixtures while restoring every differing product
file to that commit; GREEN restores the tip. Only an assertion failure followed
by GREEN proves the test. Missing Go tip symbols get the same zero-value stub
pass as revert (RED kind `stub`); a build stubs cannot repair is not RED. Panics
are invalid RED, and this path never tries repairs or fixture fallbacks. A passing
ancestor remains unproven. `--mechanism assertion-deletion` cannot be combined with `--red-base`.
The signed row and JSON record `mechanism: red-base` and `red_base` as the full
commit SHA, with coverage for the selected test file.

All seven [`design` commands](design.md) run in Go. Gallery build, check and status share discovery and local-link policy; design-owned blocks run an in-process design gate, and human-pass validates their owner approval lock (B1067).

## Fast lanes

`code-forge lane start --cwd . --base <combine-tip> --run <id>` runs in Go and
starts the existing review worker and a brief run. Supply the newest combine tip,
or main when no combine is open; the command does not discover the integrator's
branch. HEAD must equal that commit in a clean branch other than main/master.
Use an existing lane checkout and `proof.isolation: export`; the command records
the resolved base and branch in `run.lane` and signs `lane.start`, without editing
configuration. The frozen block limit defaults to `lane.max_blocks: 2`; `--max-blocks <n>` overrides it with a positive integer.

`code-forge lane pin --run <id> --base <sha>` pins an existing run-start run.
HEAD and every recorded block base must descend from the supplied base; refusal
names the offending block. The limit accommodates all existing blocks, including
lanes with three or more. Pinning preserves signed review and close requirements.

Open, review and close blocks with the usual commands and run id. A lane allows
the recorded maximum number of distinct blocks, including closed or stopped blocks. Each new block
uses current lane HEAD, which must descend from the pinned combine tip and remain
on the recorded branch; an explicit block base must equal HEAD. Commit the first
block before opening the second. Keep the lane on its original history for combine.

Lane gates use the existing named Go selector even without `--changed`. They
refuse `--full`, `--packages`, or a configured test runner for which named Go
selection is unavailable. Changed test files, block-id tests and explicit
acceptance tests select the names; list related tests that fake or pin a changed
function in acceptance or `block open --tests`. Reviews and close checks still
apply. `block land` refuses lane runs before merging, pushing or watching CI.
Supported named runners are direct `go test` and `go run ./cmd/cf-gotest`
(including `go -C native ...`). Lane block opens skip the per-block base CI
lookup: the supplied combine tip is the integrator's trust boundary, and the
second block builds on the first local commit without needing lane CI.

`code-forge lane ready --run <lane-run> [--json]` checks a clean checkout on the
recorded branch, ancestry from the pinned base, one to the recorded maximum closed blocks, and new
blobs no larger than 5 MB. Every commit must name its block (`B123: ...`), follow
its open time, and change only that block's owned paths. Every block needs signed
dispatch and close rows, and each surviving file with a net change from the pinned
lane base needs a signed approval
and successful review result for its bytes at that block's last commit, or a
later signed close snapshot descended from it. Later
denials and open findings still block readiness. Files restored to the lane base
need no review or proof, matching block close's net-diff file rule (B1289).
Deleted files need no review.
Proof checks reuse block close's tree-aware rules and each block's effective base,
so signed fixture proofs count while truly unproven files still block readiness (B1177).
Only the run's recorded blocks count toward its block limit and closed-status checks.
Imported commits, including merge commits, use the same signed closed-change ownership
as block close (B1181). A shared path updated by an own block instead needs that block's
committed-content review and must still match its reviewed version at HEAD. Signed
own closes also account for paths reviewed after importing a merge; later
unowned committed edits refuse readiness (B1155). Closed-change ownership also follows automatic merges of
multiple signed closed origins, even when the combined file matches no single tip
(B1180). Merge parent versions must have trusted provenance and the result must match
Git’s automatic merge; unsigned resolutions, later unowned commits and dirty files
still refuse. Files the current run owns continue through its own review checks.
Readiness does not write state or run tests. The workspace must be the repo root.

Start an ordinary active run on a separate clean integration branch in the same
repository, then run `code-forge lane combine --run <integration-run> <lane-run>...`.
Configure a repository-local commit identity with `git config user.name 'Your Name'`
and `git config user.email 'you@example.com'`. Combine checks author and committer
identity before creating a trial checkout; inherited `GIT_*` overrides and global
git configuration are excluded from its git children.
Lane bases must already be ancestors of the integration tip. It validates every
lane before merging, rechecks each tip, uses the existing land merge precheck
and conflict resolution, runs the full test set of every touched Go package (including examples and
fuzz seeds, plus the CLI package for command vocabulary checks) in the combined trial
tree after each merge, then runs `land.regenerate` once and commits its output.
After the integration fast-forward succeeds, combine captures every merged lane run’s
confirmed memory lessons into the integration store (unless `memory.enabled: false`).
It verifies signed events and review payloads in the source lane workspace; replay
uses the existing event counters, so prior capture never duplicates a lesson or hit.
A capture error reports that the lanes are already merged. Fix the capture error
and repeat the same combine command: already merged lanes replay only capture,
without rerunning merges, tests or regeneration. Failed trial merges capture nothing.
It fast-forwards only the integration branch after all local checks pass and
signs `lane.combine`; lane branches are never rebased or moved. Conflicts and red
tests leave the integration branch unchanged. Red tests use the existing single
fix finding mechanism. A dirty trial is preserved with its path printed.

The default combine remains local. Finish the signed generated tip with
`code-forge lane combine --finish --run <integration-run>` (no lane ids). It runs
the existing standalone review flow in a detached checkout, independently of lane
approvals, and signs the approved base/tip pair. Consecutive combines retain the
earliest unpromoted base, so the review covers every delta in a rolling wave. Review must approve actual files;
no-change, denied, stopped or unavailable results cannot promote the tip.

Finish then uses the land CI helpers for this exact combined SHA, with
`land.ci_remote`, `land.ci_branch_prefix`, `land.ci_workflow` and `land.ci_wait`.
It may push one combined CI branch and open a draft PR when that SHA has no CI;
it reuses existing green CI and refuses known-red allowances. A timeout can be
resumed with the same finish command without repeating an approved tip review.
No lane CI is needed. Once CI is green, finish rechecks the signed tip, branch,
and both checkouts, then fast-forwards local main with the existing land ref guard.
It uses main's clean checkout or creates a temporary one if main is not checked
out. It never pushes main. Dirty checkouts, moved tips or a main advance after
the combine base refuse promotion. Repeating a completed finish is idempotent.
Review and CI hold no block lock; a dirty failed review checkout is preserved
and printed for inspection.

Go test children launched by `cf-gotest`, `cf-redgreen` and Go test gates receive a
disposable HOME, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1` and
`GOTOOLCHAIN=local`. Inherited Git overrides are removed; fixtures must configure
their own repository identity and use the repository's minimum Go version.
Build and module caches remain shared; the temporary HOME is removed after testing.
Other test gates (such as sh, npm, Gradle and xcodebuild) retain their inherited
HOME and configured environment overrides.

## What it is

In 0.17.0, the npm `code-forge` command starts the Go engine first.
The engine is a binary: a program that is already built for your computer.
You do not need to install Go. npm installs the package, so the install needs npm (any
Node that runs npm) and nothing more; code-forge itself never runs Node (B690d, B690b, B760): no
`node --version`, no Node script and no Node fallback. The status helper refuses the one case
it cannot order like the old Node code (two or more listed blocks with an id outside printable
ASCII) with the report line below (B690a).

The command works in three steps:

1. The shell entry finds `code-forge-native` for `<platform>-<arch>`.
   The platform is the operating system. The architecture, or arch, is the
   processor type. The binary ships in its own npm package (B606); see
   [Platforms with a binary](#platforms-with-a-binary) for where it looks.
2. If that file exists and can run, the entry starts it. The binary is
   required (B569): with no binary for this platform and arch, a missing file
   or one without execute permission, the entry runs no Node. It prints one
   message on stderr that names `<platform>-<arch>`, the expected path and the
   fix (`sh <package>/scripts/install.sh`, then `npm i -g @codedology/code-forge`
   if that fails), and exits 69. No verb exits 69.
3. Go runs a command if its public route table lists that command.
   Since B690a Go never starts Node. A verb Go does not know prints
   `code-forge: unknown verb "<verb>"`, the line
   `usage: code-forge <command> [options] [arguments]`, then `Verbs:` and one
   line per visible verb of `code-forge help` (since B878: not the hidden
   `land` and `native-status`), and exits 2 like any usage error (exit 1
   before B878). A case that used to hand over to Node (the
   "Refused in Go" column below and every "goes to Node" or "hands over" case
   on this page) is refused instead: Go prints one line on stderr,
   `code-forge: <command> is not supported in this case yet (<reason>). Please report it: code-forge logs report`,
   writes nothing on stdout (with `--json`, the one refusal line below),
   changes no state, ledger or queue file, and exits 1. The exit code is the number that tells the shell whether a
   command succeeded. Go still records the case in the hand-over log (see
   [See hand-overs](#see-hand-overs)).
   Where Node answers with a usage error (exit 2), Go prints the same usage
   text and exits 2 instead of refusing, and writes no hand-over row (B690a fix1):
   an unknown or missing `block` subcommand (the `block` usage, which now also
   lists `--dry-run` for `close` and `human-pass` and the `settle` line), an
   unknown `review-file` flag with a value, an unknown flag or a missing id or
   `--run` for `block close` and the human `block` verbs, even when the text
   looks like a secret, and `logs` or `init` arguments that are not UTF-8,
   which Go decodes as Node does (each bad byte becomes U+FFFD). Text that
   looks like a secret in a refusal line or in the unknown-verb text is
   masked only when the command registered that secret, as in Node.
   Since B895 every unknown-flag refusal also prints the command's usage
   (the usage `code-forge <command> --help` shows) and exits 2:
   `<command>: unknown flag "<flag>"`, then the usage lines. `models`,
   `validate` and `resolve` print that line for a flag instead of
   `[code-forge:error] unknown argument` or `unknown level`, and
   `block settle` quotes the flag like every other verb.

Since B872 every refusal of a command run with `--json` (before any `--`) that
prints nothing on stdout also prints exactly one compact line there:
`{"ok":false,"error":<the refusal text>,"next":<command or null>}`. The exit
code and the stderr text are unchanged. `error` is the stderr text (a
registered secret masked); `next` is the first `code-forge <command>` that
text names, `code-forge <verb> --help` for a usage error (exit 2), or null.
A command that already answered on stdout (its own `ok:false` JSON) keeps
its answer, and without `--json` nothing changes.

Since B874 every `--json` answer is one compact JSON line: `autopilot status --json`,
`autopilot log --json`, `autopilot binnacle --json`, `report --json` and `run status --run <id>`
(JSON with no flag) no longer print indented JSON over many lines. Files written by
`report --export`, `outcome seal` and the run records stay indented.

The skill's `forge <verb>` shim (`skill/scripts/forge`) starts this same shell
entry, `bin/code-forge`, so skill verbs run in Go too (B547). With
`CODE_FORGE_BIN` set to `bin/code-forge`, or to a `bin/code-forge.mjs` that has
the `code-forge` entry next to it, the shim starts the entry as well. Since B690b
the shim never runs Node: a `CODE_FORGE_BIN` naming a `.mjs` file with no
`code-forge` entry next to it stops with exit 127 and the install line.

The public route table currently serves these read commands:

- `status`, `status --json` and `status --run <id>`. Go reads the run files
  from disk. It does not need the daemon and it never takes a lock.
  Since B452, Go also prints a run record that is a JSON array, a spend that
  adds up to infinity, and every error Node prints for a broken run file.
  Since B690b a run with listed block ids outside printable ASCII runs in Go
  too: printable ASCII ids first in their usual order, the other ids after them
  by UTF-16 code units (Node sorted those with ICU).
- `logs path`, `logs [--last] [--json]` and `logs summary`. Since B704 an
  `errors.jsonl` entry with a lone surrogate escape reads in Go like
  `JSON.parse` (`--json` writes the escape back, text output writes U+FFFD as
  Node's stdout does); `logs report` with such an entry still goes to Node
  (`logs-decode`), since its issue text and argv carry U+FFFD there. Go uses the
  known-fixes table built into the binary (B688).
- `ledger tail` and `ledger calibration` (B457). Since B704 a ledger row with a
  lone surrogate escape reads in Go and `ledger tail` writes it back as the
  escape like Node; a `ledger stale`/`scan-git` row whose file or block holds
  one still goes to Node (`ledger-rows-format`), since git names and the
  written rows meet U+FFFD there.
- `review-file --wait <ticket> [--max <n>s]`, `review-file --help`, `--cwd`,
  usage errors and the "not inside a git repository" refusal.
  Since B727 a done marker, a review result (its path opened in Node's U+FFFD
  form) or a worker registry entry with a lone surrogate escape reads in Go
  like `JSON.parse` and the result is written back as the escape, as Node
  does; a worker whose `run` holds one still goes to Node, since that run
  reaches stderr text there.
- `review-file --wait-block <id> --run <id> [--max <n>s]`. When the daemon is
  turned off, cannot be reached or gives an unusual answer, Go joins the block
  itself: it enqueues each missing ticket and prints the same JSON as Node.
  Since B717, when a live worker serves the run, Go also restarts a stopped
  review that has findings and whose content changed, as Node does: the signed
  automatic `review.reopened` row (`by: auto`), the new ticket and the
  `auto-requeue <file>: ...` line on stderr. A refusal (such as
  `reopen-already-recorded`) prints Node's JSON and exits 1. Since B730 the
  TypeError Node's `reviewIdentity` throws for two queued attempts of the
  current content (an `enqueued_at` that is a number, `null`, missing or an
  object) prints Node's refused JSON (`error`, exit 1) in Go, in the join and
  in its requeue. Go hands over to Node only when the run files have a shape
  Go does not read (since B727 that includes a run record with a lone
  surrogate escape, whose values reach paths, git argv and ledger names; a
  surrogate pair escape reads in Go).

Since 0.19.0, it also serves these write commands. Go writes the same files,
locks and signed ledger rows as Node.

| Command | Runs in Go | Refused in Go (not supported yet; handed over to Node before B690a) |
|---|---|---|
| `review-file <file> --block <id>` | Enqueue, with `--fresh`, `--answers`, `--of` and `--rebase-check`, and a cached result that needs a fresh ticket. Since B452, enqueue in a block worktree also prints Node's refusals in Go (`worktree-malformed`, `worktree-missing`, `worktree-not-dir`, `worktree-branch-mismatch`, `worktree-foreign`, `worktree-workspace-missing`), and a private run record that is not JSON gives `run-record-unreadable`. Since B645 a file whose review was reopened (a ticket with `reopened_at`) enqueues in Go like Node's `reviewIdentity`: it reuses the latest reopened attempt, retires each earlier matching ticket enqueued at or before the reopen with a `superseded` marker, stamps the new ticket after the reopen and prints `reopened_at`; `reopened_at` is read like Node's `Date.parse` (a date-only form too). Since B706 an unknown flag holding a value (a path, a 1Password reference, an email, a no-break space) prints Node's usage error (exit 2) and is logged by Go with Node's redaction, scrubber and fingerprint; it no longer hands over (`enqueue-flag-redaction` is gone). Since B730, when two queued attempts of the file's current content make Node's `reviewIdentity` throw (an `enqueued_at` that is a number, `null`, missing or an object), enqueue and `--fresh` print Node's refused JSON (`error` with the TypeError's message, exit 1) in Go and write nothing. Since B826 an enqueue with `--run`, a `--wait` on a ticket and a `--wait-block` with no live worker for an active run of the repository start the run's worker as `run start --add-worker` does (same lock, `review.workers` limit and pin; four coders at once start one worker) with one stderr line `review-file: no live worker for run <r>; started worker pid <n>`, then queue or wait as usual; when that start fails the answer stays `worker_down` (exit 3) with `start_error` and `fix: code-forge run start --add-worker --run <r>` in the JSON and on stderr; an ended run still answers `worker_down` and starts nothing. | A git that cannot run in the worktree, a run record or worker `run` with a lone surrogate escape (B727: other lone surrogates in done markers, results and the worker registry read in Go), and other state that Go cannot read or does not expect. |
| `block claim`, `block stop` | Plain claim and stop, active autopilot grants, pending approvals and `hooks.on_block_end`. Errors print and go to the error log in Go; `--auto` and `--auto-claim` are unknown flags (exit 2), as in Node. | State that Go cannot read or does not expect. `block stop` with a daemon socket runs in Go and the done file takes the serving daemon's rows (B470). Go writes nothing before it hands over. |
| `block open` | Open with or without `--level`, `--after`, `--after-outcome` and autopilot grants, including the worktree. `--help` and `-h` print the usage; an unknown flag is a usage error (exit 2); errors, including a missing `--acceptance` file, print and go to the error log in Go. A block that is already open (or awaiting a human check) is refused with `block <id> is already open` before the level lookup, so a call with no `--level` no longer says `no autopilot level recorded` (B881). Since B942 a new worktree block with no `--base` and no `proof.worktree.base` starts from the newer of local and origin's base branch (fetched; diverged tips refuse `base-diverged`). | A YAML form in the acceptance file whose output Go does not reproduce byte-equal (a directive, an explicit tag, a collection as a key, a tab, a quoted scalar over several lines, keys that Node and Go judge duplicate differently, a BOM or bytes that are not UTF-8, a syntax error Go words differently: `open-acceptance-yaml`); a `code-forge.pipeline.yml` of such a form, outside the pipeline schema (AJV's wording) or with an unnamed read error (`open-pipeline-form`); an outcome contract with an unnamed read error (`open-outcome-form`; a schema problem or non-UTF-8 text is named since B873); a torn middle ledger line with no `--level` (`open-level-ledger`); no `HOME` and a user database lookup that fails (`open-home-lookup`); a brief path Go cannot make absolute (`open-brief-cwd`); and run state that changes under the lock. A `--brief` that is missing, under a file or a directory prints Node's realpath or read error in Go (B470). Since B581 these run in Go with Node's output: an empty `proof.worktree.dir` or `base`, a `--after` status that is not text (JavaScript's `String()`), a claim row whose path is not text, the signer key and ledger checks with no `--level`, the brief's loop, name-too-long and read errors, the acceptance YAML (Node's message alone), the pipeline read and YAML errors, the outcome read errors, no `HOME` (the user database home) and a block id such as `__proto__`. Go writes nothing before it hands over. Since B797 a new coder worktree gets the ref guard: a git `reference-transaction` hook in the repository's hooks folder plus a marker in that worktree's git dir. In a marked worktree the hook refuses any change to `refs/heads/<base branch>` (`git branch -f`, `update-ref`, `reset` on it, `fetch` into it, delete) and to other block branches of `proof.worktree.branch`, naming the ref and the safe command (`git fetch origin`, then read `FETCH_HEAD`); the main checkout is not marked, so it is not guarded. Only `block land` and `cf-release release` and `docs-block` pass, with the token from `<git common dir>/code-forge-guard/token` in `CODE_FORGE_REF_GUARD_TOKEN`. Another tool's hook is kept and the guard stays off; the open never fails over the guard. Since B920 a new block's base must have green CI when `land.require_ci: github` is on (red, no run or still running refuses before anything is recorded); with the gate off a red base or one with no run prints a `warning:` line. A base that is red only by macOS jobs that got no runner, plus the `test-times` failure they cause, opens with a valid signed local macOS proof for it and prints the proof line; without one the refusal names the `ci mac-proof` command (B1416). The proof also covers a base whose CI still goes only because macOS jobs wait for a machine (B1418). A review-only block opened by `review --staged` or the commit/push hooks skips the base-CI check when `CODE_FORGE_REVIEW_ONLY_BLOCK` equals the block id, since it has no coder and builds nothing (B1392). |
| `block close` | Agent close, `--decide`, `--no-require-reviews`, `--auto-claim`, `--remove-worktree`, human close, external review, hooks and grants. The review gate also judges review caps, reopened and unwaived findings, agent and autopilot waivers, `review.agent_waivers.require_ack`, accepted rule hits, old result files and an amended acceptance in Go. Close prints the agent waiver, agent reopen and accepted hit lines and JSON keys. `--help` and `-h` print the usage; `--help=value` is an unknown flag (exit 2), as in Node. A light block is checked against `light.max_files` and `light.max_lines` in Go (B451). The gate reads only the closing block's rows, as Node does, so another block's rows never send the close to Node, and a `rule_break` row whose id or rule is not text gets Node's `rule_break row: <String(id)>` detail (B451). Since B622 `block close <id> --run <r> --dry-run [--json]` is Go only: it runs the close checks, writes nothing (no ledger row, run record change, lock, breadcrumb or error log), never asks the owner or hands over, and prints the blockers in the `block ready --json` shape with `dry_run`, `verb` and each blocker's `clears_by`; it exits 0 when the close would pass and 1 when it would not. A close Go would hand to Node is the `dry_run_unsupported` blocker, a `close.require_human` close with no grant the `owner_confirm` blocker; `--dry-run` with `--auto-claim` or `--no-require-reviews` is a usage error (exit 2); since B744 `--dry-run` with `--decide` prints Node's `block close: unknown flag "--dry-run"` (exit 2), as Node's close has no `--dry-run`. Since B744 secret-like text in `--run` or `--reason` (such as `sk-ant-...`) and a coder report with secret-like text run in Go: Node prints such text as given and masks only registered secrets, so Go prints Node's text (such as `block close: no run record for <id>`) and the signed `coder.tests` row masks the run's signer key as `[REDACTED]`. | This block's review rows that Go cannot read exactly like Node: an object or array `decision` that is not read in ledger order, a review date in a legacy form with a day outside 1–31 or minutes or seconds over 59, a late or cap row whose file, finding or open id is an object or array (or a non-text file Node cannot quote, such as a number from 1e21 up), an ack digest in a non-Latin script that matches only in an order other than Node's sorted one (`close-ack-digest-order`), and `--decide` with a late row whose file and finding are not text. Since B498 an ack digest in Node's Latin `localeCompare` order, an object or array `decision` (printed with Node's key order), V8 `Date.parse` rollover and 2-digit forms (from a Node table), late and cap rows whose file is empty, a number or false or whose finding is missing or not text, the stderr and stdout line order on a shared terminal, and `--auto-claim` claiming before a later refusal (transcript read, `--worker-pid`) run in Go as in Node. Since B493 a late finding with no file, the legacy `toUTCString`/`toString` date forms, a non-ASCII file name in an ack digest, `--auto-claim` on a run with an autopilot record (the grant expiry check runs before the claims), a transcript that runs the `hooks.on_block_end` command (Node's `rule_break`; Go close used to skip this check and close) and `--auto-claim` with `close.require_human` at a terminal (Node's prompt and answers) run in Go. Codex JSON transcripts, the `code-forge-reviews-write` rule and an unreadable `--transcript` run in Go (B466). The block worktree refusals (malformed, missing, not a directory, other branch, another repository, no workspace directory), ledger null and scalar rows and an unreadable rotated ledger file run in Go with Node's messages (B470). Since B583 a transcript that is not valid UTF-8 (plain text or a Claude Code log, decoded as Node's `readFile(file, 'utf8')` does), a Claude Code log with an escaped surrogate pair, and agent waiver and reopen rows whose reason, verdict, file or finding holds an object or array (printed in the `--json` close audit with the ledger line's key order) run in Go; a Claude Code log with a lone surrogate escape still hands over (`close-transcript-format`). Since B587 a changed file that `review.exclude` (or the default lock-file list) matches closes in Go: it leaves the review set, keeps its proof check, gets a `gate.review_excluded` close row and a `not reviewed (review.exclude <rule>): <file>` line, and an npm `package-lock.json` or `npm-shrinkwrap.json` gets Node's lock check (not JSON, not an object, entries not objects, a `resolved` URL that is not HTTPS on `review.lockfile_registries`, missing integrity) with Node's `lockfile` blocker and fix; `close-excluded-file` now hands over only for a `review.exclude` that is not a list of text, and the new `close-lockfile-format` hands over a lock Go cannot judge like Node (a problem naming a key with a lone surrogate escape, which Node prints as U+FFFD, or a lone surrogate in a URL host; since B728 any other lone surrogate escape in a key, URL or integrity is read in Go as `JSON.parse` reads it, a `resolved` that is an array or a URL form outside the proved WHATWG subset such as user info, IPv6, IPv4 or IDN hosts, `review.lockfile_registries` that is not a list of text). Since B590 a late or cap row whose file, finding or open id is an object or array, or whose non-text file Node cannot quote, closes in Go as in Node (an object prints as `[object Object]`, an array joined; a file Node cannot quote ends with Node's `block close: arg.replaceAll is not a function`, exit 1, nothing written), a plain-text or Codex transcript with JavaScript-only whitespace (NBSP, U+2028, U+3000, a BOM, `\v`) is split on JavaScript's `\s` instead of handing over, and a routine close (`close:routine` grant) prints the `opened before` warning once per gate load and joins every routine failure into the `close-not-routine` reason, as Node does. Since B645 a file with a signed `review.reopened` row closes in Go: close queues the latest reopened attempt (retiring earlier attempts as `superseded`) and waits on it, and the `--auto-claim` join reads the block's reopen rows like Node's `waitBlock` (human, agreed agent or automatic requeue; latest `ts` per file) and enqueues the attempt after the reopen instead of handing over. Since B717 a file whose latest attempt stopped no longer hands over: the `--auto-claim` join restarts a changed stopped review with findings first, as Node's `waitBlock` does (signed `review.reopened` row with `by: auto`, new ticket), and close's own requeue before the gate runs in Go too; when that join does not finish (for example the worker is down), close prints `block <id> open: automatic requeue did not finish` and exits with the join's code, as in Node. Since B630 a file approved only by a substitute review (`source: substitute`) counts only under an active autopilot grant with scope `review:substitute`, its signed `autopilot.decision` row and green gates (no gate blocker, a signed green `gate.done` row); otherwise close refuses with a `substitute_review` blocker whose fix is `code-forge autopilot start --run <run> --until '<time>' --delegate L2 --allow review:substitute`. Since B684 the owner's close at a terminal runs in Go like Node: `--no-require-reviews` asks `Close block <id> of run <run> WITHOUT the per-file review checks? Only the owner may say yes.` after the read-only checks, refuses while an autopilot grant is active (`--no-require-reviews is refused while an autopilot grant is active on run <run> (stop it first: code-forge autopilot stop --run <run>)`), exits 2 with no terminal and 1 on `no` (`cancelled — the review checks stay on`), and on `yes` writes the signed `gate.reviews_waived` row (`by: human`) and closes with only the proof and test gates; `--decide` acknowledges counted agent waivers (`review.agent_waivers.require_ack`, one signed `agent_waivers.acked` row), prints the block's scope warnings (`WARN block <id>: ...`) as Node does, and reads a grant Go's reader refuses with Node's `grantState` (an active one refuses `--decide` at a terminal). Since B697 these run in Go too: `--auto-claim` with `--no-require-reviews` at a terminal (the question after the read-only checks, the grant expiry and refusal, then the claims, the signed `gate.reviews_waived` row and the close; a claim scope that cannot be checked counts as no extra files, as in Node); `--decide` waivers for review caps, late findings, invalid autopilot waivers and unwaived findings (one signed `review.waived` row each, `by: human`, the severity `unknown` when no row records one), claims read from a review's signed ticket result file, an ack over waiver rows with a ticket, accepted transcript hits (`<transcript> <rule> severity rule_break line <n>: <line>` in the list, a signed `rule_break.accepted` row with the line's SHA-256), Node's waive prechecks (`waive-not-owned`, `waive-unknown-finding`, a finding id or file usage error, exit 2, nothing written) and a grant `until` that is absent, null or an object (Node's `NaN`, so the grant is active and `--decide` is refused); `human_checks` of any shape closes as Node's `.length` judges it (a nonblank string awaits one check per character, a number or plain object closes, a list of mixed values prints each with `String()`). Since B709 a grant `until` Go's strict reader refused closes in Go as Node dates it: a date-only `until` (`2020-01-01`, UTC midnight) and the plain legacy forms V8's `Date.parse` reads (`2099-06-01 10:00`, `2020/01/02 10:20:30`, `1/2/2020 10:20`, `Jan 2 2020`, `January 2, 2099`, `2 Jan 2020`, a leading weekday, an optional `Z`, ` GMT` or ` UTC`; local time with no zone) expire, stay active, refuse or ask as Node does, in a plain close, a `close.require_human` close, `--no-require-reviews` and `--decide`. Since B714 these run in Go too: `--decide` with a late or cap row whose file and finding are both truthy and one of them is not text gets Node's waive precheck refusal (`a finding id is required (letters, digits, . _ : -)` or `--file is required`, exit 2, nothing written; the pair is keyed by its template text and a `proof` finding is skipped); `--decide` with a transcript hit read from a path with a control character is refused with `--transcript must not contain control characters` (exit 2); `--decide` labels with control characters print as in Node; and `human_checks` that is an object with its own `length` key awaits or closes as Node's `.length > 0` reads it (JavaScript's number reading: ` 3 `, `0x10`, `true`, `[1]` or `Infinity` await; `abc`, `null`, `[]`, `[1, 2]` or a negative number close), an awaiting one ending with Node's `block close: entry.human_checks is not iterable` (exit 1, after the `block.close` and `block.awaiting_human_check` rows). Since B716 signing a `--decide` decision row never hands over: its rows hold only text and finite line numbers, which always sign and verify (invalid UTF-8 becomes U+FFFD on both sides), so the old sign-error hand-over had no reachable case and is gone. B716 fix1: the Go ledger reader keeps a lone surrogate escape (`\ud800`, as Node's `JSON.stringify` writes it) as Node's `JSON.parse` does instead of turning it into U+FFFD, so a signed row with a lone surrogate in its text, Node's or Go's, verifies at the close gate as it does in Node. Since B718 close reads the review queue as Node's `closeBlock` does, so `close-queue-refresh` is gone: a queued ticket Node's `readTicket` refuses ends the close with Node's message (`block close: ticket <id> is not readable JSON`, `... names a tree that is not an absolute path`, `... does not match its id`, `... has an unknown kind`, `... names no valid finding ids`, `... has an invalid acceptance revision`, `... has an invalid reopen timestamp`, or a ticket path's `file must ...` refusal; exit 1, nothing written), a queue that cannot be listed prints Node's raw error (`block close: ENOTDIR: not a directory, scandir '<queue>'`), and a ticket with invalid UTF-8 or a lone surrogate escape is read as Node's `readJSON` reads it, so the `reviewed <file> ticket <id>` line names Node's ticket. Go sorts the queued attempts of a file as Node's `reviewIdentity` does (V8's sort and `localeCompare`; a value whose `localeCompare` throws, such as a number, `null` or an object `enqueued_at`, prints `WARN no ticket` as Node does), dates a `reopened_at` with V8's `Date.parse` rules (local time by the zone's former offset at a change), and runs `closeBlock`'s claim check itself: a claim lock file it cannot read or parse, a `null` claim and odd `workers` or `worker_history` values fail with Node's message, and a dead pinned worker that holds a ticket stops the block, also in the `--decide` preview, the waived close, `--auto-claim` and the close preflight of `block land` (B720). Since B730 the TypeError Node's `reviewIdentity` throws when close's requeue or `--auto-claim` meets two queued attempts of the current content (an `enqueued_at` that is a number, `null`, missing or an object) is Go's too, exit 1: the requeue fails with Node's `block close: <message>`, `--auto-claim`'s own enqueue leaves the file unreviewed (a blocker) and its review join fails with `block close:` and Node's refused JSON. These still hand over: as `close-queue-identity` two or more attempts of one file whose order needs `localeCompare` of text outside the collation Go measured against Node's ICU (such as non-ASCII text) or a process locale Go has not measured; as `close-decide` a grant `until` Go cannot parse like `Date.parse`, a decision row Go cannot print like Node (a label with secret-like text such as `sk-` or `eyJ`, which Node masks only when it is a registered secret, a late or cap row whose file or finding has its own `toString` key, a duplicate or out-of-range transcript hit, a rule id with control characters); `human_checks` whose own `length` is an object with its own `toString` or `valueOf` key, or an array holding one (`close-human-checks-shape`); a grant whose `until` Go cannot date like `Date.parse` before the close (`close-autopilot-grant`, such as a two-digit year, a year below 1000, a minute of 60 or a local time near a zone change); an `--auto-claim` whose claim or review join Go cannot do like Node (`close-auto-claim`); and close's automatic requeue when the run files have a value only Node reads, a land dry-run close step that would restart a review, or a requeue join Go cannot do itself (`close-requeue`). Go writes nothing before it hands over; no case is refused. |
| `block ready`, `block waive`, `block reopen`, `block human close`, `block human-pass` | These commands. `block ready` uses the same review gate as `block close`. `block ready --preflight` (B392) is Go only: it lists stale base, open findings, rule breaks and coder report blockers without a gate result, never hands over, and names each check it cannot decide as `skipped`. Since B699 a `block ready`, `block waive` or `block reopen` refusal whose text holds non-ASCII characters (an accented id, NBSP, U+FEFF) or, for `waive`, an apostrophe prints and goes to the error log in Go with Node's cleaned message and fingerprint; it no longer hands over. It exits 0 and prints `block <id> preflight clean` when clean, and exits 1 when it lists blockers. Since B625, when the only blockers are files whose latest review result for their current content is `unavailable` (the reviewer timed out, its provider was down or it could not start), `block ready` and `block ready --preflight` report the state `COMPLETE_PENDING_REVIEW` (`--json`: `"state"` and `"pending_review"`), the preflight lists each such file as a `review_unavailable` blocker, and each fix is `code-forge review-file <file> --block <id> --run <run>`, never a new coder session; `block close` still refuses until the file is reviewed, and a review with findings or a failed coder keeps its old blockers. Since B565 `block ready` stays in Go when the workspace path holds secret-like text such as `eyJ` or `AKIA` (Node prints it as it is); since B713 text holding the run's signer key runs in Go too and prints it as `[REDACTED]`, as Node's `writeSafe` does. Since B449 `block ready` also runs in Go with `hooks.on_block_end` and with `close.require_human` under an active autopilot grant (the `close-not-routine` blocker). `block human-pass --help` and `-h` print the usage. Since B622 every blocker in `block ready --json` and `--preflight --json` has `clears_by`: `owner` when only a human-only verb clears it (waive, reopen, `close --decide` or `--no-require-reviews`, ack-waivers, human-pass, autopilot), else `orchestrator`; one Go table gives each code its fix and `clears_by`. `block human-pass <id> --run <r> --dry-run [--json]` (Go only) runs the human-pass checks without the terminal question and writes nothing: `not-awaiting`, `autopilot-active` (owner) or `dry_run_unsupported_human` for state the real verb hands to Node; `--note` is optional there. Since B714 `block human-pass` and its `--dry-run` read the autopilot grant with close's B709 reader: a date-only `until` and the plain legacy forms V8's `Date.parse` reads expire, refuse (`autopilot-active`) or ask as Node does instead of handing over. Since B730 `block reopen` (the owner's after the question, the agent's after the judge) fails in Go with Node's `block reopen:` message when two queued attempts of the file make `reviewIdentity` throw (an `enqueued_at` that is a number, `null`, missing or an object). Since B942 plain `block ready` also lists `stale_base` (fix `block rebase <id> --run <r> --accept-landed`) when the base branch moved past the block's base. | State that Go cannot read or does not expect. A `block ready` transcript that names the hook's command runs in Go with Node's `rule_break` blockers (B493). Since B612 `waive --yes` and `reopen --yes` run the fresh model judge in Go: the `levels.L3` ladder (two tries per model), the judge packet (the finding or the reopen reason, the cited file windows and the cross-file evidence), the verdict schema, the `waive-yes-disagreed` and `waive-yes-broken` (`reopen-yes-disagreed`) refusals with nothing recorded, the signed agent `review.waived` or `review.reopened` row (with `judge_reason`, and `autopilot`/`test` for a critical finding under a grant), the reopen review ticket queued with `reopened_at` (earlier attempts superseded), and the text or `--json` output, as in Node. A judge Go does not run like Node still hands over: a ladder or session the Go spawner does not serve, a `tmp.root` that is not text, a judge reason or file name Go cannot print like Node, a run record or config snapshot Go cannot read, an unreadable grant `until`, and a reopen whose queue identity or exclusion check Go cannot decide. Since B680 `block reopen` at a terminal runs in Go like Node: the same checks and refusals (before and after the owner's question), the question `Reopen the review of <file> in block <id> (run <run>)? Only the owner may say yes.`, a `no` answer (`cancelled — nothing was recorded`, exit 1), no terminal (exit 2), and on `yes` the cleared done marker, the signed human `review.reopened` row (an earlier matching reopen is reused), the review ticket queued with `reopened_at` and the text or `--json` output; a run whose grant or storage Go cannot read like Node still hands over. Since B453, `block waive` at a terminal asks and writes the signed human `review.waived` row in Go. Since B649, `waive --yes` on a critical finding reads an until-done autopilot grant (`until: null`) in Go as active until its planned blocks are closed or its deadline passes, instead of handing over; while such a grant is live, the fresh model judge step is refused with `until-done-grant` (see hand-overs). |
| `block settle` | Go only (B626): `block settle <id> --run <r> [--report <file>] [--transcript <file>] [--json]` re-derives the `block close --dry-run` blocker list each round and runs each orchestrator fix in a fixed order: `block rebase --accept-landed` for `stale_base`, claim the `unowned_change` files under a folder the block owns (the folder of an owned file or an owned directory, never the repository root), `gates run --run --block` for `no_green_gates`, and the review join for `unreviewed` and `unsigned` (the run daemon, else the local join `close --auto-claim` uses). It never runs a human-only verb. A missing approval of a file that also has an owner blocker counts as the owner's. It stops when no orchestrator blocker is left, when a fix fails or hands over, or when a round can change nothing (at most 4 rounds), writes one signed `block.settle` row (`outcome` settled, owner, failed or no_progress, `rounds`, `actions`, `remaining`, `failed_fix`, `owner_commands`) and prints the blockers left (one JSON line with `--json`, progress on stderr). Exit 0: none left; 3: only owner blockers; 1: a fix failed or orchestrator blockers stay; 2: usage. When a block's last ledger row is a `block.settle` row with outcome owner and the block is open, `status` (text and `owner_actions` in `--json`), `autopilot status` (text and `owner_actions`) and the binnacle's owner actions show one line: `owner: block <id> needs you: <command> ; <command>`. | Nothing; a fix the Go engine cannot run (a rebase or gates hand-over) ends settle as a failed fix that names the command to run. |
| `block accept-hit`, `block amend-acceptance`, `block unwaive`, `block ack-waivers`, `block attempt` | Since B453, these commands: the usage and refusal checks, the terminal question (no terminal exits 2, a "no" exits 1), the signed `rule_break.accepted`, `block.acceptance_amended`, `review.unwaived`, `agent_waivers.acked` and `block.attempt` rows, the registry change and the same text or `--json` output as Node. Since B685 `accept-hit` without `--rule` on a Codex `exec --json` transcript runs in Go: the named line's item is paired with its `item.completed` lines, so every hit on those lines is in the question and gets its own signed row, as in Node. Since B728 item ids with lone surrogate escapes pair in Go too, compared as JavaScript strings (`\ud800` is not `\ud801` nor U+FFFD; `\ud83d\ude00` is 😀). Refusals and cancels of these commands and of `block waive` whose text has accents, emoji or quotes are printed and logged by Go with Node's message and fingerprint. Since B706 a Codex line with a `\uD800`–`\uDFFF` escape or deep nesting is read like `JSON.parse` (lone surrogates compare as Node's strings do), and an error text with a vertical tab or a Unicode space such as a no-break space is logged by Go with Node's scrubber and fingerprint. Since B744 secret-like text in an argument (such as `--run sk-ant-...`) runs in Go with Node's text, such as `block attempt: no run record for <id>` (exit 1). Since B759 a run record that is a folder or cannot be read prints Node's `block attempt: <message>` in Go, such as `EISDIR: illegal operation on a directory, read` or `EACCES: permission denied, open '<path>'` (exit 1). | An `ack-waivers` set whose digest order needs a collation Go does not carry (a non-Latin script, B498 serves Latin), an acceptance file Go cannot read or parse, autopilot approvals or a grant Go cannot read, and state that Go cannot read or does not expect. |
| `context`, `context pack` | Every form since B452: `--help` and `-h`, usage errors, unknown subcommands and flags, the breadcrumb and failure log, and a missing run root. The pack header's `## code-forge` line names the install's own `bin/code-forge` launcher (it runs this Go binary) and never a Node, and its version is this binary's version (the install's `package.json` only for a `dev` build); an install with no `bin/code-forge` launcher refuses and writes nothing (B572, B690d; B469 named the Node from `CODE_FORGE_NODE` or `PATH`). Since B797 every pack has a generated `## git rules (code-forge)` section after the forbidden list: never move the base branch (use `FETCH_HEAD`), never move or delete another block's branch, never force push, `rm -rf`, `git stash` or `git reset --hard`, and the one push form (for a GitHub `origin` the HTTPS push through `gh auth git-credential`, else `git push origin <branch>:<branch>`, or no push without an `origin`). Since B923 a `## test budget (code-forge)` section follows: run only the test names you add or change (`go test <pkg> -run '^(TestA|TestB)$' -count=1 -p N`), no package-wide, full-suite or stress runs unless the owner asks, GitHub CI is the full gate; N is `gates.coder_test_parallel` (default 2). A spawned coder with `--block` gets the same rule as a `Test budget (code-forge):` line before the report request. | Nothing. |
| `cloud-coder` | Every form. Since B572 the review of each landed file (`review-file`) and the coder spend (`ledger add coder`) run as children of this Go binary, so no Node is needed; a case those verbs hand over still goes to Node from that child. | Nothing. |
| `gates run` | Every form (B450): built-in, custom and formatter gates (pint and prettier check the supported Git files in argv batches), `repeat_new_tests` (changed sources add the tests that import them), light blocks, flaky detection and a run with no `--run` and no `--block`. A stop signal (SIGINT or SIGTERM) writes the same cancel rows. With `--run` and `--block` the B392 preflight runs first by default (`--no-preflight` skips it); a blocker stops `gates run` with exit 1 before any gate command runs. With no `HOME` the user's home folder is used, as Node does. A `--timeout-ms` over the 2147483647 ms timer limit runs with a 1 ms timer and prints Node's `TimeoutOverflowWarning`. A `--cwd` that is not a folder skips every gate, as Node does. An empty `--run` or `--block` prints Node's message with exit 1. A case Node also refuses is a one-line error with exit 1 or 2 that names the cause and the fix: a bad gate config (the same messages as config validation), a damaged run record, or `repeat_new_tests` on a block with no base commit. A command that cannot start is a red gate with reason `spawn-error`. Since B798 a red `go test` gate (program `go`: `go test`, or a `go -C <dir> run` wrapper that prints go test output) with `rerun_failed` on reruns only its failed top-level test names in one `go test -count=3 -run '^(A|B)$' <pkgs>` call (go test build flags such as `-race`, `-tags` and `-timeout` are kept); when all three pass the gate passes with `gates: WARN flaky test <name> (<pkgs>): failed, then passed 3/3 reruns (load <1-min load>)`, a `test.flaky` row `{test, packages, gate, load, reruns}` (signed in `block land`) and a `flaky-test` finding in `~/.code-forge/runs/<run>/findings.jsonl` (one per test, deduplicated by fingerprint); more than 3 failed names, a panic, a build or setup failure, or a failed package with no named test stays red with no rerun. Since B893 a `go test -json` gate gets the same rerun: its test2json events give the failed top-level test names per package by the same rules (the rerun runs without `-json`). Since B894 the rerun of a `go run` wrapper gate keeps the go test build flags (`-timeout`, `-p`, `-tags`, `-race` and the like) of the first output line where the wrapper names its `go test` (`cf-gotest: go test -count=1 -timeout 75m ./a`), so it no longer falls back to go test's 10-minute default. Since B988 a gate whose program is not go (`make test`, a shell script) but that prints the `go test` it runs is rerun the same way with `go` from `PATH`: `go test`, that line's build flags, `-p 2` unless set, `-count=3 -run` and the failed packages; one that prints no `go test` line is never rerun by name. Since B1008 the command must start the line (leading whitespace, a single wrapper label such as `cf-gotest:`, or shell trace `+` is allowed); a `go test` mention in prose or a test failure message does not trigger a rerun. Since B973 the rerun follows cf-gotest's load rules: `-p 2` unless the gate set `-p`, `-trimpath` for a `go run` wrapper (a direct `go test` keeps its own choice), and `GOMAXPROCS=cores/2` when the 1-minute load is over the core count and no `GOMAXPROCS` is set; `CODE_FORGE_FLAKY_LOAD=<number>` stands in for the measured load (a test seam, B987: an unset or unreadable value uses the machine's load). Since B878 `gates run`, `gates detect` and the other `gates` subcommands refuse a flag they do not read (`--chnaged` for `--changed`, say) with `gates <sub>: unknown flag "<flag>"` and the usage on stderr, exit 2, before any config read or gate; before, `gates run` and `gates detect` ignored it and ran (exit 0). `version` with any argument prints `version: unknown flag "<flag>"` (or `unexpected argument`) and its usage, exit 2. A block gate whose test gate runs the full suite in the shared checkout while other blocks of the run are open there prints `full suite in a shared tree (N other open blocks)` with the `--changed` / `proof.isolation: worktree` way out and records `shared_tree: N` on `gate.done` (B870). | A gate command that is an executable file with no `#!` line (Node runs it with `/bin/sh` on Linux and stops with `spawn ENOEXEC` on macOS, B469; reason `gates-custom`); a run record whose `run_id` does not match `--run` (reason `gates-run-id-mismatch`), or with no `workspace` string (reason `gates-run-no-workspace`); also the `block land` gates step for these records. |
| `block land` | Plain land, `--merge` with the selected-test merge gate, `--no-merge-gate`, active grants and `hooks.on_block_end`. A batch land's merge gate links `gates.merge_gate_links`, runs `gates.merge_gate_setup` and honours `--copy-links` like a single land (B589). A batch whose `--max` deadline runs out, in a block's rebase, changed gates or trial merge or in the merge gate, refuses the whole batch with no culprit and lands nothing (B662). A retry of a closed block (a land that failed after close) stays in Go when the run has active autopilot approvals, since the retry ends no block (B589). `land.require_ci: github` (opt in) checks GitHub CI for each block's own tip with `gh` before any hand-over, merge or write and refuses at step `ci` unless it is green or red only on known reds (`land.ci_red_list`, `CODE_FORGE_CI_RED_BLOCKS`) (B765). The signed local macOS proof also covers a tip whose CI still goes only because macOS jobs wait for a machine (B1418). With `land.require_ci: github`, a tip with no CI run is pushed in Go to a CI branch with a draft PR that replaces the stale one, land waits for CI up to `land.ci_wait` and refuses at the limit with the resume command, an SSH push that fails on auth is retried once over HTTPS with the gh credential helper (main's `--push` too), and the block's CI PRs are closed after the land (B796). With it, a batch land skips a block's local `test` gate when the sha it lands is the sha green CI proved, and a rebase that made a new sha pushes that sha to a new CI branch and waits for its green CI first; the other gates and the merge gate still run (B910). A batch land waits for CI with no block lock held: every tip's CI is read before the locks, a block whose rebase made a new sha ends the round so the blocks before it land, its CI is waited for unlocked and it lands in the next round (main is pushed once at the end), and a tip that moved during the wait is refused at `ci` (B803). A batch lands only a block commit green CI proved (a last check before main moves refuses any other) and the block's landed marker records it as `ci_sha` (B804). A single-block land with `--merge` follows the same rules: it skips the local `test` gate when the tip green CI proved is the tip it lands, and refuses at `ci` a tip that moved during the unlocked CI wait or before the merge (B979). A batch merge gate whose tree is the tree of a block tip green CI proved skips its test suite, since CI ran the full suite on that same tree (B980). A block's CI pull requests are read from the 200 newest and, when that page is full and holds none of them, from a `gh pr list --search head:<prefix><block>` search, so an older CI PR is still replaced and closed (B805). A short gh network error (timeout, connection reset or refused, EOF, TLS or DNS failure, HTTP 5xx) on a CI read (`run list`, `pr list`, `run view`) is retried with a backoff, 3 tries in all, before land refuses at `ci` with gh's message, `(after 3 tries)` and a `next:` line (B806). `pr create` and `pr close` get the same retry, but before each retry land looks whether the failed call took effect (an open PR on the CI branch, or the PR already closed) and then does not send it again; a full `head:` search page falls back to listing each exact CI branch name with `pr list --head` (B981). With `native.daemon: false` land runs its review join in this process like `review-file --wait-block`, and a retry of a closed block needs no join at all, so the setting no longer stops land (B789). A merge conflict whose files are all append-only (`CHANGELOG.md` bullets, rows of the `land.auto_resolve.tables` files, `land.auto_resolve.generated` files) is resolved in Go in the trial merge, the merge into main and a batch's precheck and rebases, with a signed `land.resolved` row (a table row both sides only added sentences to keeps both, main's first, B890); any other conflict aborts the merge with main unchanged, prints the files with their kinds and one `next:` step, and writes a signed `land.conflict` row (B795). Since B797 land reads the base branch's reflog before it merges: since the last `code-forge land` entry (or the time of `<git common dir>/code-forge-guard/reviewed`), every entry must be a land, a `code-forge release`, or a fast-forward commit, merge or pull; anything else (a reset, an amend, a `branch -f`) refuses at step `main-reflog` and lists the entries, with `touch <reviewed>` to accept them after a check. The merge carries the guard token and the reflog action `code-forge land <ids>`. Before close, `--merge` merges the block head into the base in memory and refuses a conflict land cannot resolve, the block still open (B814). | The gates step (B450), no compatible join daemon while the daemon is on, the join, claim and close steps Go does not serve, and run state Go does not expect. A run file Go cannot read prints Node's read error in Go (B470). Read-only pre-checks finish before the first write. The B282 reason code names the step. `--help` and `-h` print the usage in Go (B451). |
| `block rebase` | Every form (B449), with no Node child since B578: active and due autopilot approvals (a due one is restored first, its line printed before the rebase), run records with no orphans list, an odd sibling block or a config snapshot `status` cannot read, a `rebase_check` that is falsy (no checkpoint) or truthy but not a signed row (Node's `the pending rebase checkpoint is invalid`), and no `HOME` (the user database home, as Node's `os.homedir()`). A replay whose `CHANGELOG.md` would repeat a `### Kind` in `[Unreleased]` that the new base does not repeat refuses with `rebase-changelog-shape` and restores HEAD; batch land runs the same check after each rebase (B890); a clean replay that repeats one folds it into one heading in the block's last commit first (B813). A commit the new base already has by patch-id (another block's commit the branch carried, rebased before it landed) is not replayed: `block rebase` and batch land's rebase and precheck take only the block's own commits (B938). B1014 adds Go-only `--accept-identical <file> --source <path-or-ref:path>`: an active signed `rebase:accept-identical` grant and non-empty frozen `rebase.approved_binary_sources` permit one changed owned binary identical to a configured source or recorded base-branch blob, without a terminal. Text, unapproved sources and mismatches refuse. A signed `rebase.accepted` row records autopilot, grant and both SHA-256 hashes. The default source list is empty; init writes it, reload and temporary approval freeze it. | Narrow named reasons decided before any write (B578): `rebase-home`, `rebase-run-record`, `rebase-autopilot-shape`, `rebase-record-shape`, `rebase-storage`, `rebase-queue-unreadable`, `rebase-path-unresolved`, `rebase-key-unreadable`, `rebase-ledger-unreadable`, `rebase-content-hash`. A handed-over rebase no longer rebuilds the worktree binary. Before a hand-over Go prints only the expiry lines Node does not repeat (an approval restored or skipped); a failed grant expiry or an approval not restored yet is left to Node's own check, so each line appears once, as with Node alone (B584). A review queue that cannot be listed once the replay is done ends the rebase with `queue-unreadable` (`--accept-landed`: `block rebase: queue-unreadable`, exit 1; since B881 every `--accept-landed` refusal uses the `block rebase:` prefix with no raw code, e.g. `block rebase: block A is not open in run r`), HEAD restored and nothing published, as Node's `blockTickets` refuses it; only `block close` prints the raw `scandir` error (B735). |
| Other `gates` subcommands | `detect`, `secret-scan`, `safe-edit`, `scope`, `acceptance` and `transcript-grep` (B459), with the same stdout, stderr, exit code, `errors.jsonl` rows and breadcrumbs as Node; `gates --help`, `gates <sub> --help` (including `gates run --help`, which prints the usage and runs no gate) and usage errors also run in Go. `classes` is Go only (B335). | Each case hands over with its own reason: a `.code-forge.yml` Go cannot read in Node's key order, or a non-list truthy `gates.custom` (`gates-detect-config`); an acceptance file Node's `JSON.parse` rejects (`gates-acceptance-json`; since B704 a lone surrogate escape is read in Go as `JSON.parse` reads it and written back as the escape); a TAP file that is not valid UTF-8 (`gates-tap-encoding`); a transcript with production markers or names (`gates-transcript-extras`) or in a format Go's transcript reader does not know (`gates-transcript-unsupported`; Codex exec `--json` logs run in Go since B466); both Git steps failing (`gates-git-race`); a Git call that times out, is killed or prints over 10 MiB or non-UTF-8 output (`gates-git-spawn`); a file error Go cannot word like Node (`gates-fs-error`). |
| `run start`, `run status`, `run end`, `run reload` | `run status --run <id>` (the same JSON, spend and budget; `budget_usd` is `null` when the config has no `budget.usd`, and a config with no `budget:` block no longer panics, B786; since B885 it adds `worker_live` and `workers` (each pin's `pid`, `alive`, `started_at`) from the pin probe `block ready` and `run end` use, and prints `run <r>: no live worker; fix: code-forge run start --add-worker --run <r>` on stderr when no pin runs; `status` prints that line and `doctor` a `run-worker` WARN row from the same helper). `run end --run <id>`: the pin check, the stop of a verified worker and the signed `worker.down`, `worker.replaced` and `run.end` rows. `run start --reattach --run <id>` with `--worker-pid`, or without it to re-pin the live worker that the queue announces (B454). `run --help`, `run <sub> --help`, `-h`, usage errors and unknown flags. A plain `run start` (B468): the config snapshot and its hash, the run record, key, mirror and signed `run.start`, `run.mode` and `review.external` rows, the removal of dead temp roots, the worker launch and its pin, or the stop of a launched worker that was not pinned. Since B871 a plain `run start` checks the repository's worker registry before it writes anything: a live worker of another run refuses the start (exit 1, `the worker did not start: run <other> still has a live worker (pid <n>); end it with: code-forge run end --run <other>; nothing was recorded`), and outside a git repository it refuses with `not inside a git repository`, so neither leaves a run record, key, mirror or signed row. `run start --add-worker --run <id>` with the `review.workers` limit and the signed `worker.add` row. Since B826 `run start --reattach --run <id>` with no live worker launches the run's worker as `--add-worker` does (same lock and limit) and pins it as the run's one worker (it failed with `no live worker serves this queue`), and since B905 a launched worker that re-pinned the run to itself at boot is not pinned a second time (two `workers` entries with the same pid). Since B511/B512 both launch this binary's `code-forge worker --run <id>` (the Go worker, detached, with the caller's environment except its owner variables `CODE_FORGE_OWNER_PID` and `CODE_FORGE_OWNER_START_TIME`, and no stdio; B736: the worker outlives its caller, and with the caller's dead pid as owner every owner-based orphan sweep, such as Node's `sweepProcesses` in Node `run start`, which knows only `node code-forge.mjs worker` as a worker, stopped the live worker of an open run with SIGTERM, 2 s, SIGKILL and left its lazy root; the worker is judged by its run record), wait up to 15 seconds for its announcement and pin that pid, so neither needs Node; a run the Go worker does not serve is refused (B690a; before, it became the Node worker in the same process; see `worker`). The process sweep also stops a Go worker (`code-forge-native worker --run <id>`) of a finished run. `run reload` refusals: no run, an ended run, no `.code-forge.yml`, a config that is not a mapping, one that cannot be migrated or read. The process sweep of a plain `run start` (B472): it stops a worker of a finished run, an orphan whose owner is gone and a registered child of a dead temp root with Node's checks (SIGTERM, a 2-second grace, SIGKILL). Since B748 the sweep reads the environment of every candidate process with one `ps -E` call on macOS (not one per process) and does not read the process table for a dead temp root with nothing registered, so a start with hundreds of processes or dead roots takes well under a second; what it stops and prints is unchanged (the `sweep` verb reads environments the same way). Since B746 the sweep stops an orphan only when its `HOME` is this `run start`'s `HOME` (the home whose `~/.code-forge` it uses), as it already did for workers: a live process of another `HOME` (a test's temp `HOME`, a second setup) or with no `HOME` is left alone. Node's `sweepProcesses` checks `HOME` for workers only (Go only). A duplicate key or a tag that does not resolve in `.code-forge.yml` (B472: `run start` prints Node's message, `run reload` its line). `run reload` of a config that loads (B473): config rule errors, kept frozen keys, pins for queued review tickets, the run record, its workspace mirror and the signed `run.reload` row under the run lock, and Node's refusals (frozen keys, autopilot limits, a missing snapshot and an unreadable review queue). A change to `review.on_unavailable` or `review.on_unavailable_backoff_s` is review-only, like `review.routes`, so a frozen key changed with it is kept from the snapshot (B650; Go only). `run human-checks list --run <id> [--json]` and `run human-checks clear --run <id> --block <id> --clause <C<n>> --note <text> [--json]` (B631) run only in Go: the run's open `human_check` clauses (from the run record, minus verified `human_check.cleared` and `block.human_pass` rows) and the owner's signed `human_check.cleared` row (a terminal yes, refused under an active autopilot grant). Scope `human-pass:deferred` (B632) is Go only: a block close under an active grant with that scope, whose only open items are `human_check` clauses, ends `closed_deferred_human` with a signed `autopilot.decision` row; clearing its last clause writes the signed `block.human_checks_cleared` row and makes it `closed`; `run human-checks list` marks deferred checks, the binnacle names the owner's clear command, and land, rebase, `--after` and `block ready` accept the status. `run end --run <id> [--json]` (B633, Go only) refuses while the run has an open human check of a block past `open` (deferred, awaiting or closed), listing each with its `run human-checks clear` command, and the binnacle adds a `Human checks` row and does not call such a closed block ready. Since B882 a binary built with the test signal guard (B529) launches the worker with `CODE_FORGE_TEST_SIGNAL_OWNED` set to the test root, so a `run end` of the same test stops that worker after its `run start` has exited and init has adopted it (before: `run end: kill EPERM`, exit 1, and the worker outlived the test); a product build launches it unchanged. `run status`, `run reload` or `run end` with no `--run` prints `run <sub> needs --run <id>` and that sub's usage, exit 2; `run end` with open blocks names `code-forge block stop <id> --run <r>` and, with `--json`, prints it as `next` in one `{ok:false,error,next}` line (B881). Since B828 `run start` refuses (exit 1, no run, no worker) while git would see `.code-forge/` in the workspace (`git check-ignore` of a file under `.code-forge/export/`): `run start: .code-forge/ is not ignored by git in <ws>, … Fix: add the line .code-forge/ to <repo>/.gitignore (code-forge upgrade adds it), then re-run`. A workspace outside a git work tree is not checked. | B787: `run reload` prints schema issues (`[schema] <path> <why>`), a YAML error (`the config could not be parsed (.code-forge.yml:<line>: <error>)`) and a real YAML tag with its line (`.code-forge.yml:<line> uses the YAML tag !!str ...`), each exit 1; `!!` in a comment or quoted string is text, and `coder.sandbox.add_dirs` reloads in Go; `run start` prints every YAML error itself (exit 2). A temp base the sweep cannot read; for a `run reload` of a config that loads: secret-shaped values (`run-reload-secret-values`), a workspace that holds the runs folder (`run-reload-workspace`), record shapes Go does not expect (`run-reload-record-shape`), an autopilot grant that is not an object (`run-reload-autopilot-grant`) and a `review` value that is not a map (`run-reload-review-shape`); a record that changes between the check and the run lock hands over with the reason the second check finds. A run record that is not JSON, or with a shape that makes Node fail, a ledger Go cannot read, a worker registry Go cannot judge, and no `HOME`. |
| `resolve <level>` | The level lookup with its fallbacks (B455), `--help`, usage errors and an unknown level. | A `.code-forge.yml` with a YAML syntax error (`config-parse-error`) or a `fallback` that is not a list of maps (`resolve-fallback-shape`). |
| `release check` | Go only (B799): `release check [--cwd <dir>] [--json]` runs git (`status --porcelain`, `ls-remote --heads origin`), `gh run list --commit <HEAD>` (every run of the HEAD sha must be completed and green; skipped and neutral count as green; red runs that a signed local macOS proof covers pass too, B1416, and so does a run that still goes only because macOS jobs wait for a machine, B1418; while a run of a workflow still goes, an older red run of it is not reported as the CI result; `cf-release` builds this command from its checkout and uses the same answer, B1419; the fix of a missing or running CI names why HEAD is not docs-only), the CHANGELOG `[Unreleased]` rules of `changelog-check.py` (an entry before the first `###` heading, a repeated `###` kind, no entries, a line added under a released version since the last `v*` tag), `docs-ship` (B1224: every `docs/` path that README.md, `skill/**/*.md` or the CHANGELOG section being released names is in the package `files` list; rules in `docs/releasing.md`) and `npm ls --json` (own platform packages at the previous version ignored, extraneous-only names `npm prune`; `cf-release` uses the same rules, B778). It prints the bump (`### Added` entries: minor, else patch), the release steps and each failing check with its fix; exit 0 ready, 1 not ready, 2 usage. It also counts the release size (B951): the distinct blocks (`B<id>` commit subjects, `B1+B2: …` counts both) since the last `v*` tag; from `release.max_blocks` − 3 (default 8) it prints `release size: N blocks since vX … a release is near`, at `release.max_blocks` or more `RELEASE NOW: N blocks since vX (release.max_blocks M): …` (`release_size` in `--json`; never a failed check). It only reads. `autopilot stop` appends its text as the run's final report when the run workspace is a git top level with a `CHANGELOG.md` or `package.json`; the stop's exit code is unchanged, and the autopilot binnacle adds a `Release size` status item with the same line when it applies. | Never hands over. |
| `models` | The model list and `--refresh --from-cli-caches` (B455), with the same models cache file, `--help` and usage errors. | A YAML syntax error (`config-parse-error`), a models cache Go cannot write (`models-refresh-unwritable`) and a `models_cache.json` that is not valid JSON (`models-refresh-invalid-json`). |
| `list`, `remove` | Both commands, `--help` and their usage errors (B455); `remove` deletes the same installed targets and rewrites the installs file. | `remove` with a target outside the safe places (`remove-unsafe-target`) or a target or installs file Go cannot change (`remove-unfinishable`). |
| `pipeline status`, `pipeline next` | Both forms with `--json` and `--root` (B455): step states, duplicate, unknown-need and cycle problems, and a missing pipeline. Since B500 also an outcome file Go reads like Node's `checkOutcome` (for example a folder, `EISDIR`) and, on a terminal, the router's once-a-day error-log hint (`~/.code-forge/logs/hints.json`). | A pipeline or outcome with a YAML syntax error or a shape the schema rejects, and a read error other than a missing file or a folder (`pipeline-unsupported`); a hint state Go cannot judge like Node, such as a time only `Date.parse` reads (`router-hint-state`). |
| `outcome seal`, `outcome check`, `outcome record` | `seal` and `check` (B455), and `record` (B471): every problem line, `--json`, `--root`, `--step` (else the pipeline step whose outcome is the file), usage errors, and a passing outcome signed as Node's `outcome.recorded` row under the run lock (`already recorded` when it is). Since B873 an outcome that is not UTF-8 (`Outcome "<file>" is not UTF-8 text`) or valid JSON of the wrong shape (`Outcome "<file>" does not match the outcome schema: <problems>`, e.g. `unknown field "step"; missing field "skill"`) is a problem line with exit 1 (in `--json`, in `problems`); `pipeline status` shows it as the step's `invalid` reason and `block open --after-outcome` refuses with it. | An outcome Go cannot rewrite or decode (`outcome-unsupported`), and for `record` no home folder, a pipeline Go cannot read or a config with a YAML syntax error (`outcome-record-unported`). |
| `audit commands` | Every form (B802): `--json`, `--out <file>`, `--help` and usage errors (exit 2). Runs each command of the help table with `--help` and an unknown flag in a throwaway HOME and git repository (stubbed `op`, `security`, `claude`, `codex`, `grok`, `gemini`, `gh`, `curl`, `npm`, `npx`, `node`; network to a closed proxy port; file key store), writes the report a major release needs (`docs/audits/audit-<version>.md`, see [releasing](releasing.md)) and exits 1 while it has a high problem. | Nothing. |
| `validate` | Every rule with Node's messages, order and exit codes (B471): errors and warnings, seen-in-cache model ids, CLIs on `PATH`, pipeline checks, `--file`, usage errors and a missing config. Go only (B651): `review-on-unavailable-invalid` for a `review.on_unavailable` route whose model is not a known id of its provider, and `closed-book-on-openai` for an `openai` route. | A config holding a secret-shaped value (`validate-secret-values`) and a pipeline Go cannot read (`pipeline-unsupported`). B787: a config the schema rejects prints each issue (`[code-forge:error] [schema] /review must NOT have additional property "judge" (unknown key; ...)`) and a YAML error prints its file and line (`[code-forge:error] parse-error: <file>:22: DUPLICATE_KEY: Map keys must be unique (line 22, column 1)`), both exit 1; `coder.sandbox.add_dirs` is checked in Go (`sandbox-dir-refused`: an entry that is not absolute or `~/`, the root, the home folder or one holding it, a protected folder, the run temp root; `sandbox-dirs-unused`: a profile other than `toolchain`). |
| `plan check` | `--help`, usage errors, flag errors and a plan or `--facts` file that cannot be read (B471); the check itself with facts, `--slug`, project config caps and budget, ledger lanes, claims, overlaps, cycles and imports (B475). | B787: a broken `.code-forge.yml` prints `plan: <file>:<line>: <error>` and exits 2. Config caps or budget that are not plain numbers (`plan-check-limits`), plans or facts sheets on which Node throws (`plan-check-node-throws`) and a ledger that cannot be read (`plan-check-ledger-read`). |
| `sweep` | Every form (B486): `--help` and `-h`, usage errors and unknown flags (with the breadcrumb and failure log), the dry run in text and `--json` (workers of ended, unknown or idle runs, orphans whose owner is gone, zombies by parent, children of dead temp roots and the memory totals) and `--apply` with Node's checks and signals (SIGTERM, a 2-second grace, SIGKILL). Since B747 the owner markers are read from a process's whole environment on macOS, its last variable included (Node's `readProcessEnv` still misses the last one). Since B767 an orphan is listed (and stopped with `--apply`) only when its `HOME` is the sweep's own `HOME`, the rule workers already had: a live orphan of another `HOME` (a test temp HOME, a second setup) or of no `HOME` is left alone. Go only: Node's sweep takes an orphan of any `HOME`. | No `HOME` or a relative one; a temp base the sweep cannot read; an idle check Go cannot judge as Node does (a date outside the forms Go parses, a run record Go cannot decode, a workspace that is not a string). |
| `upgrade` | `--help`, `-h`, usage errors and a `--source` that is missing or not a folder (B471); re-pointing the recorded installs (link or copy) with the release notes and docs sync, also with no `--source` (B475). Since B1227 the packed docs copy is the package's `docs/` folder (it counts when it holds `docs/reference/commands.json` or a `docs/*.md` file), so an install prints `docs: kept packed <version>` when the published `llms-full.txt` has no matching `version:` line, and `docs path` prints that folder. Since B828 `upgrade` in a project with `.code-forge.yml` adds `.code-forge/` to the repository's `.gitignore` (`.gitignore: added .code-forge/`; the file is created when missing, user lines and order are kept, a line that already ignores the folder or a repository where git already ignores it is left alone) and, when git tracks files under `.code-forge/`, prints `.code-forge/: git tracks N files under it (<first>); remove them from git with: git rm -r --cached .code-forge && git commit`. It never runs that command. | A Go binary whose package root has no `package.json` named `@codedology/code-forge` (`upgrade-package-root`; since B688 the root needs no `src/` folder), paths that are not UTF-8 (`upgrade-path-encoding`), control characters in a path or the output (`upgrade-control-chars`), no usable HOME (`upgrade-no-home`), installs or targets that cannot be written (`upgrade-unfinishable`), an installs file that is not UTF-8 (`upgrade-ledger-encoding`), a target inside the package or nested in another target (`upgrade-unsafe-target`), a copy source holding links or special files (`upgrade-copy-entry`) and versions Node orders differently (`upgrade-version-order`). |
| `tools`, `tools install` | The tool list in text and `--json`, `install` with `--dry-run` and `--yes`, the plan, each install command and its result, and every usage error (B455). Since B563 each `--version` probe and install child (and each `init` step 1 install) is recorded in the run root's pid registry like Node's exec: `pids/<pid>.json` with pid, start time and command while it runs, removed when it ends, the lazy run root removed after; a registry that cannot be written never stops the child. Since B682 `install` at a terminal without `--yes` asks Node's one question in Go (`Run <n> install command(s)?`, default no) after the plan: yes runs the installs as `--yes` does; no, Enter on the default, Escape, Ctrl-C or a closed input prints `cancelled — nothing installed` and exits 1. Since B698 the same question with stdin at a terminal and stdout piped is asked in Go too: clack's frames on the pipe at 80 columns, colored only by `FORCE_COLOR`, byte-equal to Node. | A `--version` line whose cut splits an emoji (`tools-unsupported`). |
| `doctor` | `--help`, `-h`, usage errors and unknown flags, and the whole `--quick` run in text and `--json` (B474): the config row, harness links, the Jev key from its env variable, the macOS keychain read through `security` (B610: an empty keychain, a stored item named `keychain` or `security-cli` as Node names the backend, an expired item deleted with its index row, an item cut to the cache hours, an `op://` read cached in the keychain), since B679 on Linux the Secret Service store `@napi-rs/keyring` writes (items with attributes `service=code-forge` and `username=<name>`, label `keyring:<name>@code-forge`, found, written, unlocked and deleted over D-Bus like Node; without the package's Linux binding Node's chain is the file store alone, and so is Go's) or the file store, its expiry warning, a malformed key reference, an expired cached key (deleted with its index row), a cached key cut to the cache hours (entry and index row rewritten), a 1Password `op://` read with `op read` (retried once after a first-call timeout, logged as an `op_retry` warning) cached with its index row, each 1Password failure reason (B483), and the reviewer rows from the project ledger, with the resolved key masked as Node does. The full run with no `.code-forge.yml` in text and `--json` (B504): config, links, keys, tools, ledger, locks and worker registry, tmp roots, the read-only process sweep and memory rows, review state, review concurrency, the skipped probes, signer, native binary and native daemon rows, with Node's exit code, summary and error log. Since B525 the full run with a valid config, in text and `--json`, byte-equal to Node: the rows above plus the Jev live call (B505: Node's request, retries, timeouts and failure kinds), the `cli.<name>`/`flags.<name>` rows of each configured provider CLI, the gates, tools, sandbox and worktree indexing rows, the ping rows of each role (facts, coder, reviewer, s2, and the delegate pings when `autopilot` is set) on anthropic and xai with Node's argv, budget, timeout, schemas and rate-limit retries (B523), the isolation, path-deny and Codex rules rows, and the worker and signer probe (B524: a throwaway run and repository, its worker started, announced and stopped, nothing left behind), with the key and run keys masked, Node's summary and exit code. Every case Go cannot serve is decided before the first probe writes or starts anything, so a hand-over leaves no file, session or worker. Since B535 the probes' I/O errors finish like Node: a temp root the doctor cannot create gives Node's `probes: no temp root (...)` row with the signer row and no CLI, session or worker; a session that cannot start gives Node's `ping=error(<code>)` and `probe inconclusive (error: <code>)` rows; a prompt file, temp repo, work dir, Codex rules or canary file Node cannot write ends the run with Node's crash line `code-forge: verb "doctor" failed: Error: <message>` and exit 1, the run root removed; an errno Node has no name for prints `Unknown system error -<n>` (Node 24's text). Since B567 every child the doctor starts (each CLI `--version` and `--help`, the pings and isolation and path-deny sessions, the temp repos' and the worker probe's `git init`, the locks check's and the worker launch's repo-top `git`, the worktree indexing `git`, and the quick run's `op read`) is recorded in the pid registry like Node's exec: `pids/<pid>.json` with pid, start time and command while it runs, removed when it ends; the full run's `doctor-<pid>-<hex>` root holds them, and the quick run, or a doctor whose root cannot be made, uses the lazy `proc-<pid>-<ms>` root removed at exit; a registry that cannot be written never stops the child. Since B617 the Codex (openai) rows too: the ping of each Codex role with Node's `codex exec` argv (`-s read-only`, `--ephemeral`, `--ignore-rules`, `--ignore-user-config`, the answer read from the `-o` file), the open-book isolation session (`review.allow_open_book_codex`) with Node's WARN row, the Codex path-deny probe and the Codex rules row; and the full run while a worker of the project is live, with or without a config: the run's config snapshot in force, the worktree indexing row for that run, and the native daemon row (`off`, `fallback`, or `live` when the worker's socket answers the ping). Go only (B655): the config row (quick and full run, and init's doctor) judges a `review.on_unavailable` route model with the seen-in-cache ids in `~/.code-forge/cache/models.json`, as `validate` does, so a chain `validate` passes is no doctor FAIL; a level model still ignores that cache, as in Node's doctor. Since B828 the full run has the `state-ignored` row (see the row table below). | With a valid config, before any probe: a relative `tmp.root` (`doctor-run-tmp-root`), a provider CLI whose `--version` line Node cuts through a surrogate pair (`doctor-run-cli-version`), a Codex coder whose config sets `coder.sandbox` (its ping and path-deny sessions: `doctor-run-ping`, `doctor-run-path-deny`), or a level or project doc whose row text Go does not reproduce (`doctor-run-ping`, `doctor-run-isolation`, `doctor-run-path-deny`), a Jev key or config Node's call throws on (`doctor-run-jev`), no worker binary or no absolute `HOME` (`doctor-run-worker-probe`); during the probes, only a worker registry Go cannot judge (`doctor-worker-registry`, B532: the probe stops its worker and removes its run first; B535 runs it before the other probes). B787: a config that fails validation, the schema or the YAML parser runs in Go: the `FAIL config:` row names the first error (`2 error(s); first: ...`, `1 schema error(s); first: ...`, `parse-error: .code-forge.yml:22: ...`), the probes are skipped (`no valid config`) and doctor exits 1. With no config, a worker registry Go cannot judge (`doctor-worker-registry`), a native binary that is not this one (`doctor-native-binary`) and a review-state record Go cannot read like Node (`doctor-review-state-record`); a config holding a secret-shaped value (`doctor-config-secrets`); the OS keychain key store where Go cannot open it: on Windows (Node's Credential Manager), on Linux with `@napi-rs/keyring`'s binding but no Secret Service (Node's kernel keyutils store), a `security` or Secret Service read that fails, or a keychain item Go cannot decode (`doctor-key-store`); a key store `index.json` Go cannot read back exactly like `JSON.parse` (a number out of range, or a non-object row to shorten; since B704 a lone surrogate escape is read and written back in Go like Node) when the key read must rewrite it (`doctor-key-refresh`); ledger rows whose dates or keys Go does not read exactly like Node (`doctor-ledger-shape`); and no `HOME` (`doctor-no-home`). |
| `keys list`, `keys set`, `keys test`, `keys remove` | With the file key store (`CODE_FORGE_KEY_BACKEND=file`): `list` (also the macOS keychain list), `set <name> --cache-hours <h>` and the usage errors, `test` for a key from the environment, an `env:` or `keychain:` reference or the file store, and `remove` with its index update. Since B610 on macOS with the default backends, `test` reads the keychain through `security` first (an expired item deleted with its index row, an expiry cut to the cache hours), then the file store, and `remove` deletes the keychain item and the key file, counting both; since B679 the same on Linux with the Secret Service store. `keys --help`, `keys <sub> --help`, usage errors and config errors print as in Node; a key value is never printed (B456). Since B678 these run in Go too: the typed `keys set <name>` on a terminal (Node's clack prompt drawn byte-equal, the input hidden and the terminal mode restored on every path, a cancel or an empty value storing nothing, input that ends at the prompt exiting 13 as Node does), `keys set --op` and `keys test --ref` with an `op://` reference, a 1Password item ID or an item link (`op` run as Node runs it, retried once after a timeout, every op failure worded as in Node, the value cached with its reference for the cache hours), and `set` into the macOS keychain through `security`. Since B694 the typed `keys set <name>` also runs in Go with a piped stdin (the keys read as they come), a stdout that is not a terminal (no wrapping, 20 rows), any terminal size, `NO_COLOR`, `FORCE_COLOR`, CI and other `TERM` values (colors as Node's `util.styleText` decides them, ASCII symbols on `TERM=linux`), and the terminal's `pendin` flag is cleared after the prompt as Node's read leaves it (since B880, B801 audit P15, a stdin that is not a terminal is refused before the prompt is drawn: the `set` usage, `keys set: stdin is not a terminal, so the value of <name> cannot be asked (input hidden); run it in a terminal, or store a 1Password reference with --op`, `next: code-forge keys set <name> --op <item-id|link|op://ref>`, exit 2, nothing stored); a 1Password link with no `i=` item ID is refused by `set` and looked up by `test` as in Node; `list`, `test`, `remove` and `set` on Linux without the binding use the file store alone with its warning, like Node. Since B759 a `store/index.json` that is a folder or cannot be read runs in Go as in Node: `list` and `remove` fail with the read error (`code-forge: verb "keys" failed: Error: EISDIR: illegal operation on a directory, read` or `EACCES: permission denied, open '<path>'`, exit 1; `remove` deletes the key file first), the typed `set` stores the key file and then fails the same way, and `test` reports the stored key, or for an expired key `index: removal of the expired entry failed (EISDIR)` and `not found`. | A typed `keys set` on a terminal of size 0, with `FORCE_COLOR` and `NO_COLOR` or `NODE_DISABLE_COLORS` both set (Node's warning carries its pid), or with no launcher line to name when the input ends; a 1Password link whose host needs IDNA (an `xn--` label or a non-ASCII character); a `test` whose `security` read fails, the default backend chain where Go cannot open the keychain (Windows; Linux with the binding but without a Secret Service), and an index row Go does not expect. |
| `report` | `report --slug <slug>` as text, `--json` and `--export <dir>`: all report sections, including found and waste, `awaiting_human_check` and `flaky`, from the slug's ledger and its rotated files. Help, usage, slug and missing-ledger errors (B456). Since B744 a slug or export path with bytes that are not UTF-8 (each bad byte is U+FFFD, as Node reads its arguments) and ledger read or export write errors print Node's `report: <message>` (exit 1), such as `EISDIR`, `ENOTDIR`, `EACCES` (`open`, `stat`, `scandir`, `mkdir`) and `EEXIST`. Since B764 the message is libuv's error name and text for any errno, and `--export` makes its folder with the same steps as Node's recursive `mkdir` (a symlink loop, a dangling symlink or a name that is too long included), so each OS prints what Node prints there (for example `f/` where `f` is a file is `ENOTDIR` on both macOS and Linux). Since B759 Go tests pin the dangling-symlink forms against Node: a dangling or looping symlink as a section file (`ENOENT`, `ELOOP` on `open`), one whose target folder exists (written through), and a dangling folder symlink with a sub path (`ENOTDIR`). | None: historical value shapes, surrogate escapes and hour-24 timestamps are read in Go. Unknown event kinds, non-object rows and complete malformed lines are skipped with one stderr `WARN report` line containing counts per kind. A partially appended final line is ignored. |
| `ledger outcome`, `ledger add coder`, `ledger outside-review` | `ledger outcome --pr <n> --ci red\|green\|reverted` and `ledger outcome --scan-git` (with `--cwd` and `--days`), `ledger add coder` and `ledger outside-review`, with the same output, exit codes, signed ledger rows and error-log entries as Node; `ledger --help`, `ledger <sub> --help`, `-h` and usage errors (B457). | Ledger rows Go cannot read like Node (`ledger-rows-format`), a run record or run key Go cannot read and no `HOME` (`ledger-run-record`), a git that cannot run or gives odd output (`ledger-git`), values that JavaScript prints in its own way (`ledger-js-value`) and a once-a-day hint state Go cannot judge like Node (`ledger-error-hint`). Since B500 Go prints the hint on a terminal itself and keeps `hints.json` like Node. |
| `logs clear`, `logs report` | `logs clear` with no log, `--yes`, the refusal without a terminal, and (B500) the confirm prompt when stdin and stdout are terminals with its cancel (exit 1, the error log and the hint), and (B698) the same prompt with stdin at a terminal and stdout piped (clack's frames on the pipe at 80 columns, colored only by `FORCE_COLOR`, byte-equal to Node); `logs report` with nothing to report; (B554) `logs report --no-ai` with matches: the npm version check (newer, failed or unknown), the built-in scrub and counts, the secret check, the report cut to 15686 bytes, `--dry-run`, `--yes` with `--allow-old`, the `gh issue list` search with the comment on an earlier issue, `gh issue create` with its label retry, the prefilled link when `gh` is missing, not signed in or fails, the saved report and the refusals (exit 1 and 2), and (B559) the pid entry of each `npm` and `gh` child under the temp run root while it runs, like Node, and (B585) the `- Node:` line, `none` since B690d (Go starts no node to ask its version); (B588) a long path left in a message after the scrub (a path outside the home and project folder, the tail after `<project>`, or the project folder when run from elsewhere) refuses as a high-entropy string with Node's report line, exit 1 and error-log row, and a short path reports like Node; (B615) `logs report` without `--no-ai`: the AI scrub session on the configured L1 reviewer (or the provider defaults) through Go's session layer, with Node's packet, schema and lens, the `AI pass:` counts, the `AI cleaning was not available (...)` line when the CLI is missing, not logged in, fails, times out or answers badly, `--dry-run`, `--yes --allow-old` with no terminal, and the refusal when the AI check did not run and there is no terminal to confirm (exit 1 and the error-log row); `logs --help`, `logs <sub> --help`, `-h`, unknown subcommands, usage errors and no `HOME` (B457); (B677) the terminal questions when stdin and stdout are terminals at least 40 columns wide and 12 rows tall, drawn like clack: "Report anyway?" for an older version, the send menu (Send / Edit in my editor / Cancel, starting on Send after an AI pass and on Cancel otherwise) with the edit in `$VISUAL` or `$EDITOR` (a plain command name or an absolute path) on a private temp file, the secret check of the edited text, the fingerprint section added back and every editor failure message, "Send without the AI check?" on a terminal `--yes` send whose AI pass did not run, and "What now?" (comment / new / cancel) on an earlier issue; a cancelled or failed question is "not sent" (exit 1, the error-log row); and `--with-doctor`: `code-forge doctor --json` as a child (60 s, error logging off) with each valid row in the `### Setup check` table, or `(the setup check could not run: ...)` and the stdout note when it times out, does not run, gives no result or exits non-zero. | The `logs clear` prompt when it cannot be set up or answered, a log Go cannot read safely, an unreadable hint state or a failed delete (`logs-clear-prompt`) and a `logs report` with matches that Node handled before B690a (B554): the AI scrub on a session Go's session layer does not serve, (`logs-report`), a non-empty known-fixes table (`logs-report-known-fixes`), an unknown OS release (`logs-report-system`), a terminal question Go cannot draw like clack (`logs-report-prompt`, B677: stdin is a terminal without `--dry-run` or `--yes --allow-old --no-ai`, and stdout is not a terminal or the terminal is smaller than 40 columns or 12 rows, where clack would cut or wrap an option) and an entry Go cannot read like Node (`logs-format`). |
| `worker` | `--help` and `-h`, usage errors and unknown flags, a bad `--poll-ms`, a bad or unknown run id (exit 1) and a run that has ended (exit 1), with Node's text (B460). Since B489 `worker --run <id>` serves the queue in Go: the boot lock, the registry and announce, the heartbeat, the daemon, the run root (a review session's child pid entry lands under it, like Node), the ticket and provider caps, the autopilot grant expiry, the ticket reviews, the orphan sweep after a drain, the idle exit and a clean stop on SIGINT or SIGTERM (`worker: stopped`); `--once` drains once (`worker: drained N ticket(s)`). Same stderr, rows, queue and run-root files as Node. Since B534 the commit watch (`review.file_loop: watch`) runs in Go too: each pool tick, while the worker is not stopping, reads every open block's HEAD (its worktree, else the repository), waits 15 s without a new commit (at most 120 s per burst), then queues one ticket per owned, not excluded file the commits changed, hashed from git objects, with Node's `watch.skipped` and `watch.held` rows, superseded markers and `.code-forge/queue/watch/<block>.json` cursor, byte-equal to Node, under Node's watch lock. | A watch shape Go does not reproduce (bytes Node decodes with replacements, changed file names that are not UTF-8, `owned_kinds` as a list, a `review.exclude` or reopen time Go cannot read like Node) stops the Go worker before that tick writes a ticket, and Node serves the run (`worker-watch-shape`). Go gives the whole worker to Node, before it writes anything, when the Jev key sits where Go does not read it like Node: the OS keychain with the default key backends where Go cannot open it (`worker-jev-keychain`: Windows, Linux with `@napi-rs/keyring`'s binding but no Secret Service, or a failing `security` or Secret Service; since B610 a macOS keychain key is read in Go through `security`, since B679 a Linux Secret Service key over D-Bus), a key store file Go cannot read back (`worker-jev-key-store`), or a key reference Node refuses at boot (`worker-jev-key-ref`); also when the run has no config snapshot (`worker-config`), the record or a boot read is one Go cannot judge (`worker-shape`, `worker-boot`, `worker-record`) and with no `HOME`. Since B616 each drain's autopilot checks run in Go like Node's `expiryChecks`: the grant's lazy expiry (an `until` with Z, with or without milliseconds, an offset, minutes only, a date, a UTC string, null or in the future, a hand-edited grant with no `grant_id`, a stopped or expired grant, the signed `autopilot.expire` row under the run lock) and then `checkApprovals` on the restore `autopilot` commands use (B536): a due approval restored with its config reload (`run.reload` and `autopilot.restore` rows), an approval not due yet, one changed by hand (`autopilot.restore_skipped`), and a null entry in `autopilot_approvals` (the drain's `worker: WARN ... (TypeError)` line), byte-equal to Node's worker goldens. Since B884 none of these stops the worker: an approval or grant shape Go cannot read (two or more due approvals that each reload the run in one pass, an approval or grant `until` Go's date reader does not cover, an approval shape or restore YAML the B536 restore hands over) skips that drain's autopilot checks only, before they write anything, with one signed `worker.autopilot_unsupported {reason}` row per worker; a ticket Go cannot review gets its done marker with `status: "unsupported"` and the reason, a signed result, one signed `review.unsupported {ticket, block, file, content_hash, reason}` row (redacted), and the worker serves the next ticket (no poison loop: the ticket is never claimed again; a new `review-file` queues it afresh). Since B918 a ticket keeps no `finished_at` without its done marker: the worker writes the ticket's finish timings after the signed result and the done marker (a failed result or marker write leaves only `started_at`, so the ticket is retried), and every re-queue (`review-file --fresh`, the one automatic retry, an answers retry, a judge re-queue) clears `finished_at` and `duration_ms` before it drops the marker. B944 regression tests cover the unavailable answers retry (`review-file --answers`) and the one automatic retry (`Index.RetryOnce`, `.retried`): both clear only the finish timings and keep `started_at`; the automatic retry is served again without a `review.recovered` row. A ticket left with `finished_at` and no done marker by an older worker is not served again: the drain rebuilds its done marker and `review.result` row from the signed result of that same finish, else writes a signed `recovered` result and a done marker with `status: "recovered"`, `reason: "finished-without-done-marker"`; either way one signed `review.recovered {ticket, block, file, content_hash, status, finished_at}` row, and the worker serves the next ticket. `review-file` queues a `recovered` file again. Since B919 a queued ticket of a closed block (record status `closed` or `closed_deferred_human`, or `landed` set) for a deleted file (`content_hash: "deleted"`, no `tree`) is not reviewed: the worker ends it `stale` with reason `block-closed` before any session (signed result, done marker, one `review.result` row; a stale row is never reviewed to the gate) and serves the next ticket; a rebase-check ticket (it names the tree) and a ticket for a file that exists are still served. Every exit writes a signed `worker.exit {reason, detail}` row; `run start` and `--add-worker` point the worker's stderr at `<repo>/.code-forge/logs/worker-<pid>.log`, cut to its last 50 lines at exit; a hand-over row in `handovers.jsonl` keeps its redacted `detail` and `logs handovers` prints the newest one (`last_detail` in `--json`). Before B884 (history): the split rule: on the first ticket Go cannot review (or an autopilot approval or grant it does not decide) the Go worker takes no new ticket, lets running ones finish (each writes its own done marker), swaps its announcement for a hand-over one and becomes the Node worker (`worker-ticket-unported`), which reviews every ticket still pending once. Since B561 the hand-over announcement (`<pid>-<start time> hand-over.json`, Node's announcement body) keeps the queue served for a `review-file --wait` while Node starts, so the waiter no longer reads the hand-over as `worker_down`; Node's boot prunes it (its start time is not the process's), and a failed exec into Node removes it. With no `ps` start time Go withdraws its announcement as before. No ticket is lost or reviewed twice. Go polls the queue every `--poll-ms` (no file watch). A plain `run start` and `run start --add-worker` launch this Go worker (B511/B512). Since B485 the Go package `native/worker` has the worker's boot and pool: the boot lock, the registry admission, pins and the `worker.reattach` row, the announce and heartbeat files (byte-equal to Node), the clean stop, the queue order, the ticket claim (Node's lock file) and the ticket and provider caps. Since B488 `worker.TicketRunner.RunTicket` runs one ticket's refusals in Go, byte-equal to Node: a bad ticket, a bad path, another run, a stale or missing file, a worktree mismatch, an unreadable file or symlink, a gone or malformed block worktree, an unreadable run record and a missing config snapshot. It holds Node's file lock and writes the signed result, the ticket timings, the done marker and the signed `review.result` row, or the `worker-error` result (poison when even that fails). Since B492 it also routes the ticket like Node: `review.routes` (a list it cannot use is `unavailable` `route-invalid`), adaptive L2 routing (configured order, measured performance, exploration, the ticket's earlier `review.route` row) and the signed `review.route` rows (`route-row` when one cannot be written), then the engine's first refusals: `review.exclude` (`excluded`), an unreadable run record, an unknown block, a block with no base, a malformed block worktree and an amended acceptance (`stale`). A ticket that needs a review session (context, risk and facts, the fix loop), the other worktree codes and a ledger or route config Go cannot read like Node return an unsupported error with nothing written, so Node takes them. Since B609 Go serves an answers ticket itself, as Node does: the same-file, not-owned, file-missing and not-open refusals, a stale answering file or source, the answers packet (a new file in full or a tracked file's diff), the L2 answers session, the verdicts and the signed `review.answered` row; a non-UTF-8 file, a finding line, severity or state Go prints unlike Node and a missing run key still hand over. Since B495 the Go packages also have the fix loop's parts, byte-equal to Node but not yet called by the worker: `review.RunRound` (a full round: triage without Jev, the `review.triage`, `review.round`, `review.approved` and `review.cap` rows, escalation and the `ledger_write_failed` retry), `review.BudgetRows` (the block's `review.budget` and `review.over_budget` rows) with `review.RulesRisk`, and `worker.SaveState` (the signed state file, its git blob and the `review.state` anchor row). Recheck and patch-check rounds are not ported. Since B496 `worker.FixLoopRound` wraps one round like Node's `fixLoopRound`, byte-equal to Node's own goldens: the block lock (Node's lock file), the run's rows read once, the block's `review.budget` row written once per block (changed owned files through `git diff` and untracked files), the state load (`review-state-tampered`, `review-state-lost`, a state rebuilt from its signed anchor and saved with `review.state_restored`, an old state file moved to the new path, an amended acceptance restarting the file), the file's L3 rung (a round that could take it runs under the block lock), the approval check (`hash-moved`), a crash saved as `next: retry`, and the outcome (`approval-not-written`, `findings-open`, `no-fix-hunks`, stopped, unavailable). A ticket that needs a `block reopen` row, an autopilot extra round, a stop a raised cap reopens, a recheck or a patch check returns an unsupported error with nothing written. Since B497 `RunTicket` calls it and reviews a ticket end to end when a dry pass, before any write, finds every part ported: the rules risk, the block kind, the acceptance excerpt and worktree line, the rules digest (`context-unreadable` when the rules cannot be read), the owned, changed and test files, paired test context, then one `FixLoopRound` with one L2 session. It writes the route, budget, plan, session, triage, round, approved and state rows, the review state, the signed result, the timings and the done marker (with `open_findings`) byte-equal to Node on the same repo and fake reviewer CLI. Since B689 a `budget.usd` ticket reviews in Go even with no error-log warning seam (the 80% warning row is still written; only the stderr line needs the seam, and `worker --run` always sets it). Any part the dry pass finds unported (a light block, consensus or dual lenses, Markdown sections, a dry-pass read that fails) returns an unsupported error with nothing written and no session started. Since B507 Go also serves, byte-equal to Node, the other worktree codes (`worktree-not-dir`, `worktree-branch-mismatch`, `worktree-foreign`, `worktree-workspace-missing`, `git-failed`), Node's config read (one retry after 200 ms on an unreadable or torn run record, then `config-snapshot`) and the `worker-error` result for an I/O error (an unreadable run record, or a ledger Node cannot open at routing, with `detail` `routing: Error: EACCES: ...`). Still with Node: ledger errors other than a permission error and I/O errors inside the engine's own record reads (unsupported, nothing written). Since B514 Go plays the review's broken-answer steps like Node: a `needs_file` answer runs the file round (the requested files attached read-only, with Node's refusals for secret-like, untracked, unowned, unchanged and gitignored paths, then a second session), a schema miss writes the signed `review.schema_invalid` row with its diagnosis (answer kind, parse error) after the ledger history check, and a second same-model timeout asks `timeoutFallbackFor` for a model the ledger confirms in the role and reviews with it. A fallback Go cannot pick like Node (adaptive options it does not model, two config entries for one model with different effort, a null ledger row) is still recorded as `unavailable` with `next: retry` and never handed over. Since B538 the review session also recovers like Node, byte-equal on Node's goldens: the `levels.L2` fallback ladder (a schema miss, timeout or at-capacity answer moves to the next entry; an openai entry is skipped closed book), `review.routes` recovery (each routed entry once, then `review.schema_fallback` and `unavailable`) and `review.second_levels` (after an earlier failure on the packet, one try on the second level and its ladder, with the `review_schema_fallback` warning; a same-model or closed-book second level is `unavailable`); the timeout fallback takes the ladder, second level and route entries as candidates like Node. Before any write the worker checks that the Go session can run every config the review may spawn on. A malformed shape (a `review.routes` or ladder that is not a list, an entry that is not an object or has no model, a provider or effort that is not text) stays unsupported (nothing written), and so do the recheck session's ladder, routes and second level. Since B517 Go plays the recheck round like Node: the fix hunks, the recheck packet and session (the timeout retry, the coverage and hunk checks, the stub guard), stale and repeated findings, late findings, the `patch_check` round with the L3 rung, the `review.round` and `review.cap` rows, and the reopen of a cap stop (a raised `max_rounds_per_file`) and of a split stop (a raised budget) on the next ticket. Since B1019 (Go only, no Node parity) an oversized Markdown heading section is subdivided at paragraphs, then diff lines, including deleted and headingless files; each part must pass, all diff coordinates and no-newline markers are preserved, and recheck findings go to one part. A single line or fixed packet overhead that cannot fit still stops with `split_required`. Since B683 a Markdown recheck over the budget runs in Go section by section like Node's `packRecheck`: the fix diff is cut at the current file's headings, each open finding goes to the section whose hunks hold or sit nearest its line, every section packet is built and held to the budget before any session, then one recheck session runs per section (its findings named `S<n>.<id>`, an unavailable section's row carries `section`), and heading-level packets that fit retain the byte-equal Node behavior (emoji headings and a heading cut inside a surrogate pair included); the former group-alone split stop is superseded by B1019's Go-only finer split. Since B704 a recheck stop whose named heading is cut inside a surrogate pair runs in Go too: the stop message and the state keep the lone high half as Node writes it, byte-equal to Node's golden. Since B704 the worker's readers of ledger rows, review states, `worker.json`, tickets, the fix-loop state and the registry keep a lone surrogate escape as `JSON.parse` does, and ticket and answers ids hash its U+FFFD form like Node; a ticket whose file, tree, by-file, run or block field holds one, a block entry or worktree path with one, and a config snapshot with one still go to Node (Node meets U+FFFD in paths, file reads, hashes and argv there). Still with Node (unsupported, nothing written): a recheck with no `levels.L2`. Since B623 Go also serves a ticket whose file has a signed `review.reopened` row (an agent's agreed reopen of open findings, a human or automatic reopen of a stopped file, a reopen of a lost state) and the autopilot extra rounds (each `autopilot.extra_round` row whose grant covers `round:extra` and whose acted `allow` decision is at most 30 minutes old raises the round cap by one), byte-equal on Node's goldens, and reads a ticket's `reopened_at` like Node's `Date.parse` (an unreadable stamp is `bad-ticket`); a grant, stop or extra-round date Go cannot read like `Date.parse` still hands the ticket to Node. Since B731 a ticket whose `started_at`, `finished_at` or `duration_ms` holds a lone surrogate escape (such as `"\ud800"`) is served in Go: those fields only decide a retry and are replaced by the attempt's timings, so Go writes Node's files (tests against Node goldens also cover one in `queued_at`, another field and a key, read as `JSON.parse` does since B704). Since B533 a worker with a Jev key serves in Go: it resolves the key at boot like Node (the env variable, the file store and a still-valid 1Password cache entry; the serving line says `jev key resolved`). Since B788 a 1Password `op://` reference with no unexpired cached key no longer hands the worker over: the worker runs `op read` as `doctor` does (each attempt capped at 6 s, so it announces inside `run start`'s wait) and caches the key for `keys.cache_hours`; when `op` fails (signed out, not found, missing, no answer) or the key store index cannot be rewritten, the worker serves without Jev and prints one `worker: warning: …` line on stderr with the reason and the fix (`op signin`, then `code-forge keys test jev`), and the review asks System 1 (Jev) like Node, byte-equal on Node's goldens: the `defect` question in a full round and on the recheck's late findings (with `source` `jev`, `s2`, `s2-fallback` or `shadow` for a judge's findings, `p` and `band` in the `review.triage` rows), the `resolved` question that closes open findings before the recheck session (since B1333, Go only, no Node parity: only nits; critical and warning go to the reviewer; one signed `review.s1_resolved` row per answer at or above the threshold; all closed: no session), Node's request, retries (0.5 s, 2 s, 8 s), per-attempt timeout and failure kinds, `system1.disable`, `system1.criteria_extra` and `thresholds.findings`, and one `s1_fallback` warning when Jev gives no answer. A `criteria_extra` whose key order Go cannot keep, or `thresholds.findings` values that are not numbers, are unsupported for the ticket (nothing written). The key never reaches the session environment, the rows or the output. Since B545 these run in Go too, byte-equal to Node's goldens: a light block's batch round (every changed file in one full-lens L2 session, the batch and cap rows and per-file outcomes), Markdown files over the budget reviewed section by section, the dual lenses with the L3 judge, consensus review (`review.multimodel`, the second reviewer on `review.second_levels.L2` or `review.second_provider`), the recheck session's recovery (the second level after a schema miss or timeout and its ladder, the `levels.L2` ladder's same-model retry, `review.routes`) and an L2 ladder entry with no provider in adaptive routing. Still with Node (unsupported, nothing written): a judge with no `levels.L3` and an adaptive pick that chooses the ladder entry with no provider. Since B696 a Markdown heading cut at 120 UTF-16 units inside a surrogate pair runs in Go too: it keeps the pair's high half as Node does, and the result, `review.*` rows and signed rows write it as `\udXXX`, byte-equal to Node (ledger rows and the signer's canonical form now carry lone surrogates; a `needs_file` path cut at 200 units and a diagnosis message cut at 120 keep it the same way); since B704 a recheck stop that names such a heading runs in Go as well. Since B537 Go builds the rest of the review packet like Node, byte-equal: related files and definitions (with the import-header context), the deletion note, the test-quality hint and moved-code hints with peer files in a full review (also in a Markdown section and its size measure, the judge packet, and a light round after the cap with peer files), and in a recheck `review.recheck_scope: file` (the packet against the block base), moved-code hints and cross-file evidence from the block's other changed files (the cap, the trim and the cut line). Since B564 a fix-loop recheck with a base is checked against Node's own packet builder for one peer, several peers, a moved-code hint alone, a moved hint plus cross-file evidence, over the budget (the cut line, or nothing) and no peers, and `worker --run <id>` serves such a recheck of a .js file end to end with no hand-over. Still with Node: a `recheck_scope: file` diff that fails to read (Node throws). Since B551 a ticket whose review level is on openai runs in Go when `review.allow_open_book_codex: true` lets the Codex reviewer run (Node's `codex exec` argv, the packet on stdin, the OpenAI-strict schema file, the `-o` answer file, the null-drop and coerce of the finding answer, usage and cost rows), byte-equal to Node's worker on the same repo and fake `codex` CLI; an openai level with an effort the codex builder refuses, or a schema whose OpenAI-strict form differs, is unsupported for the ticket (nothing written). Since B573 the Go worker, the daemon (`internal serve`) and every Go verb record each child they start (`git`, gates, `security`, the proof export) in the run root's pid registry like Node's exec (`pids/<pid>.json` while it runs, the owner pid, start time and run id in its environment), so a sweep can stop an orphan; `ps` probes and children Node also starts without its exec stay as they were. Since B602 the daemon keeps SIGTERM and SIGINT handled until it exits, so a second stop signal (a stop of the worker's process group, then the worker's daemon stop) no longer kills it before it removes that temp root. Since B627 a `needs_file` round whose session times out is not lost (Go only, no Node parity): the engine writes one signed `review.needs_file_timeout` row (`ticket`, `lens`, `requested_paths`, `attempt` 1, `retry` true) and the next ticket for that file starts its reviewer with the requested files already attached, in a session of its own with a fresh timeout clock; the paths are read back only from signed rows of the same run, block and file and go through the round's own refusals (outside the project, absolute, secret-like, unowned, unchanged, gitignored). One retry: a timeout of the retry writes `attempt` 2 with `retry` false and the file is reviewed as before. Since B627 a `needs_file` round whose session times out is not lost (Go only, no Node parity): the engine writes one signed `review.needs_file_timeout` row (`ticket`, `lens`, `requested_paths`, `attempt` 1, `retry` true) and the next ticket for that file starts its reviewer with the requested files already attached, in a session of its own with a fresh timeout clock; the paths are read back only from signed rows of the same run, block and file and go through the round's own refusals (outside the project, absolute, secret-like, unowned, unchanged, gitignored). One retry: a timeout of the retry writes `attempt` 2 with `retry` false and the file is reviewed as before. Since B629 (folds B321, Go only, no Node parity) a reviewer that is still unavailable after the built-in recovery (a timeout or a failed session) walks the owner's `review.on_unavailable` routes for its level in order, waiting `review.on_unavailable_backoff_s` (default 0, 30, 120 seconds, the last entry repeated) before each step that runs and writing one signed `review.unavailable_fallback` row per step (`from_*`, `to_*`, `reason`, `attempt`, `waited_ms`, `skipped` closed-book or not-runnable); the first route with a valid review ends the walk and a used-up chain leaves the file unavailable as before. A route (level, provider, model) that timed out on 2 tickets in a row in a run is benched from its level's ladder and the chain for later tickets (signed `review.route_timeout`, `review.route_benched`, `review.route_reset` rows), until it answers again or `run start --reattach` writes `worker.reattach`. Since B630 (Go only, no Node parity) a file still unavailable after that chain, in a run with an active autopilot grant, gets one substitute review when the grant allows `review:substitute`: a signed `autopilot.decision` row (`decision: substitute`, `failed_providers`, `provider`, `model`), then one closed-book review on a configured provider none of the failed sessions used, whose `review.result`, `review.round` and `review.approved` rows carry `source: substitute`; without the scope one signed `acted: false` row names the owner's `autopilot start ... --allow review:substitute` command and the file stays unavailable. Since B734 a SIGTERM or SIGINT that lands during the orphan sweep after a drain ends the sweep: the stopping worker reads no further process environment (`ps -E`, one per init-parented process of the user) and signals no further orphan, so it stops in about a second instead of after the whole sweep (which passed 30 s under a background QoS throttle); a skipped orphan is left to the next sweep. Since B757 the worker's orphan sweep reads the owner markers with the same reader as `run start` and `sweep` (Node's rule: a value stops at a line end), so a marker value no longer runs over a line end into the next `ps` row. Since B767 that sweep stops only an orphan whose `HOME` is the worker's own `HOME` (one rule with the `sweep` verb, `worker.OrphanOwner`): an orphan of another `HOME` or of no `HOME` is left alone, and a worker with no `HOME` stops none. Go only: Node's sweep is synchronous and runs to its end before the signal handler. |
| `spawn` | `--help` and `-h`, usage errors and unknown flags, a config that does not load, a bad `--timeout`, a `--schema` that cannot be read or is not JSON, a bad `--run` id, and a bad `--level` or `--role` when no `--run` is given (B460). A foreground closed-book session with no `--run` for the roles reviewer, judge, s2, author and delegate on anthropic and xai steps, with no schema or the finding schema, and `--print-argv` (B477): the same argv, fallback ladder, rate-limit retries, timeout, codex skip note and closed-book refusal, result line, exit code (0, 1, 2 or 3) and ledger row as Node. The same session with `--run` (B482): the run's temp root, then the run-pinned gate before each step — `budget.usd` (the reached, estimate-above and would-exceed refusals, the spend-unreadable refusal, the 80 % warning row, stderr line and error-log warning) and the autopilot category cap (the paused refusal with the saved pause and one signed `autopilot.pause` row, the unreadable-record refusal) — under Node's `budget:<run>` lock, with the child's `CODE_FORGE_RUN_ID` and pid entry as Node. Since B549 the coder and facts roles and `--background` run in Go too: the coder prompt with `--block` (the block brief and missing acceptance lines from the run record, the TESTS line and the sentinel), the coder `sentinel` result field, `--run` with the run-start `coder.sandbox` check (the snapshot-hash and `sandbox-changed` refusals), the facts session's argv, and the background start (the detached child, `session.log`, `session.err.log`, `pid.json` and the run's pid entry), byte-equal to Node. Since B551 the same session on openai steps (Codex) when `review.allow_open_book_codex: true` lets them run (delegate stays refused): Node's `codex exec -m <model> [-c model_reasoning_effort=<e>] -s read-only --ephemeral --ignore-rules --ignore-user-config -C <session>/cwd --skip-git-repo-check [--output-schema <session>/schema.json] -o <session>/out.json --json -` argv, the packet on stdin, the OpenAI-strict schema file (0600), the answer read from the `-o` file, usage from the JSON events (estimated when none), the finding answer's nulls dropped and `passed` coerced, Node's error events (usage limit as `rate-limited` with its retries, 401 login expired, 503 at capacity falling to the next step), timeout, non-zero exit, the result line and ledger row byte-equal to Node. Since B551r a coder step on openai (Codex) runs in Go too, foreground and `--background`, byte-equal to Node: `codex exec -m <model> [-c model_reasoning_effort=<e>] -s workspace-write [--add-dir <worktree git dirs>] -c sandbox_workspace_write.exclude_tmpdir_env_var=true -c sandbox_workspace_write.exclude_slash_tmp=true -c approval_policy="never" -C <cwd> --json -o <session>/out.json <prompt file>`, a fresh `CODEX_HOME` per session under `<run root>/codex-homes/` (the code-forge rules file and the real home's `auth.json`), the answer and `sentinel` read from the `-o` file, and `outPath` in `pid.json`; the facts role on an openai step runs the closed-book Codex session. Since B556 facts with `--cwd` runs in Go too: the cwd must sit in the run root's facts snapshot area, with Node's refusal text and exit 2 otherwise. Since B618 a Codex coder step with `coder.sandbox` set runs in Go too, foreground and `--background`, byte-equal to Node: the `workspace` profile (the default) as above, `toolchain` with one `--add-dir` per checked `add_dirs` entry before the worktree git dirs, `full` with `-s danger-full-access` and no `--add-dir`, the `sandbox` field of the session row, and Node's `sandbox-dir-refused: coder.sandbox.add_dirs[<i>] is refused — <why>` refusal with exit 1 and nothing left behind (a path that is not absolute or `~/`, symlinks that cannot be resolved, the filesystem root, the home directory or a folder that holds it, a protected home folder such as `~/.ssh` or `~/.codex`, the run temp root or the session `CODEX_HOME`). A coder spawn with `--run` and `--block` re-checks the block base's CI like `block open` (B920) and refuses on a red base with `land.require_ci: github` (B982). | A Codex coder step whose `coder.sandbox` is not a mapping or names an unknown profile (`spawn-codex-sandbox`: Node fails with a TypeError; since B618 a mapping with no or a known profile runs in Go), a run record Go cannot read like Node or an odd block or acceptance shape (`spawn-coder-run`), a background CLI that cannot be found (`spawn-background-start`), a coder `--cwd` that is not a directory, a `tmp.root` that is not a string or that the run root refuses, an autopilot grant whose `until` or `started_at` date may parse differently, a level or fallback step Node rejects later (no level, no model, an unknown provider or effort), a `--schema` other than the finding schema or not UTF-8, a brief that cannot be read, and no `HOME`; an openai step with an effort the codex builder refuses, or a `--schema` whose OpenAI-strict form differs from it (since B551). |
| `review` | `--help` and `-h`, usage errors, not inside a git repository, a base that does not resolve, a bad `--files` path, and the whole run when nothing is left to review (text or `--json`, with the skipped-file notes) (B460). Since B553 Go runs the review of one file: config, `--acceptance` and `--intent`, `--run` reuse and an ended run, the run start, the review block, the ticket, the wait, block stop, run end and the worker reap, Node's progress lines, fix list, totals, `--json` and exit codes, and the signals (first: block stop and run end; second: a quick stop, exit 1). Since B561b Go also runs several files and test-like files (byte-equal to Node goldens). | No `HOME` (`review-home`), a config Go cannot load like Node (`review-config`), an `--acceptance` file Go cannot check like Node (`review-acceptance-shape`), a `--run` record that cannot be read (`review-run-record`), no own binary path (`review-self-binary`), a temp root that cannot be made (`review-tmp-root`) and a git error (`review-git`). Go decides each before it writes anything. Since B476 the Go package `native/review` reviews the ticket on the single-reviewer path in the Go worker. |
| `autopilot status`, `autopilot stop`, `autopilot start`, `autopilot round`, `autopilot level`, `autopilot waive`, `autopilot binnacle`, `autopilot log`, `autopilot ask`, `autopilot approve` | `autopilot status --run <id>` (text and `--json`, spend per category, paused categories, the one signed `autopilot.expire` row when the window is over) and `autopilot stop --run <id>` (the signed `autopilot.stop` row and the record update), with or without a link: a grant with no link writes and refreshes the binnacle files as Node does (B478). `autopilot start --run <id> --yes`, with no terminal (refused, exit 2, as in Node), and at a terminal without `--yes` (the same yes/no prompt; anything but yes cancels) (B478): every input check, the signed `autopilot.grant` row and the grant record. `autopilot binnacle` and `autopilot log` (B478). `autopilot round` (the signed `autopilot.extra_round` row) and `autopilot level` (the recorded lane, the level rule and the signed `autopilot.level` row) with Node's checks and refusal texts (B478). Like Node, once a command has read the run's signer key (a signed write, or the decision check of `round` and `level`), every stdout and stderr line and every binnacle field masks the key as `[REDACTED]`; before that point nothing is masked, as in Node (B478). `autopilot --help`, `autopilot <sub> --help`, `-h`, usage errors, unknown flags and the `approve --yes` refusal for every subcommand (B461). A run with active approvals that are not due yet (B484). `autopilot ask` up to the delegate session: every usage, option and subject check, an unknown scope, and every grant refusal (`no-grant`, `run-ended`, `stopped`, `expired` with its one signed `autopilot.expire` row, `denied`, `not-allowed`, `paused`) in text and `--json`, exit 1, as in Node (B484). `autopilot approve` up to the owner's prompt: every input check, fixed keys, an ended run, an active approval on an overlapping key, and the no-terminal refusal (exit 2) (B484). A due approval whose check needs no `.code-forge.yml` write and no run reload: a step whose signed row is still pending, a key with a prototype segment, a config that is missing or unreadable, a value changed by hand (the signed `autopilot.restore_skipped` row) and an ended run whose file already holds the old value (the signed `autopilot.restore` row), with Node's lines, approvals lock and record update (B490). `autopilot approve` at a terminal up to the change: the same yes/no prompt, wrapped as clack wraps it, the cancel text (exit 1), a failed prompt (exit 1), `--until` checked again after the answer, and the refusals for no config, an unreadable config and a key that already holds the value (B490). A due approval of an ended run whose `.code-forge.yml` needs the old value back is written in Go with the `yaml` package's exact bytes (comments, blank lines, quoted text, flow and block lists, document markers, CRLF, no final newline), through a temp file and rename that keep the file's mode; a parent that is not a mapping and a write that fails are the same WARN lines as Node's (B494). `autopilot ask` when the grant lets the question through: the delegate model session (the same prompt, lens, schema and CLI arguments, the budget gate, the signed `session` and `autopilot.decision` rows), an answer acted on, a session that fails, times out, is refused by `budget.usd` or answers outside the schema or the options, in text and `--json`, exit 0 or 3, as in Node (B536). `autopilot approve` after the owner's yes: the `.code-forge.yml` change with the `yaml` package's exact bytes, the run reload past the grant's limit guard, the signed `autopilot.approve` row and the stored approval, and the refusal for a key under a value that is not a mapping (exit 2); a due approval of an active run is written back and the run reloaded in Go too (B536). `autopilot waive` (B681): Node's checks in Node's order and refusal texts (each missing flag, the severity, the finding id, a reason that still looks like a secret after the scrub, `proof`, the decision id, the path, the run, the block, a severity that is not recorded, not verified, unknown, critical or different, the grant and the delegate's decision), the signed `review.waived` row (`by: autopilot`) and the tracked GitHub issue: deduped by its body marker (a comment on the issue found), else created (with the `autopilot-waiver` label, then without), and with no `gh`, no login, no repo, a body that looks like it holds a secret, a failed search, comment or create the waiver still stands with one signed `autopilot.issue_failed` row; a refusal after the issue was made comments the cancel on it. `autopilot start` without `--yes` when stdin is a terminal and stdout is a file or a pipe: the same prompt, written to stdout at 80 columns, colored only by `FORCE_COLOR` as Node's `styleText` does (B681). Since B922 `autopilot ask --speed` takes the option named by `--fastest` (B983: never the option order; without it, or with one that is not an option, exit 2) at once under a grant that lets the scope through: no delegate session, one signed `autopilot.decision` row with `speed: true`, shown in the binnacle as a speed choice. | an `ask` delegate session Go does not run like Node (`autopilot-ask`: a run with no config snapshot, a context file that is not UTF-8, a grant whose scopes or level are not text, a session the Go spawner does not serve), an `approve` change Go cannot write without touching other lines (`autopilot-approve-yaml-shape`: since B781 a config shape no longer returns it; see below) or an edited config Go does not load or check like Node, such as one Node calls invalid, `!!` tags, secret-shaped values or sandbox directories (`autopilot-approve-reload-shape`; B787: when `.code-forge.yml` is already invalid the refusal before the prompt reads `fix .code-forge.yml first: it <why>; nothing was changed; run code-forge validate`, exit 1, and `!!` in a comment or quoted string is text, not a tag; the same for a due approval of an active run: `autopilot-restore-reload-shape`), an approve prompt with text that is not printable ASCII, such as a surrogate pair escape (`autopilot-approve-value`; a `--value` with a lone `\uD800`-`\uDFFF` escape runs in Go since B732: written to `.code-forge.yml` as the `yaml` package writes it, reloaded, signed and restored at until like Node), a config that changed while the owner was asked (`autopilot-approve-changed`: Node asks again), a config Go reads differently from Node, such as a BOM, bytes that are not UTF-8 or a number that is not finite (`autopilot-approve-config`, `autopilot-restore-config`), a due approval whose file needs the old value written back in a YAML shape Go does not write byte for byte (`autopilot-restore-write`: tabs, anchors, block scalars, a second document, long text the `yaml` package folds, and a second due approval read after a Go write), and an approval or grant shape Go does not expect; a `round`, `level` or `waive` whose block name, file path, plan table, lane answer or decision row Go could read differently from Node (for example a block named `constructor`, a path with `./` or `//`, a non-ASCII table header or lane answer, an object decision); a run record Go cannot read, a ledger or spend row Go cannot read, and no `HOME`. Go writes nothing before it hands over. |
| `help`, `version`, `init`, `native-status`, `facts`, `author`, `s2`, `jev`, `proof` | `help` (also no verb, `--help` and `-h`) runs in Go with no install and no hand-over since B613: one line per command from Go's help table (`help_list.go`), top-level commands first, then a heading per group with its sub-commands, `(owner)` after human-only commands, internal verbs hidden, color only at a terminal without `NO_COLOR`; `help <command> [<sub-command>]` and `<command> [<sub-command>] --help` print Description, Usage (the command's own usage text) and Options; `help --json` prints `[{name, summary, owner, group}]`, also kept in `docs/reference/command-summaries.json`. Since B648 `docs/reference/commands.md` is generated from that same Go help table by the hidden `help --commands-doc [--root <dir>] [--check [<file>]]` (`sh scripts/gen-commands-doc.sh` builds the binary from source and runs it; `scripts/gen-commands-doc.mjs` is a thin wrapper around it), so a help change made only in Go reaches the page; since B801 the same run also writes `docs/reference/commands.json`, and each command on both carries its purpose, when to use it, its flags (name, type, default, meaning), examples with their recorded output, exit codes, the `--json` shape and related commands (`help_reference_data.go`; the examples run against the real binary in `TestB801DocExamplesRun`, and `CODE_FORGE_B801_RECORD=1` records them again; since B1004 a record holds no machine value, so `sh scripts/cf-release.sh regen-docs` writes the same file on any machine: `queue --json`'s `changed_slots` and a context pack's `tokens` are masked, and the examples' sandbox stops its workers after the block examples, so no worker asks the owner during the autopilot examples at a machine-dependent moment); `block --help` and `-h` print the block usage in Go with no hand-over. Since B877 `status`, `decisions [list]` and `docs [sync|path]` answer `--help` and `-h` with their help page on stdout and exit 0, like every other command (they exited 2 before). `version` (also `--version` and `-v`) with Node's text. `--help` and `-h` of every one of these verbs, their usage errors and unknown flags, with the same breadcrumb and error log (B458). Since B550 `author`, `s2` and `jev ask` run in Go. `author` and `s2` on an anthropic or xai level: the prompt, the provider CLI call and its argv, the answer schema check, the draft or answer output, the ledger rows and their cost, and Node's refusals (bad `--job`, no or stale facts sheet, an unreadable file, a bad run id, a packet with no question or too long a question). `jev ask`: `--rules` answers, the Jev request with the key from its env variable or the file store (`CODE_FORGE_KEY_BACKEND=file`), its retries and failure lines (`network`, `unavailable`, `unauthorized`, `invalid_request`, `unexpected_status`), a missing answer, the decision bands and `thresholds`, the `keys.cache_hours` warning, the `decision` ledger row, and the refusals (an unreadable `--state`, a disabled question, no key, a config Node cannot load). `proof baseline`, `proof tier` with or without a project config (the config rules, B462), `proof lock`, `unlock`, `restore` and `export` (also `--remove`) with the same output, exit codes, run record, lock, journal, export tree and signed ledger rows as Node (B462), and the `red-green` argument checks (including the `--test` path rules). `proof red-green` itself (B481): the export isolation and the lock, the revert red and the assertion-deletion red, setup commands, the journal and its restore, the signed `export` and `red-green` rows and the JSON result, with Node's output and exit codes; since B827 also the `proof.runners` path with no hand-over (entry match, tokens, the `junit`, `swift` and `xcodebuild` adapters with the xcodebuild precheck, the RED and GREEN report classifiers, the default PHP runner for a `.php` test in a Laravel or Pest project, and the row's `runner`, `failed_tests` and `env_keys`), from the export and from a block worktree; and every project config rule `proof` checks, including `proof.runners`, `review.routes` under multimodel and `coder.sandbox.add_dirs` (B481). Since B502 `init` serves the refusals that come before the wizard writes: every usage error, no `HOME`, a `.code-forge.yml` that cannot be loaded (`read-error`, `migrate-error`, a root that is not a mapping), and the draft-PR refusal (`--coder-may-open-draft-pr yes` without push) when no prompt runs, with Node's stderr, exit code, init log file and agent JSON line. Since B527 `init --no-interaction` (and init with no terminal) sets the project up in Go: gate and proof detection, the settings summary, the merge with an existing `.code-forge.yml`, the config checks and their errors (exit 1 and 2), the `.code-forge.yml` write with the `yaml` package's exact bytes (or `unchanged`, which keeps comments), the skill links (symlink or copy, project or global) and `installs.json`, the user config, the engine stop text, the init log and the agent JSON line, byte-equal to Node. Since B528 `init` at a terminal runs the wizard in Go: every prompt (provider, levels with the re-ask on a bad answer, multimodel, harnesses, link mode, engine, push and draft PR, Solo project), its text, default, choices, keys (arrows, space, enter, y/n, Esc, Ctrl-C, Ctrl-D, line editing), the summary, the gates and proof choice (use, customize, later), the apply confirm for an existing `.code-forge.yml`, then the same setup as B527; the terminal output, files, init log and exit codes (1 on a cancel, 13 with Node's warning when the input ends at a prompt) are byte-equal to Node. Since B548 the setup's steps after the write run in Go too: the Jev key from `CODE_FORGE_KEY_JEV` or the file key store (`CODE_FORGE_KEY_BACKEND=file`, with its 24 h expiry cap and expired-entry removal), `--tools recommended` with `--yes-tool` installs, `--refresh-models`, and the quick doctor (config, links, keys and reviewer rows, its `doctor` lines and JSON summary, exit 1 on a FAIL row), byte-equal to Node. Since B611 the wizard's Jev step and doctor step run in Go too: a Jev key found by the auto step (`CODE_FORGE_KEY_JEV`, the file store, the macOS keychain through `security` or, since B679, the Linux Secret Service) with its `keys:` line, else Node's Jev source prompt (skip, an env variable with its check and re-ask, a pasted key stored masked in the file store, the macOS keychain or (B679) the Linux Secret Service with its index row, or a 1Password reference, item ID or link resolved with `op item get`, its retry and failure lines), and the doctor run after the setup unless `--skip-doctor`, with the terminal output, files, init log and exit codes byte-equal to Node. Since B726 the wizard draws text of any width like Node: levels, the Solo project, gates, proof lists and the summary with CJK, emoji and their sequences, combining marks, full-width forms and zero-width joiners are measured and wrapped as clack does (fast-string-width, NFC before the wrap), and `.code-forge.yml` and the user config are written with that text as the `yaml` package writes it, byte-equal to Node. Since B555 `facts` serves every refusal Node makes before its session in Go, with Node's stderr, exit 2, breadcrumb and error-log row and nothing written: a `.code-forge.yml` that is missing, unreadable or has a version Node refuses, a `--brief` that is not a readable file, a `--sources` path that is not a readable file or folder, a bad `--timeout` and a bad `--run` id, checked in Node's order. Since B556 the `facts` run itself is Go's too, byte-equal to Node: the claim tokens, the read-only snapshot at HEAD (git archive, the in-project `--sources` under `_sources/`, sealed read-only, secret and ignored files left out), the packet, the L0 facts session on anthropic or xai with its fallback ladder (since B582 also a Codex (openai) step anywhere in the L0 ladder: the read-only `codex exec` argv in the snapshot, the packet on stdin, the OpenAI-strict schema file, the `-o` answer and the usage limit, 401, 503, timeout and exit moves), the answer checks and their downgrade lines, the sheet, the `session` and `facts.built` ledger rows, the breadcrumb and error-log row, and `--run` with its run root. Since B568 these run in Go too, byte-equal to Node: glob path claims (`*`, `**`, `?` and `[...]`, matched like Node's `path.matchesGlob`; since B577 also braces, backslashes, `[:ascii:]` and `[:xdigit:]`, unclosed extglobs and non-ASCII text with Node's case folding), a `--brief` that is not UTF-8 (decoded with replacement characters like Node), a run root inside a git work tree (the snapshot moves to Node's `facts-<hash>` temp root), `--sources` outside the project (mounted at `_sources/<label>` in the snapshot), and Node's crashes with stderr, exit 1 and error-log row: no `levels.L0` or no model or provider on it, a relative or non-text `tmp.root` with `--run`, an untrusted tmp base, and the facts cwd refusal inside a git work tree. Since B828 `init` (also with `--no-interaction`) adds `.code-forge/` to the repository's `.gitignore` after it writes the config and prints `.gitignore: added .code-forge/`, with the same rules and the same tracked-files line as `upgrade`; outside a git work tree it writes no `.gitignore`. `proof export` and `proof red-green` refuse before any write (exit 1) while git would see `.code-forge/`: `proof <verb>: .code-forge/ is not ignored by git, so the export (copies of .env) would be visible to git; nothing was exported. Fix: …`. | `init` at a terminal Go does not draw like Node (`init-interactive`: `FORCE_COLOR` with `NO_COLOR` or `NODE_DISABLE_COLORS`, whose warning carries Node's pid, clack's accessible mode from `ACCESSIBLE`, fewer than 60 columns or 24 rows; since B703 Go draws Node's colours or none by Node's colour depth, and clack's ASCII symbols on `TERM=linux`); in the wizard, `--refresh-models` with a cache file Node cannot write (`init-models`, as in the setup; since B703 a cache that is not JSON is skipped as in Node, and `--yes-tool` installs run in Go), a config whose level, Solo project id or tools value has a type Node prints as JavaScript would, such as a number effort, a list as a level or a map as the Solo project id (`init-wizard-shape`; since B726 text of any width runs in Go), a hint state Go cannot judge (`router-hint-state`, as in other verbs), and a launcher file Go cannot read or that holds another top-level await (`init-wizard-eof`; since B703 Go writes the end-of-input warning for any launcher path, encoded as Node's file URL), all decided before the first prompt, and since B611 a Jev key store or index Go cannot read back like Node (`init-jev-key`) or a keychain key the Jev auto step cannot open (its own reason, as in the setup below), also decided before the first prompt; in the setup, a Jev key from the OS keychain where Go cannot open it (`init-jev-keychain`: no `--no-jev`, `--jev-env`, `--jev-ref`, `keys.jev` or `CODE_FORGE_KEY_JEV`, the default key backend, and Windows, Linux with the binding but no Secret Service, a failing `security` or Secret Service, or an item Go cannot decode; since B610 a macOS keychain key is read in Go through `security`, since B679 a Linux Secret Service key), a file-store key file or index Go cannot read back like Node (`init-jev-key`), a 1Password item ID (`init-jev-op`), `--refresh-models` with a models cache Go cannot write like Node (`init-models`), a doctor that hands over on its own reason, such as `doctor-key-store` when it reads the keychain (decided before init writes anything), a link Go cannot place like Node (`init-links`), an existing `.code-forge.yml` Go cannot rebuild byte for byte, such as a custom, binary or timestamp tag, a standard tag that does not fit its value, an anchor, alias or tag on a key, an alias to an empty map or list, or a value of an unexpected type (`init-config-shape`; since B686 anchors, aliases, `<<` keys and the standard `!!str`, `!!int`, `!!float`, `!!bool`, `!!null`, `!!map` and `!!seq` tags are read and written in Go like Node: a shared object kept once with `&a1` and then `*a1`, a merged one written out), a merged config with a schema issue, a secret-shaped value or `coder.sandbox.add_dirs` (`init-config-check`), and a user config Go cannot read like Node (`init-user-config`: a `%` directive, a custom tag or a YAML syntax error; anchors, aliases and standard tags there run in Go since B686, and a repeated key or too many aliases reads as no user config, like Node), a `--jev-ref` 1Password link (`init-jev-link`), an argument that is not UTF-8 (`init-arg-encoding`), a `.code-forge.yml` YAML syntax error, BOM or non-UTF-8 bytes (`init-config-syntax`), an existing provider or levels Node's answer step may throw on (`init-answers`), a `HOME` or project path that is not UTF-8 or holds U+2028/U+2029 (`init-output`), a glob path claim whose segment needs a Unicode POSIX class (every `[:class:]` but `[:ascii:]` and `[:xdigit:]`), has an extglob opener (`!(`, `?(`, `+(`, `*(`, `@(`) with a `)` after it, or ends a case-insensitive `*`/`?` suffix with a sigma (`facts-glob-claim`, since B577), and a config, schema, home or session shape Go cannot serve like Node, such as an autopilot grant or ledger row whose date Go may parse differently (`facts-session`, decided before any write since B568), a `--run` root Go cannot create, or a gate whose files change during the run (`facts-session`, everything made removed and the breadcrumb put back), a `facts` call whose `.code-forge.yml` has a YAML syntax error (`facts-config`: Go's parser words it differently); for `author` and `s2`, decided before any session or write: a Codex (openai) level with an effort outside `minimal`, `low`, `medium` and `high`, or a provider shape the Go session does not take, such as an effort that is not text or an anthropic effort Node's builder refuses (`author-provider`, `system-two-provider`; since B618 an openai level otherwise runs in Go: Node's closed-book Codex refusal with exit 2 and, with `--run`, the run root kept, the open-book Codex session when `review.allow_open_book_codex: true`, and a provider with no CLI mapping, also after a fallback step that is unavailable, refused like Node with exit 2), an input file that is not UTF-8, a packet number or value Node words differently, a brief Go cannot name or an output path Node cannot write (`author-input`, `system-two-input`; since B728 an `s2 --packet` with lone surrogate escapes runs in Go: the prompt and `packet.md` are byte-equal to Node's, with U+FFFD for each lone surrogate in text and `\udXXX` in the System 1 JSON), a YAML syntax error or a config value Node throws on (`author-config`, `system-two-config`), no absolute `HOME` (`author-home`, `system-two-home`); for `jev ask`: a `--state` file that is not UTF-8 or JSON, or not an object (`jev-ask-state`; since B728 a lone surrogate escape in the state runs in Go and the Jev request keeps it as `\udXXX`, byte-equal to Node), a YAML syntax error, a relative `--cwd`, a bad slug or band (`jev-ask-config`), a key in an OS keychain Go cannot open (Windows, Linux with the binding but no Secret Service, a failing `security` or Secret Service; since B610 a macOS keychain key is read in Go through `security`, since B679 a Linux Secret Service key), a 1Password read or an expired or too-long cached key (`jev-ask-key`), a question payload Go cannot build (`jev-ask-payload`), a Jev answer Node's decision throws on (`jev-ask-answer`, after the call, before any write) and no absolute `HOME` (`jev-ask-home`), a project config Go cannot load for a reason that is not a load error (`proof-config`), a `proof red-green` whose snapshot Go cannot read (`proof-snapshot`) or that meets another error before the export (`proof-red-green`), a `proof export` with a git step, run record or `proof.export` list Go cannot read (`proof-run`), and `version` when Go cannot find its install. Each hands over with its own reason. |
| `autopilot status`, `autopilot stop`, `autopilot start`, `autopilot extend`, `autopilot round`, `autopilot level`, `autopilot waive`, `autopilot binnacle`, `autopilot log`, `autopilot ask`, `autopilot approve`, `autopilot digest`, `autopilot ratify`, `autopilot revert`, `autopilot found` | `autopilot status --run <id>` (text and `--json`, spend per category, paused categories, the one signed `autopilot.expire` row when the window is over) and `autopilot stop --run <id>` (the signed `autopilot.stop` row and the record update), with or without a link: a grant with no link writes and refreshes the binnacle files as Node does (B478). `autopilot start --run <id> --yes`, with no terminal (refused, exit 2, as in Node), and at a terminal without `--yes` (the same yes/no prompt; anything but yes cancels) (B478): every input check, the signed `autopilot.grant` row and the grant record. `autopilot binnacle` and `autopilot log` (B478). `autopilot round` (the signed `autopilot.extra_round` row) and `autopilot level` (the recorded lane, the level rule and the signed `autopilot.level` row) with Node's checks and refusal texts (B478). Like Node, once a command has read the run's signer key (a signed write, or the decision check of `round` and `level`), every stdout and stderr line and every binnacle field masks the key as `[REDACTED]`; before that point nothing is masked, as in Node (B478). `autopilot --help`, `autopilot <sub> --help`, `-h`, usage errors, unknown flags and the `approve --yes` refusal for every subcommand (B461). A run with active approvals that are not due yet (B484). `autopilot ask` up to the delegate session: every usage, option and subject check, an unknown scope, and every grant refusal (`no-grant`, `run-ended`, `stopped`, `expired` with its one signed `autopilot.expire` row, `denied`, `not-allowed`, `paused`) in text and `--json`, exit 1, as in Node (B484). `autopilot approve` up to the owner's prompt: every input check, fixed keys, an ended run, an active approval on an overlapping key, and the no-terminal refusal (exit 2) (B484). A due approval whose check needs no `.code-forge.yml` write and no run reload: a step whose signed row is still pending, a key with a prototype segment, a config that is missing or unreadable, a value changed by hand (the signed `autopilot.restore_skipped` row) and an ended run whose file already holds the old value (the signed `autopilot.restore` row), with Node's lines, approvals lock and record update (B490). `autopilot approve` at a terminal up to the change: the same yes/no prompt, wrapped as clack wraps it, the cancel text (exit 1), a failed prompt (exit 1), `--until` checked again after the answer, and the refusals for no config, an unreadable config and a key that already holds the value (B490). A due approval of an ended run whose `.code-forge.yml` needs the old value back is written in Go with the `yaml` package's exact bytes (comments, blank lines, quoted text, flow and block lists, document markers, CRLF, no final newline), through a temp file and rename that keep the file's mode; a parent that is not a mapping and a write that fails are the same WARN lines as Node's (B494). `autopilot ask` when the grant lets the question through: the delegate model session (the same prompt, lens, schema and CLI arguments, the budget gate, the signed `session` and `autopilot.decision` rows), an answer acted on, a session that fails, times out, is refused by `budget.usd` or answers outside the schema or the options, in text and `--json`, exit 0 or 3, as in Node (B536). `autopilot approve` after the owner's yes: the `.code-forge.yml` change with the `yaml` package's exact bytes, the run reload past the grant's limit guard, the signed `autopilot.approve` row and the stored approval, and the refusal for a key under a value that is not a mapping (exit 2); a due approval of an active run is written back and the run reloaded in Go too (B536). `autopilot start --until-done [--deadline <time>] [--blocks <id,…>]` and `autopilot extend --run <id> --until|--deadline <time> [--yes]`, Go only (no Node parity): an until-done grant ends when every planned block is closed (`--blocks`, else the run record's blocks; `closed` or `awaiting_human_check`), or at its deadline; the expiry check in every autopilot command and in the worker writes one signed `autopilot.expire` row with `reason: done` and the planned blocks; `extend` writes one signed `autopilot.extend` row and refuses an earlier time, an absent, stopped, expired or done grant and `--until` on an until-done grant with no deadline; status and the binnacle show the end condition (B634). `autopilot digest --run <id> [--json]`, `autopilot ratify <row-id> --run <id> [--json]` and `autopilot revert <row-id> --run <id> [--json]`, Go only (no Node parity): the digest of deferred human checks, substitute reviews, autopilot and counted agent waivers, active temporary config changes, extends and until-done ends, with each row's ratify and revert commands; ratify and revert ask the owner at a terminal (no `--yes`), are refused under an active grant, and write one signed `autopilot.ratify` or `autopilot.revert` row; revert puts a deferred block back to `awaiting_human_check`, writes a `review.unwaived` row for a waiver, makes a substitute approval stop counting at close (and `review-file --fresh` re-run it), and restores an approval's old value now (B635). `autopilot found --run <id> (--source <src> --title <text> --evidence <text> | --report <file> | --list) [--from <block>] [--json]`, Go only (no Node parity): a problem found during the run becomes a queued block of the same run (the next free id, a brief and an acceptance file under the run folder, a signed `autopilot.found` row, and a place in the until-done grant's planned blocks); a repeat with the same fingerprint is counted once; scope, security or secrets, delete and publish findings, and those past `autopilot.max_found_blocks` (default 10), wait for the owner; the binnacle lists found → block → state (B800). `autopilot waive` (B681): Node's checks in Node's order and refusal texts (each missing flag, the severity, the finding id, a reason that still looks like a secret after the scrub, `proof`, the decision id, the path, the run, the block, a severity that is not recorded, not verified, unknown, critical or different, the grant and the delegate's decision), the signed `review.waived` row (`by: autopilot`) and the tracked GitHub issue: deduped by its body marker (a comment on the issue found), else created (with the `autopilot-waiver` label, then without), and with no `gh`, no login, no repo, a body that looks like it holds a secret, a failed search, comment or create the waiver still stands with one signed `autopilot.issue_failed` row; a refusal after the issue was made comments the cancel on it. `autopilot start` without `--yes` when stdin is a terminal and stdout is a file or a pipe: the same prompt, written to stdout at 80 columns, colored only by `FORCE_COLOR` as Node's `styleText` does (B681). Since B921 `autopilot found` puts a finding in the backlog (state `backlog`, next release; no block; each backlog finding, never a queued or owner one, is one line in the workspace's `.code-forge/next-release.md` plan file, once per fingerprint, B984) unless it is `--severity customer-breaking` (or labelled so on a `FOUND` line); only those join the run. Since B922 `autopilot ask --speed` takes the option named by `--fastest` (B983: never the option order; without it, or with one that is not an option, exit 2) at once under a grant that lets the scope through: no delegate session, one signed `autopilot.decision` row with `speed: true`, shown in the binnacle as a speed choice. | an `ask` delegate session Go does not run like Node (`autopilot-ask`: a run with no config snapshot, a context file that is not UTF-8, a grant whose scopes or level are not text, a session the Go spawner does not serve), an `approve` change Go cannot write without touching other lines (`autopilot-approve-yaml-shape`: since B781 a config shape no longer returns it; see below) or an edited config Go does not load or check like Node, such as one Node calls invalid, `!!` tags, secret-shaped values or sandbox directories (`autopilot-approve-reload-shape`; B787: when `.code-forge.yml` is already invalid the refusal before the prompt reads `fix .code-forge.yml first: it <why>; nothing was changed; run code-forge validate`, exit 1, and `!!` in a comment or quoted string is text, not a tag; the same for a due approval of an active run: `autopilot-restore-reload-shape`), an approve prompt with text that is not printable ASCII, such as a surrogate pair escape (`autopilot-approve-value`; a `--value` with a lone `\uD800`-`\uDFFF` escape runs in Go since B732: written to `.code-forge.yml` as the `yaml` package writes it, reloaded, signed and restored at until like Node), a config that changed while the owner was asked (`autopilot-approve-changed`: Node asks again), a config Go reads differently from Node, such as a BOM, bytes that are not UTF-8 or a number that is not finite (`autopilot-approve-config`, `autopilot-restore-config`), a due approval whose file needs the old value written back in a YAML shape Go does not write byte for byte (`autopilot-restore-write`: tabs, anchors, block scalars, a second document, long text the `yaml` package folds, and a second due approval read after a Go write), and an approval or grant shape Go does not expect; a `round`, `level` or `waive` whose block name, file path, plan table, lane answer or decision row Go could read differently from Node (for example a block named `constructor`, a path with `./` or `//`, a non-ASCII table header or lane answer, an object decision); a run record Go cannot read, a ledger or spend row Go cannot read, and no `HOME`. Go writes nothing before it hands over. |
| `land` (top level) | Every form, with no hand-over (B689). `src/cli/land.mjs` holds the body of `block land` and has no handler of its own, so Node refuses it. Since B879 Go refuses it as a usage error, not a crash: the usage, `land: not a command on its own; code-forge block land lands a closed block` and `next: code-forge block land <id> --run <run>`, exit 2, the breadcrumb and the `errors.jsonl` entry (no router hint). `land --help` and `land -h` print Node's usage line inside the Go help page. The command stays out of `code-forge help`. | None. |
| `native-status` | The private daemon helper (B501): one status line per standard-input line (`{"runs":[...]}`, or `{"ok":false,"error":"status-unreadable"}` for a line Node cannot read), `\n`, `\r\n`, lone `\r`, U+2028 and U+2029 line ends as Node's readline, a missing `rows` read from the ledger, exit 0 and the breadcrumb (since B879; before, the router's `has no default export function` line with exit 1). Since B879 an argument, or a terminal on standard input (nothing piped), is a usage error: the usage, `native-status: takes no arguments (got <arg>); it reads status records piped on stdin` (or `native-status: reads status records piped on stdin; it takes no arguments`), `next: code-forge status`, exit 2 and the error log. `--help` and `-h` print the usage. Since B687 Go also serves what B501 handed to Node: lines read as Node reads them (bytes that are not UTF-8 become U+FFFD, lone surrogate escapes kept and written back as `\udXXX`, numbers `JSON.parse` reads as `Infinity`, signed rows with either checked as Node's signer checks them), no `HOME` (the password file's home, as Node's `os.homedir()`, with no error log; an empty `HOME` reads `.code-forge` in the working folder) and a terminal on stderr (since B879 a served run writes no hint and no `hints.json`). | A line with a block id outside printable ASCII among two or more listed (not closed, not stopped) blocks, which Node must sort with ICU (since B576 one listed block or such ids on closed and stopped blocks only are answered in Go), hands that line and the rest of standard input to Node's helper (`native-status-line`). A hint state with a time only `Date.parse` reads hands the command over, as for every routed verb. |
| `autopilot status`, `autopilot stop`, `autopilot start`, `autopilot round`, `autopilot level`, `autopilot binnacle`, `autopilot log`, `autopilot ask`, `autopilot approve` | `autopilot status --run <id>` (text and `--json`, spend per category, paused categories, the one signed `autopilot.expire` row when the window is over) and `autopilot stop --run <id>` (the signed `autopilot.stop` row and the record update), with or without a link: a grant with no link writes and refreshes the binnacle files as Node does (B478). `autopilot start --run <id> --yes`, with no terminal (refused, exit 2, as in Node), and at a terminal without `--yes` (the same yes/no prompt; anything but yes cancels) (B478): every input check, the signed `autopilot.grant` row and the grant record. `autopilot binnacle` and `autopilot log` (B478). `autopilot round` (the signed `autopilot.extra_round` row) and `autopilot level` (the recorded lane, the level rule and the signed `autopilot.level` row) with Node's checks and refusal texts (B478). Like Node, once a command has read the run's signer key (a signed write, or the decision check of `round` and `level`), every stdout and stderr line and every binnacle field masks the key as `[REDACTED]`; before that point nothing is masked, as in Node (B478). `autopilot --help`, `autopilot <sub> --help`, `-h`, usage errors, unknown flags and the `approve --yes` refusal for every subcommand (B461). A run with active approvals that are not due yet (B484). `autopilot ask` up to the delegate session: every usage, option and subject check, an unknown scope, and every grant refusal (`no-grant`, `run-ended`, `stopped`, `expired` with its one signed `autopilot.expire` row, `denied`, `not-allowed`, `paused`) in text and `--json`, exit 1, as in Node (B484). `autopilot approve` up to the owner's prompt: every input check, fixed keys, an ended run, an active approval on an overlapping key, and the no-terminal refusal (exit 2) (B484). A due approval whose check needs no `.code-forge.yml` write and no run reload: a step whose signed row is still pending, a key with a prototype segment, a config that is missing or unreadable, a value changed by hand (the signed `autopilot.restore_skipped` row) and an ended run whose file already holds the old value (the signed `autopilot.restore` row), with Node's lines, approvals lock and record update (B490). `autopilot approve` at a terminal up to the change: the same yes/no prompt, wrapped as clack wraps it, the cancel text (exit 1), a failed prompt (exit 1), `--until` checked again after the answer, and the refusals for no config, an unreadable config and a key that already holds the value (B490). A due approval of an ended run whose `.code-forge.yml` needs the old value back is written in Go with the `yaml` package's exact bytes (comments, blank lines, quoted text, flow and block lists, document markers, CRLF, no final newline), through a temp file and rename that keep the file's mode; a parent that is not a mapping and a write that fails are the same WARN lines as Node's (B494). `autopilot ask` when the grant lets the question through: the delegate model session (the same prompt, lens, schema and CLI arguments, the budget gate, the signed `session` and `autopilot.decision` rows), an answer acted on, a session that fails, times out, is refused by `budget.usd` or answers outside the schema or the options, in text and `--json`, exit 0 or 3, as in Node (B536). `autopilot approve` after the owner's yes: the `.code-forge.yml` change with the `yaml` package's exact bytes, the run reload past the grant's limit guard, the signed `autopilot.approve` row and the stored approval, and the refusal for a key under a value that is not a mapping (exit 2); a due approval of an active run is written back and the run reloaded in Go too (B536). Since B922 `autopilot ask --speed` takes the option named by `--fastest` (B983: never the option order; without it, or with one that is not an option, exit 2) at once under a grant that lets the scope through: no delegate session, one signed `autopilot.decision` row with `speed: true`, shown in the binnacle as a speed choice. | an `ask` delegate session Go does not run like Node (`autopilot-ask`: a run with no config snapshot, a context file that is not UTF-8, a grant whose scopes or level are not text, a session the Go spawner does not serve), `waive` (human-only grant use and issue tracking), an `approve` change Go cannot write without touching other lines (`autopilot-approve-yaml-shape`: since B781 a config shape no longer returns it; see below) or an edited config Go does not load or check like Node, such as one Node calls invalid, `!!` tags, secret-shaped values or sandbox directories (`autopilot-approve-reload-shape`; B787: when `.code-forge.yml` is already invalid the refusal before the prompt reads `fix .code-forge.yml first: it <why>; nothing was changed; run code-forge validate`, exit 1, and `!!` in a comment or quoted string is text, not a tag; the same for a due approval of an active run: `autopilot-restore-reload-shape`), an approve prompt with text that is not printable ASCII, such as a surrogate pair escape (`autopilot-approve-value`; a `--value` with a lone `\uD800`-`\uDFFF` escape runs in Go since B732: written to `.code-forge.yml` as the `yaml` package writes it, reloaded, signed and restored at until like Node), a config that changed while the owner was asked (`autopilot-approve-changed`: Node asks again), a config Go reads differently from Node, such as a BOM, bytes that are not UTF-8 or a number that is not finite (`autopilot-approve-config`, `autopilot-restore-config`), a due approval whose file needs the old value written back in a YAML shape Go does not write byte for byte (`autopilot-restore-write`: tabs, anchors, block scalars, a second document, long text the `yaml` package folds, and a second due approval read after a Go write), stdin at a terminal with stdout not (`autopilot-prompt`), and an approval or grant shape Go does not expect; a `round` or `level` whose block name, file path, plan table, lane answer or decision row Go could read differently from Node (for example a block named `constructor`, a path with `./` or `//`, a non-ASCII table header or lane answer, an object decision); a run record Go cannot read, a ledger or spend row Go cannot read, and no `HOME`. Go writes nothing before it hands over. |
| `autopilot status`, `autopilot stop`, `autopilot start`, `autopilot extend`, `autopilot round`, `autopilot level`, `autopilot binnacle`, `autopilot log`, `autopilot ask`, `autopilot approve`, `autopilot digest`, `autopilot ratify`, `autopilot revert`, `autopilot found` | `autopilot status --run <id>` (text and `--json`, spend per category, paused categories, the one signed `autopilot.expire` row when the window is over) and `autopilot stop --run <id>` (the signed `autopilot.stop` row and the record update), with or without a link: a grant with no link writes and refreshes the binnacle files as Node does (B478). `autopilot start --run <id> --yes`, with no terminal (refused, exit 2, as in Node), and at a terminal without `--yes` (the same yes/no prompt; anything but yes cancels) (B478): every input check, the signed `autopilot.grant` row and the grant record. `autopilot binnacle` and `autopilot log` (B478). `autopilot round` (the signed `autopilot.extra_round` row) and `autopilot level` (the recorded lane, the level rule and the signed `autopilot.level` row) with Node's checks and refusal texts (B478). Like Node, once a command has read the run's signer key (a signed write, or the decision check of `round` and `level`), every stdout and stderr line and every binnacle field masks the key as `[REDACTED]`; before that point nothing is masked, as in Node (B478). `autopilot --help`, `autopilot <sub> --help`, `-h`, usage errors, unknown flags and the `approve --yes` refusal for every subcommand (B461). A run with active approvals that are not due yet (B484). `autopilot ask` up to the delegate session: every usage, option and subject check, an unknown scope, and every grant refusal (`no-grant`, `run-ended`, `stopped`, `expired` with its one signed `autopilot.expire` row, `denied`, `not-allowed`, `paused`) in text and `--json`, exit 1, as in Node (B484). `autopilot approve` up to the owner's prompt: every input check, fixed keys, an ended run, an active approval on an overlapping key, and the no-terminal refusal (exit 2) (B484). A due approval whose check needs no `.code-forge.yml` write and no run reload: a step whose signed row is still pending, a key with a prototype segment, a config that is missing or unreadable, a value changed by hand (the signed `autopilot.restore_skipped` row) and an ended run whose file already holds the old value (the signed `autopilot.restore` row), with Node's lines, approvals lock and record update (B490). `autopilot approve` at a terminal up to the change: the same yes/no prompt, wrapped as clack wraps it, the cancel text (exit 1), a failed prompt (exit 1), `--until` checked again after the answer, and the refusals for no config, an unreadable config and a key that already holds the value (B490). A due approval of an ended run whose `.code-forge.yml` needs the old value back is written in Go with the `yaml` package's exact bytes (comments, blank lines, quoted text, flow and block lists, document markers, CRLF, no final newline), through a temp file and rename that keep the file's mode; a parent that is not a mapping and a write that fails are the same WARN lines as Node's (B494). `autopilot ask` when the grant lets the question through: the delegate model session (the same prompt, lens, schema and CLI arguments, the budget gate, the signed `session` and `autopilot.decision` rows), an answer acted on, a session that fails, times out, is refused by `budget.usd` or answers outside the schema or the options, in text and `--json`, exit 0 or 3, as in Node (B536). `autopilot approve` after the owner's yes: the `.code-forge.yml` change with the `yaml` package's exact bytes, the run reload past the grant's limit guard, the signed `autopilot.approve` row and the stored approval, and the refusal for a key under a value that is not a mapping (exit 2); a due approval of an active run is written back and the run reloaded in Go too (B536). `autopilot start --until-done [--deadline <time>] [--blocks <id,…>]` and `autopilot extend --run <id> --until|--deadline <time> [--yes]`, Go only (no Node parity): an until-done grant ends when every planned block is closed (`--blocks`, else the run record's blocks; `closed` or `awaiting_human_check`), or at its deadline; the expiry check in every autopilot command and in the worker writes one signed `autopilot.expire` row with `reason: done` and the planned blocks; `extend` writes one signed `autopilot.extend` row and refuses an earlier time, an absent, stopped, expired or done grant and `--until` on an until-done grant with no deadline; status and the binnacle show the end condition (B634). `autopilot digest --run <id> [--json]`, `autopilot ratify <row-id> --run <id> [--json]` and `autopilot revert <row-id> --run <id> [--json]`, Go only (no Node parity): the digest of deferred human checks, substitute reviews, autopilot and counted agent waivers, active temporary config changes, extends and until-done ends, with each row's ratify and revert commands; ratify and revert ask the owner at a terminal (no `--yes`), are refused under an active grant, and write one signed `autopilot.ratify` or `autopilot.revert` row; revert puts a deferred block back to `awaiting_human_check`, writes a `review.unwaived` row for a waiver, makes a substitute approval stop counting at close (and `review-file --fresh` re-run it), and restores an approval's old value now (B635). `autopilot found --run <id> (--source <src> --title <text> --evidence <text> | --report <file> | --list) [--from <block>] [--json]`, Go only (no Node parity): a problem found during the run becomes a queued block of the same run (the next free id, a brief and an acceptance file under the run folder, a signed `autopilot.found` row, and a place in the until-done grant's planned blocks); a repeat with the same fingerprint is counted once; scope, security or secrets, delete and publish findings, and those past `autopilot.max_found_blocks` (default 10), wait for the owner; the binnacle lists found → block → state (B800). Since B921 `autopilot found` puts a finding in the backlog (state `backlog`, next release; no block; each backlog finding, never a queued or owner one, is one line in the workspace's `.code-forge/next-release.md` plan file, once per fingerprint, B984) unless it is `--severity customer-breaking` (or labelled so on a `FOUND` line); only those join the run. Since B922 `autopilot ask --speed` takes the option named by `--fastest` (B983: never the option order; without it, or with one that is not an option, exit 2) at once under a grant that lets the scope through: no delegate session, one signed `autopilot.decision` row with `speed: true`, shown in the binnacle as a speed choice. | an `ask` delegate session Go does not run like Node (`autopilot-ask`: a run with no config snapshot, a context file that is not UTF-8, a grant whose scopes or level are not text, a session the Go spawner does not serve), `waive` (human-only grant use and issue tracking), an `approve` change Go cannot write without touching other lines (`autopilot-approve-yaml-shape`: since B781 a config shape no longer returns it; see below) or an edited config Go does not load or check like Node, such as one Node calls invalid, `!!` tags, secret-shaped values or sandbox directories (`autopilot-approve-reload-shape`; B787: when `.code-forge.yml` is already invalid the refusal before the prompt reads `fix .code-forge.yml first: it <why>; nothing was changed; run code-forge validate`, exit 1, and `!!` in a comment or quoted string is text, not a tag; the same for a due approval of an active run: `autopilot-restore-reload-shape`), an approve prompt with text that is not printable ASCII, such as a surrogate pair escape (`autopilot-approve-value`; a `--value` with a lone `\uD800`-`\uDFFF` escape runs in Go since B732: written to `.code-forge.yml` as the `yaml` package writes it, reloaded, signed and restored at until like Node), a config that changed while the owner was asked (`autopilot-approve-changed`: Node asks again), a config Go reads differently from Node, such as a BOM, bytes that are not UTF-8 or a number that is not finite (`autopilot-approve-config`, `autopilot-restore-config`), a due approval whose file needs the old value written back in a YAML shape Go does not write byte for byte (`autopilot-restore-write`: tabs, anchors, block scalars, a second document, long text the `yaml` package folds, and a second due approval read after a Go write), stdin at a terminal with stdout not (`autopilot-prompt`), and an approval or grant shape Go does not expect; a `round` or `level` whose block name, file path, plan table, lane answer or decision row Go could read differently from Node (for example a block named `constructor`, a path with `./` or `//`, a non-ASCII table header or lane answer, an object decision); a run record Go cannot read, a ledger or spend row Go cannot read, and no `HOME`. Go writes nothing before it hands over. |
| `autopilot step` | Every form, with no hand-over (B950): `--run <id> --step <land\|gate\|coder\|ci-wait> --ms <n> [--block <id>] [--json]` records the step's wall time in the project's history (`~/.code-forge/stepbudget/`, package `native/stepbudget`) and judges it against its budget (median of the earlier samples plus `autopilot.step_budgets.margin` once `min_samples` exist, or fixed minutes). `block land` and `gates run --run --block` record their own time the same way. Over budget: a `WARN step budget:` line, a signed `step.over_budget` row (binnacle log and Incidents) and, under an active grant, an `autopilot found` finding with source `speed` (fingerprint per step). Usage errors exit 2. | Nothing. |
| `autopilot found` (automatic) | B821: while an autopilot grant is active on the run, four events record a finding with no command: a red gate of a block (`gates run`; source `gate`, the fingerprint is the gate and its `--- FAIL:` test names, else the gate and the block), a land that stops with exit 1 (source `land`, its last stderr text; a hand-over or a usage error is not one), a refused command whose args name `--run` (a hand-over, not of an `autopilot` verb, which writes nothing before handing over; source `handover`, fingerprint command + reason; the refusal line is unchanged) and every `FOUND` line of the coder report of `block close` (and `block land`, which closes through it; source `coder`). Each is deduped by fingerprint (`seen` goes up); none fails or changes the exit code of its command. |
| `autopilot found` acceptance | B822: a queued finding's acceptance file lists the red test its evidence names (each distinct `--- FAIL: TestX` line or findings.jsonl `"test": "TestX"`, in order) as the clause's `tests`, and the brief names it; with none it starts with a `# needs-test` comment and holds `tests: [needs-test]`, which the coder replaces before `block open`. |
| `setup` | Every form when the binary runs (B463): the OK line, a version mismatch, `--help` and usage errors. | Nothing. When the binary is missing, not executable, unsupported, or exits other than 0, 1 or 2, the shell entry itself prints the install fix and exits 69; no Node runs (B569). |

With `land.require_ci: github`, native `block close` can satisfy a missing local
test gate by reading completed all-success GitHub CI for the clean worktree's
exact HEAD, requiring green macOS shard jobs or signed local proof for that SHA
and recording a signed CI receipt. In a `ci-*` push run that is green, or red only
by jobs that proof covers (B1416), it also accepts the `reuse` job that `ci.yml`
skips there by design (B1407). The proof also covers a push run that is still going
only because macOS jobs wait for a machine (B1418); see
[close checks](close-ownership.md).

The Go engine skips the test gate for proven text-only `gates run --changed` changes.
`gates run --run R --block B --changed` always stays in Go: it selects the block's tests,
the tests that import a changed file, and for a native change `test/compat/go.test.mjs` and
every test that builds or runs the native binary (reason `go_only` or `import_graph`). A
change under `test/fixtures/**`, `schema/**`, `scripts/compat-golden.mjs` or `src/config/**`
also selects `test/compat/config-golden.test.mjs` (B409). A test command without
`{test_files}` gets the selection appended. It never
runs the full Node suite and never hands over; an empty selection skips the test gate. The
merge gates of `block land --merge` and of a batch land use the same selection (B404).
A Go block gate uses the named selection described below (B1009). Land merge gates
for a Go project whose test gate is `go test ./...` test its changed packages and the
packages that import them (`Deps`, `TestImports`, `XTestImports` from `go list -json ./...`;
a `go list` failure fails the gate) instead (`reason: go_packages`, `gate.done` fields
`packages` and `importer_packages`, B723b); a batch land then runs one full
`go test ./...` merge gate at the end (B667, `gates.go_changed_packages`).
`gates run --run R --block B --full` is the only local full suite.
Its merge gate can also reuse a green full run for the exact merged tree.
The reuse stamp keeps a Node slot, which is always `none` since B690d: Go runs
every gate and starts no `node --version` (B585 asked it once per process and
wrote no stamp without a node). A full run stamped before B690d holds a Node
version, so it is not reused; the next green full run is.
See [how it works](how-it-works.md) for the scope rules and reuse checks.

When Go is not sure it gives the same answer as Node, it refuses the case
(B690a): one `is not supported in this case yet (<reason>)` line, exit 1,
nothing written. Before B690a such a case went to Node with the original
arguments. Go additionally runs private helpers and the optional background
daemon.

### See what is available

Run the full doctor in your project:

```sh
code-forge doctor --json
```

Read these rows in the JSON `rows` list:

| Row id | Meaning |
|---|---|
| `native` | `OK` gives the binary path and version. `INFO` with `not found` means the binary is absent or cannot run (B760: no Node fallback, and `CODE_FORGE_NATIVE=0` no longer disables it). |
| `ref-guard` | Shown once `block open` made a coder worktree in the repository (B797). `OK` with `on: hook <path>; N coder worktree(s) guarded`. Since B809 a foreign `reference-transaction` hook is kept as `<hook>.code-forge-chained` and runs after the guard with the same arguments and stdin (the hook fails when either fails; `OK` adds `runs <hook>.code-forge-chained after the guard`), and a `core.hooksPath` inside a work tree (husky) is never written: each coder worktree gets its own hooks folder (`<worktree git dir>/code-forge-hooks`, set with `extensions.worktreeConfig` and `git config --worktree core.hooksPath`) that runs the guard, then the work tree's `reference-transaction` hook, and forwards the other hooks it holds (`OK` with `on: per-worktree hooks (...)`). `WARN` with `off:` and the reason: another tool rewrote the hook after the guard went on (the next `block open` keeps that hook and chains it, or refuses when a kept `<hook>.code-forge-chained` is already there, so neither hook is lost), the worktree config cannot be set, or the hook file is missing (the next `block open` puts it back). No row when no coder worktree was ever opened. Shown with or without `.code-forge.yml` (since B808 the no-config run has it too, right before `native_daemon`). |
| `state-ignored` | `.code-forge/ ignored by git`, in a git work tree only, full run only (B828). `OK` with `yes`. `FAIL` with `no; git would see the proof export (copies of .env) and the run files; fix: add the line .code-forge/ to <repo>/.gitignore (code-forge upgrade or init adds it)` when a file under `.code-forge/export/` would not be ignored, or with the tracked-files line and `git rm -r --cached .code-forge && git commit` when git already tracks files under `.code-forge/` (doctor never runs it). The row asks git twice: `check-ignore`, then one `ls-files --full-name` with a `:(top)` pathspec from the doctor's folder, with no separate `rev-parse --show-toplevel` (B898). |
| `native_daemon` | `live` means the daemon answered for the active worker. `off` means no live worker, no usable config, or `native.daemon: false` in it. `fallback` means it is enabled but no compatible daemon answered. Since B760 `CODE_FORGE_NATIVE=0` no longer turns it off. |

The text form, `code-forge doctor`, labels these rows `native binary` and
`native daemon`. The quick doctor omits them. Other setup checks can fail
even when the native binary row is `OK`.

These rows check availability. They do not say that a public verb ran fully
in Go. The `native-status.mjs` helper reads data from the daemon on standard
input. It does not report which engine started a command. Since B503 the
daemon's `status` answer no longer starts that helper: Go writes the same
answer, including `status-unreadable` for a run record or ledger the old Node
code could not read and a `null` spend that overflows. Since B576 the daemon never starts
Node: a block id outside printable ASCII is ordered in Go when it is the one
listed block or sits on a closed or stopped block; with two or more listed
blocks, the daemon answers `status-unreadable` and the status command refuses
that case (B690a). Although help
lists `native-status`, it is a private helper with no public command handler; it runs in Go since B501.
Use `code-forge status` to check run progress.

### See hand-overs

Go records one row for each case it refuses as not supported yet (B690a;
before B690a, for each case it handed to Node). The rows keep the same fields
and reason codes, so `logs handovers` and doctor count them as before.
Each row has a UTC time, the command, a known subcommand, a reason and the version.
It does not save argument values, paths or IDs. Unknown subcommands are empty.
The file is `$HOME/.code-forge/native/handovers.jsonl`.
Go uses the current `HOME` setting. New folders use mode `0700`.
The file uses mode `0600`. It holds at most 5000 rows.
When it grows past this limit, Go keeps the newest 4000 rows.
Write errors are silent. They do not change the command result.

Show the counts, with the largest count first:

```sh
code-forge logs handovers
code-forge logs handovers --json --since 2026-11-01
```

`--since` accepts an ISO date or a date and time with a time zone.
JSON also shows the last time for each group.
This command runs in Go. It is not in the Node-only command set.
Set `CODE_FORGE_HANDOVER_LOG=0` to stop recording.

Reason codes are fixed names. For example, `unrouted` means Go has no route.
`close-auto-claim` and `enqueue-fresh` name cases that ran in Node before B690a and are refused now.
`land-step-handover:close` means the close step was refused.
Grants and end hooks supported by native close no longer cause a land hand-over.
Since B380, `block close` and `block ready` no longer hand over for review caps,
waivers, reopens, accepted hits, acks or an amended acceptance.
`close-gates-format` now means a review row or date Go cannot read exactly like Node.
Since B781, `block close` and `block ready` read the high-tier paths (`proof.tiers.high.paths`)
from the work tree's `.code-forge.yml` and from the one at the block's base with the schema check
only, so `keys` with an `env:` or `op://` reference, `review.routes` as a list of mappings,
`review.second_provider`, `review.second_levels` and comment lines no longer hand over
(`close-high-paths` now means only a base commit git cannot read). A config that does not load,
fails the schema, or holds what looks like a raw secret is a refusal (exit 1, nothing recorded) that
names the file side and the key path, such as `.code-forge.yml holds what looks like a raw secret at
keys.jev; remove it and store the key with code-forge keys set <name> (the config may hold only an
env: or op:// reference)`; for the base side it says to commit the fix on main and rebase the block.
`autopilot approve` (and the restore of its old value) writes a key path the byte-exact `yaml` model
does not serve, such as a list of mappings or a flow mapping on the path, with a line edit that
changes only that key's lines and keeps every comment, blank line and other key; the edit is checked
by reading the file back. A shape that edit cannot change safely (an anchor, alias or tag, a tab,
CRLF line ends, more than one document, a key path through a list) is refused before the prompt:
`<key> cannot be changed safely in .code-forge.yml (it holds <shape>); set <key> by hand and run
code-forge run reload, or rewrite that part of the file in plain block style and approve again;
nothing was changed`. An edited config the run could not use (a schema issue, a `code-forge validate`
error, what looks like a raw secret, a refused `coder.sandbox.add_dirs` entry or a YAML tag) is
refused before the prompt too (`with that change .code-forge.yml is invalid (N errors); nothing was
changed; run code-forge validate`, one `[rule] message` line per error) instead of handing over
(`autopilot-approve-reload-shape`); a `!!` inside a comment or a quoted string is not a tag, and a
non-empty `coder.sandbox.add_dirs` is checked in Go (validate rule 19). The secret scan of `validate`,
`run reload` and `autopilot approve` matches a key shape only where it does not start inside a word,
so `project.name: task-runner-ios` holds no secret.
Since B416, `block close` and `block ready` check the `code-forge-runs-access` transcript rule in Go,
for plain-text logs and Claude Code JSONL logs, with the same hits as Node: text a Bash command only
writes to a file does not count, a home-relative spelling in a command word or tool path does.
Go also decides the git, gh, rm and code-forge launcher rules (`npx`, `./bin/code-forge`, a bare
`forge` verb), `sh -c` wrappers, interpreter scripts and non-ASCII text, so a `coder-forge` path or
a `forge/r-…` branch name no longer hands over.
Since B466, Go also reads Codex `exec --json` logs and decides the `code-forge-reviews-write` rule
(writes into `.code-forge/reviews` or a `.code-forge/queue/*.done` file) with Node's hits.
Since B1168, Go recognizes human-readable Codex exec banners and scans only the `exec` command
records, including multiline shell commands. Prompt text, assistant prose and tool output do not
produce rule breaks; hits retain the first command line's original number. Claude JSONL and
unstructured plain-text scanning are unchanged. Prefer Codex `--json` for unambiguous boundaries.
Since B1171, `block close --transcript <file>` also recognizes Codex JSONL after the lane log's
leading `lane worktree: <path>` preamble and optional stdin banner. Executed `command_execution`
items are checked through `command`; `aggregated_output`, agent messages and reasoning are ignored,
even when they print a complete forbidden `exec` record or a sensitive path. Original physical
line numbers are retained. Save pure `codex exec --json` stdout separately as `<lane>.jsonl` so
unrecognized diagnostics cannot force a fallback to plain-text scanning. Human-readable logs retain
the B1168/B1170 rules and cannot reliably distinguish printed command records from executed ones.
Since B1400, a Claude Code log may also hold `data-flow-records` lines in their exact metadata
shape. Any other shape sends the whole log to the plain-text scan.
Since B1173, JSONL and text command records share the conservative heredoc path parser, including
Codex's mixed-quote multiline rendering; literal file-write bodies are skipped while shell
substitutions, input paths and subsequent reads remain checked. A code-forge invocation carrying
`--help` or `-h`, or using `help <command>`, matches no coder-only command-prefix rule; a separate
invocation in the same script is checked independently. Repeated started/completed commands for
one item id are checked once at their first command-bearing line (conflicting commands still
get checked). Reads of `~/.code-forge/keys` and its contents are sensitive even without a `.key` suffix.
Since B1178, decoded `zsh -lc` Python heredocs distinguish literal source/prose,
membership-test needles and `.replace(...)` arguments (including escaped quotes
around `.env`) from complete path operands. Python `open`/`Path` operands, dynamic
expressions, shell substitutions and reads outside the heredoc remain checked.
Unfinished heredocs retain the full path scan.
Since B628, a log that is only the final result object of `claude -p --output-format json` (every
non-empty line a JSON object with `type` `result` and a text `result`) is read as a Claude result
log in Go and Node: it holds no tool calls, so nothing in it counts as a command run, and a flag the
coder only quotes in its answer (such as `--no-require-reviews`) is no `rule_break`. A file that mixes
a result object with any other line stays a plain-text log.
Since B1296, repeated keys in transcript items and tool inputs are accepted in Go:
rendering keeps the first key position and last value, while earlier values are
appended to the rule scan so commands and paths cannot hide behind duplicate keys.
Codex `web_search` items with a repeated `id` no longer cause `close-transcript-format`.
`close-transcript-format` now names only invalid UTF-8, a lone surrogate escape, a number JavaScript
reads as infinite, and line separators JavaScript reads differently. An unreadable `--transcript`
file prints Node's error (for example `ENOENT: no such file or directory, open '<path>'`), exits 1
and writes nothing, in Go. Review dates in every ECMAScript date-time form (year or month only,
`±YYYYYY` years, `T24:00`, local time) are read like V8, and since B709 the plain legacy forms too
(`Jan 2 2020`, `2020/01/02 10:20`, `1/2/2020`, `2020-01-01 10:00`); only other legacy forms stay `close-gates-format`.
Go answers every `--help` spelling of `block close`, so `close-help` is never recorded; B464 removed it and 76 other reason codes no Go path returned.
B729 removed six more that no Go path returned (`close-human`, `close-external-review`, `tools-confirm`, `help-verbs`, `doctor-full-live-worker`, `init-doctor`); the `<verb>-autopilot-grant`, `<verb>-pending-approval` and `<verb>-end-hook` codes for `claim`, `stop`, `open`, `close` and `land` stay, because Go builds them from the verb and the run's state.
`land-merge-gate` is reserved for a full-suite gate configuration Go cannot run.
If Go itself fails with an internal error (a Go panic) on the main goroutine, it never
exits with the usage-error code 2 or prints a stack trace (B508). A command that writes no
state in Go (`setup`, `status`, `run status`, `queue` and `queue status`, `heal list`,
`heal show`, `decisions list`, `docs path`, `logs`, `logs summary`, `logs path`,
`logs handovers` and `ledger tail`) gets the B690a refusal with the reason `go-panic`
(exit 1) and a `go-panic` row. Any other command may already have changed state: Go prints one line that names the command and the code site, never the panic
text or an argument, says `it was not run again because it may have changed state` (B690a fix1),
writes a `go-panic-stopped` row and exits 1. Check `code-forge status`
before you retry. A panic in a goroutine a command starts (for example the gates that
`block land` runs next to its review wait) gets the same answer, rows and exit codes (B509).
Since B649, Go never hands a command to Node while a run it names (`--run <id>`, `--run=<id>`,
or for `review-file` with no `--run` the run of a registered worker) holds a live until-done
autopilot grant (`until: null`, from `autopilot start --until-done`): Node reads `until: null`
as a date it cannot parse, so it would treat the grant wrongly. Go prints one line that names
the command, the run and the grant, writes an `until-done-grant` row, runs nothing and exits 1.
The line says `this case is not supported yet, and an until-done grant is never passed on, so
nothing was run (until-done-grant)` (B690a fix1).
Since B690a no case goes to Node at all; a case under such a grant keeps this grant line,
every other case gets the B690a refusal.
Run the command again after the grant ends (`code-forge autopilot status --run <id>`), or stop
the grant first. A timed grant, a stopped or ended grant, and a command that names no run hand
over as before. The gate check also counts an autopilot waiver or acceptance under an until-done
grant as inside the grant's window, and uses the end from a signed `autopilot.extend` row.
The full code list is the `handoverReasons` table in
[`handover_reasons.go`](../native/cmd/code-forge-native/handover_reasons.go).

## Platforms with a binary

Release builds supply these four targets. Since B606 each target's binary is
its own npm package, an optional dependency of `@codedology/code-forge` at the
same exact version. npm installs only the package whose `os` and `cpu` match
your machine, so the main package carries no binary and stays under 5 MB.

| System | Processor | npm package |
|---|---|---|
| macOS | Apple silicon | `@codedology/code-forge-darwin-arm64` |
| macOS | Intel 64-bit | `@codedology/code-forge-darwin-x64` |
| Linux | x86 64-bit | `@codedology/code-forge-linux-x64` |
| Linux | ARM 64-bit | `@codedology/code-forge-linux-arm64` |

Each platform package holds `bin/code-forge-native`, a README and the
license; it has no install script. `bin/code-forge`, `scripts/install.sh`,
`code-forge setup` and the Go binary look for the binary in this order, with
`<pkg>` the installed main package:

1. `<pkg>/node_modules/@codedology/code-forge-<target>/bin/code-forge-native`
   (npm nested it under the main package).
2. `<pkg>/../code-forge-<target>/bin/code-forge-native` (npm hoisted it
   beside the main package, as in a global install).
3. `<pkg>/native/bin/<target>/code-forge-native` (a local dev build).

A source checkout (it has `native/go.mod`) uses step 3 only, so a published
binary that `npm ci` put in `node_modules` never hides your own build. When no
step finds a file, the message names the first path it tried.

If the shell entry finds no binary for your platform and architecture, or
the file is missing or lacks execute permission, it stops with exit 69 and
prints the fix (B569). It does not start Node. `scripts/install.sh` in the
package checks and repairs the binary (see below).

## Check the binary: `code-forge setup`

npm runs no install script. After `npm install -g @codedology/code-forge`,
run `code-forge setup` yourself. It checks the binary for this system and
processor. It works offline; it downloads nothing.

1. It finds the binary for `<platform>-<arch>` in the order above (B606).
2. It checks that the file exists. If the file lost its execute permission,
   setup restores mode 755.
3. It compares the binary's version with the package version.

On success it prints one line, `code-forge setup: OK Go binary <platform>-<arch> v<version> (<path>)`,
and exits 0. On a failure it prints the problem and one `fix:` line, then exits 1.
For an npm install the fix is `npm install -g @codedology/code-forge@<version>`.
In a source checkout it is `sh scripts/cf-release.sh build-native --host` (Go, no Node; B760).
`--help` and `-h` print the usage; any other argument is a usage error (exit 2).

The Go binary serves `setup` when it runs (B463). When the binary is
missing, lacks execute permission, has no build for this platform and arch, or
exits with a code other than 0, 1 or 2 (for example a crash), the shell entry
prints the install fix itself and exits 69; it runs no Node (B569).

### Repair the binary: `scripts/install.sh`

When `code-forge` itself stops with exit 69, run the install script that ships
in the package. It needs no Node, no network and no sudo, and changes nothing
but the binary's execute bit. It finds the binary in the same order as the
entry (B606):

```sh
sh "$(npm root -g)/@codedology/code-forge/scripts/install.sh"
```

It maps `uname -s` and `uname -m` like the entry, checks that the binary
exists, restores a lost execute bit (`chmod +x`), runs `<binary> --version` and
`<binary> internal version`, and compares the binary's version with
`package.json`. On success it prints this line (shown here in quotes)
`"code-forge install: OK Go binary <platform>-<arch> v<version> (<path>)"` and
exits 0. On a problem it prints the problem and one `fix:` line
(`npm i -g @codedology/code-forge@<version>`, or
`sh scripts/cf-release.sh build-native --host` in a source checkout) and exits 1.
`--help` and `-h` print the usage; any other argument exits 2. npm runs no
install script (B463), so run it after an install or to repair one (B569).

## Switches

### Turn off the daemon

In `.code-forge.yml`, set:

```yaml
native:
  daemon: false
```

The daemon is enabled by default. This setting disables only the daemon.
The Go entry and other native helpers can still run. Workers read this setting
at startup. Clients use the run's current config snapshot, which is the stored
copy of its settings. Block waits then run in Go without the daemon: Go reads the queue and ledger files and refuses (B690a) only the cases listed above. Status in Go does not use the daemon. `block land` joins the reviews in its own process, the same join as `review-file --wait-block`, so it never needs the daemon; before B789 it stopped with `not supported in this case yet (land-config-daemon)` (B789).

### No Node version

Since B690a Go never starts Node for a command, so `CODE_FORGE_NODE` no longer
picks a hand-over Node. Since B690d Go no longer asks any Node for its version
either: the `node` field of error-log rows, the gate reuse stamp and the
`logs report` Node line say `none`, and the binary has no Node version built in.
`CODE_FORGE_NODE` still names the Node that `proof` uses for a `node --test`
red-green check and that the status helper's Unicode-order case runs.

## A stale binary in a code-forge worktree

This matters only when you work on code-forge itself. Each block worktree of
the code-forge repo has its own `native/bin/<os>-<arch>/code-forge-native`,
which the worktree's `./bin/code-forge` runs. A tree counts as the code-forge repo when it has
`native/go.mod` and `scripts/cf-release.sh` (B760; `scripts/build-native.mjs` before). Two commands keep it current:

- `block rebase` rebuilds it when the rebase brought in a change to
  `native/**` (or, in an older tree, `scripts/build-native.mjs`).
- `gates run --run <run> --block <id>` rebuilds it before any gate when it is
  missing or older than `native/go.mod` or a non-test `native/**/*.go` file.
  The gate JSON then shows `native_rebuilt: true`.

Both build in Go, with no Node needed (B575). They do what
`sh scripts/cf-release.sh build-native --host` does: check `go version`, read the
version from `package.json`, run `go build -trimpath` with the same ldflags and
`CGO_ENABLED=0`, `GOOS`, `GOARCH`, `GOTOOLCHAIN=local` and `GOPROXY=off`, write
`<binary>.<pid>.tmp`, set mode 755 and rename it into place. Since B690d no Node
version is stamped into the binary and no `node --version` runs.
A failed build stops the command with exit 1 and a line naming
`native-rebuild-failed`, the `sh scripts/cf-release.sh build-native --host` command and the
`build-native:` message. Other
projects have no `native/` folder, so nothing is built for them (B408).

## Run lock

The run lock (`<run>.lock` next to the run record, shared with Node, 5 s wait)
guards only a short read-modify-write of the run record, under a second (B426).
A Go verb that does long work (git, tests, builds) reads the record first, does
the work with no run lock, then commits only the blocks it owns in one short
write. So a batch land in its merge gate, a `block rebase` or a
`gates run --auto-rebase` never blocks a verb on another block of the run.

- Two long verbs on the same block cannot overlap: each holds that block's own
  lock (`<run>.block-<hex id>.lock`, same wait and stale-owner rules as the run
  lock). The second one waits up to 5 s, then stops with `block-busy`.
- If another verb changed the block while the verb worked, its commit saves
  nothing for that block and stops with `block-changed`, naming the block. Run
  the verb again.
- Batch land: the rebases, each block's gates and the merge gate run without
  the run lock; each new base, the final "mark landed" and any restore is one
  short commit of the batch's blocks.

## Heal queue

Some failures pass by themselves: a run lock that another command holds for a
moment, a ledger lock, a git `index.lock`, or a network error from git. Before
B429 these stopped the work until a person ran the command again. Now the
command adds the problem to a queue and still fails, so a script sees the same
exit code as before. The last stderr line names the item:

```text
gates run: run r-1 is locked (…/runs/r-1.lock); remove it if no forge verb is running
heal: queued h20261111t080000-1a2b3c
```

Three commands queue a problem: `gates run --run R --block B`,
`block rebase <id> --run R` and `block land <id>… --run R` (one block or a
batch). They queue only when they name a run, and only for these texts: a lock
(`is locked (`, `lock timeout`, `index.lock`, `cannot lock ref`) or a
transient git error (`could not resolve host`, `connection reset`,
`the remote end hung up`, `early EOF`). Any other failure is not queued. A
stale base is not queued either: `gates run` keeps its one-line refusal, and
`--auto-rebase` fixes it.

The queue of a run is one file, `~/.code-forge/heal/<run>.jsonl`. Each line is
a full copy of one item, and the last line of an item wins. An item keeps its
`id`, `run`, `block`, `kind` (`lock`, `gate`, `land`; `ci` and `worker` are
reserved), the exact `argv` to run again, the `cwd`, the failure `detail`,
`tries`, `status` (`open`, `retrying`, `healed`, `needs_coder`) and its times.

```sh
code-forge heal list [--run R] [--json]      # all items, or one run's
code-forge heal show <id> [--run R] [--json] # one item with its failure text
code-forge heal run --run R                  # retry until every item ends
code-forge heal run --run R --once           # one pass over the items that are due
code-forge heal run --run R --watch          # keep going (every 15 s) until stopped
```

`heal run` takes the items one by one and runs the stored argv again as a
child of the same binary, in the stored `cwd`. Exit 0 marks the item
`healed`. A failure waits 15 s, then 60 s, then 240 s before the next try.
After `--max-tries` tries (3 by default), or at once when the new failure is
not a retryable one, the item becomes `needs_coder`. `heal run` exits 1 when an
item needed a coder in that call. A retry never queues a new item: the child
updates its own.

For a `lock` item, `heal run` first removes the named lock when its owner is
proven dead: a lock file whose JSON `pid` no longer runs (or runs with another
start time), or a lock directory whose `owner.json` says so, such as the run
and block lock directories with the owner file B423/B426 write. A live owner's
lock stays. A lock without an owner pid (a Node holder) is never removed by
`heal run`; the retry just tries again. Only paths under `~/.code-forge` are
touched.

Only one `heal run` works on a run at a time. A second one stops at once with
`heal run: busy: another heal run (pid N) is healing run R; this one stops`
and exit 1.

## Gate children start at nice 10

Background hook audits and detached deferred hook reviews also start at nice
at least 10, without Darwin's background I/O policy: under heavy load that
policy could stall startup inside `setpriority`, before the review's timeout
clock started, or delay the git I/O that the push gate waits for (B1286, B1295).

Every gate child that the Go engine starts (the full test suite above all)
runs at nice 10, or at the engine's own nice when that is higher, so a gate
cannot starve the rest of the machine. The engine starts the child through a
short copy of itself that sets its own nice and then runs the gate program,
so the gate's first instruction already runs at nice 10 and every process it
forks inherits that value. The gate keeps its argv, its environment and the
same spawn errors (for example `gate terminated: spawn <path> ENOENT`). The
engine used to lower the child after it started; on macOS that change could
be lost while the child was still starting, and the gate then ran at nice 0
(B420).

That short copy also gives the gate the default action for every signal the
engine itself ignores, as Node's spawn does. A `gates run` started under
`nohup` (SIGHUP ignored) or as a background job of a script (SIGINT ignored)
used to pass that ignore on, so a gate killed by SIGHUP or SIGINT could exit
0 and pass; it now ends as `gate terminated: SIGHUP` (or `SIGINT`) as in Node
(B719). The same holds for SIGTSTP, SIGTTIN and SIGTTOU, which a job-control
shell's background job inherits as ignored, and the copy also unblocks every
signal before the gate starts, so a gate never inherits the engine's
blocked-signal mask; Node's spawn (libuv) does both in its child (B721).

## Maintainer test runner

`cf-gotest` is this repository's test gate, not a shipped code-forge command.
It adds `-trimpath` to `GOFLAGS` so worktrees can reuse the Go build cache (B952).
It passes `-p 2` to `go test` by default; `--p N` sets a positive whole number instead.
A bad flag exits 2 (B953).

File-only selections infer top-level `Test...` names from the selected `_test.go`
files and run each package separately with an anchored `-run` filter (B1026).
No `CODE_FORGE_TEST_RUN` setting is needed. A missing, malformed or helper-only
selection that leaves a package without test names exits 2 before starting any
child. Select its test files or supply `CODE_FORGE_TEST_RUN` explicitly; an explicit
filter remains authoritative. Source files alone never start an unfiltered package.
For example: `go -C native run ./cmd/cf-gotest native/cmd/cf-gotest/main_b1026_test.go`.

When the 1-minute load average exceeds the core count, and `GOMAXPROCS` is unset,
the Go child gets half the cores, with a minimum of one. The runner prints the cap.
It reads `/proc/loadavg` on Linux and `sysctl vm.loadavg` on macOS.
An existing `GOMAXPROCS` is kept.

`go -C native run ./cmd/cf-gotest --shards N --p N` builds one test binary and
splits its tests with `scripts/ci-shards.sh pick` (B807). The splitter uses
measured lane times; `TEST_LANE` defaults to `linux-go1.22` on every OS
(B1319). The macOS layout uses five jobs: two race halves, then plain tests
across all five, with other packages in shard 5 (B1320). See
[testing](testing.md) for refresh and the pinned race set.
`--p` limits how many
shards run at once. Each shard's output stays together, in shard order.
Any failed shard fails the command. Without files it shards `./cmd/code-forge-native`;
with files they must select one package. A package with no tests fails.
Without `--shards` or files the runner runs the full suite. Coders should follow
their named-test budget instead (see [the workflow](how-it-works.md)).

When a review wait sees a stale worker heartbeat, a failed start-time probe
retries once within the same probe deadline. If both probes fail while the PID
is live, the worker remains occupied; a confirmed identity mismatch or dead PID
still permits recovery (B1365).

The prompt test helper waits for each expected prompt before typing its key.
The strict worker-launch test waits for launch and reap, with a three-minute
stop bound. These are test helpers, not new CLI timeouts (B891).

## Gate temp files on a RAM disk (macOS)

Go tests make thousands of temp git directories under `$TMPDIR`. On macOS
`fseventsd` logs every one of those changes and can take a whole CPU. With
`gates.ram_tmp: auto` (opt-in) the Go engine gives every gate and test
command `TMPDIR=/Volumes/cf-tmp/<run>-<block>-*`, a fresh directory per
`gates run` (and per `block land` batch gate), removed after it.

- `/Volumes/cf-tmp` is reused when it is mounted. Otherwise the engine makes
  it once, with no sudo: `hdiutil attach -nomount ram://<MB*2048>` (pages
  are only taken as they are written) and `diskutil erasevolume APFS cf-tmp
  <device>`. `gates.ram_tmp_mb` sets the size in MB (default 2048, so
  `ram://4194304`; 64 to 65536). A volume already mounted keeps its size, so
  a new size takes effect after `hdiutil detach /Volumes/cf-tmp` or a restart
  (B941).
- The engine writes `.fseventsd/no_log` (no file-event log for the volume)
  and `.metadata_never_index` (Spotlight skips it) at the volume root.
- Any error prints one line, `warn: gates.ram_tmp: <reason>; the gates use
  the normal TMPDIR`, and the gates run on the normal `TMPDIR`. A RAM disk
  problem never fails a gate.
- A gate command's own `env.TMPDIR` wins. The RAM disk `TMPDIR` is not listed
  in `env_keys` and is not masked.
- `gates.ram_tmp: off` is the default (B940): measured on this repo's
  `worker`, `review` and `gates` tests (3 interleaved rounds each), the RAM
  disk was 1.2% slower in the sum of medians (141.08 s vs 139.36 s on the
  normal disk), short of the 10% gain a default-on needs. Other sessions kept the
  machine busy during that measurement. It did not measure fseventsd CPU or
  remount after writing `no_log`, so it does not prove a gain on a quiet machine.
  `off` (or
  `CODE_FORGE_RAM_TMP=off` in the environment) keeps the normal `TMPDIR`. On
  Linux and Windows `auto` does nothing.
- `code-forge doctor` shows a `ram_tmp` row: `on: /Volumes/cf-tmp mounted,
  .fseventsd/no_log present`, `on (auto): ... is made on the first gate`,
  `off (gates.ram_tmp: off)` or `fallback: hdiutil not found; ...`. The row
  never makes a disk.
- The volume stays mounted until you eject it (`hdiutil detach
  /Volumes/cf-tmp`) or restart the Mac (B924).
- `code-forge init` writes `gates.ram_tmp` into a new `.code-forge.yml` with
  the default value (`off`, B940), and a re-run keeps the value already there (B939).
  It writes `gates.ram_tmp_mb: 2048` after it the same way (B941).
  Then it writes `gates.coder_test_parallel: 2` (the coder test budget's `-p`,
  B923) the same way; `config fix` keeps a value already set.
- After `autonomy` init writes `land.require_main_ci: false` (B962), `land.after: []`,
  `land.local_checks` with `parallel: 2` and `commands: []` (B1278),
  `land.max_file_mb: 5` and `land.min_free_gb: 15` (B1193),
  `autopilot.step_budgets` with `margin: 0.5` and `min_samples: 5` (B950) and
  `release.max_blocks: 8` (B951); a value already set stays, and a section the
  config holds as something other than a map is left alone.

## Rebase runs in Go (B431)

`block rebase <id> --run <run>` (with only `--json`) of an open block with a
worktree and a recorded base branch runs in Go. Since B449 every form runs in
Go: `--help`, a closed or awaiting block, `--head` for a block without a
worktree or a closed candidate whose checkout already contains the target, `--accept-changed <file>… --reason <text>` (the owner confirms at
a terminal; refused while an autopilot grant is active) and
`--accept-landed`. Since B578 there is no Node child: active and due
autopilot approvals, odd run records and every `rebase_check` shape run in
Go. Since B1360, a closed candidate whose checkout was already rebased onto main can refresh
its recorded base with plain `block rebase` (optional `--head`), without an owner verb.
The target must be reachable from its recorded base branch and contained in the checkout.
This also proves every commit touching an owned file in the range is on main. An unlanded
target refuses with the old base unchanged and no row written.
A signed `block.rebase` row records `by: agent`, `reason: landed-on-main` and the overlapping
owned files; only those files need fresh reviews, and main's other changes stay outside the
block diff. Landed and stopped blocks refuse this path. Open blocks keep their existing paths.
Only a narrow state Go cannot read (an approval or grant date Go does not
parse, a block `worktree` that is not an object, unusual storage, an
unreadable review queue, run key, ledger or path) hands over with a named
`rebase-*` reason, decided before any write. The Go rebase, `block rebase --accept-landed`,
`review-file --rebase-check` and the batch land rebase share one rule: replay
first, refuse only a real conflict. Owned files main changed are named
`upstream_owned` in the signed row and queued for review again. A conflict
restores the old head and refuses `rebase-conflict` naming the files. A
`CHANGELOG.md` where both sides only added lines keeps both sides, main's
lines first; the replay runs with `-c merge.union.driver=false`, so a
`merge=union` attribute cannot bring back a line the block removed.
A merge on main is diffed against its first parent only (B589, issue #36):
a feature branch cut before main changed an owned file no longer names that
file in `upstream_owned`, and the open-block `--accept-changed` check uses
`git log -m --first-parent`, so it no longer refuses a false `owned-conflict`.

## Internal verbs

The native binary reserves the `internal` namespace for its helpers.
These include `version`, `verify-ledger`, `serve`, `state-golden` and
`block-rebase-landed`. They support version checks, ledger checks, the daemon,
compatibility tests and block updates. Users do not call them.
Keep using the public commands. The worker starts and stops the daemon for you.

## Native daemon

A daemon is a program that keeps running in the background.
When the optional native binary is installed and the daemon is enabled,
the review worker starts one Go daemon for its run.
It stops the daemon it started when the worker exits.
Another worker can share a daemon that is already running.
The worker waits for its new daemon to answer before it announces itself.
In Node the wait is up to 100 tries, 20 ms apart. The Go worker also stops
waiting after 2 seconds (B737), because under load the tries can take
much longer and `run start` gives the worker 15 seconds to announce.
A daemon that is not ready yet keeps starting, and the worker goes on
without it until it answers.

The private `native.sock` Unix socket carries requests between local programs.
The daemon serves block waits and Node status from cached ledger and queue data.
Status in Go reads the disk directly and does not use the daemon.
Cached data is a copy kept ready in memory. It avoids repeated reads in Node
clients. A missing, crashed or incompatible daemon causes clients to use Node
by themselves, with the same answers. Both text and JSON status output have
the same bytes on the daemon and Node paths.
A new daemon opens its socket first and then reads the whole ledger and
sweeps old review tickets (B749). A request that arrives during that first
read waits for it, so no answer comes from a partly read ledger. A first
read that fails still stops the daemon with its error.
Later sweeps reuse each run key they already read while the key file is
unchanged (same size, times, mode and file), and look at the queue only
for runs that still have review tickets (B755). A changed, removed or
newly opened key file is read again on the next sweep.

The full doctor shows `native daemon` as `live`, `off` or `fallback`.
Use the switches above to turn off all native code or just the daemon.
The daemon config setting takes effect for workers at startup;
clients use the run's current snapshot.

## Troubleshooting

| Problem | What to do |
|---|---|
| Not sure the binary works. | Run `code-forge setup`. It prints `OK`, or the problem and the `fix:` command to run. |
| `code-forge` stops with exit 69 (`the Go engine for <platform>-<arch> is missing` or `is not executable`). | Run `sh <package>/scripts/install.sh`: it restores mode 755 and checks the version. If it still fails, reinstall the npm package. For a source checkout, rebuild the host binary. |
| The binary is for the wrong platform or processor. | Install the package for this machine, or rebuild for this host. A platform or arch with no build stops with exit 69 (`no Go engine is built for <platform>-<arch>`). If a wrong binary was put at the matching path, it can fail to start; replace it with `sh <package>/scripts/install.sh`, or reinstall with `npm i -g @codedology/code-forge`. |
| `land` or `native-status` says `has no default export function` (exit 1). | Update code-forge. Since B879 `land` is a usage error (exit 2) that names `code-forge block land <id> --run <run>`, and `native-status` reads status records piped on standard input (exit 0); with an argument or nothing piped it prints its usage and `next: code-forge status` (exit 2). Use `code-forge status` to see run progress. |
| `facts`, `s2`, `author` or `review` says `failed (exit N)`, `timeout` or `unavailable: exit`. | Read the lines above it. Since B876 the verb prints what the provider CLI wrote on stderr (`<verb>: provider stderr: <line>`, the last 5 lines, packet lines and PEM blocks removed, keys masked), or `<verb>: the provider CLI printed nothing on stderr` for a plain non-zero exit, and ends with `next: code-forge doctor (checks each provider CLI and its login; code-forge logs --last 5 shows the error log)`. `review` prints `review: <file>  provider stderr: <line>` (or the session detail, such as `session failed (exit 1); the provider CLI printed nothing on stderr`) after the `unavailable` line; the review result keeps the same `detail` and `stderr_tail` in its failed session entry. `review --json` stdout is unchanged. The error log keeps the verdict line as the message. |
| A refusal ends with a `next:` line. | Run the command it names. Since B875 each bare refusal names one: a missing run record (`run status`, `run end`, `run reload`, `block open`) gives `next: code-forge status`; a missing ledger (`report`, `ledger tail`, `ledger calibration`) gives `next: code-forge report --slug <known slug>` (or `ledger <sub> --slug <known slug>`), or `next: code-forge run start` when no ledger exists; `heal show` gives `next: code-forge heal list [--run R]`; `validate` with no config gives `next: code-forge init` (or `next: code-forge validate` when `--file` names a missing file and the project has a config); `keys test <name>` not found gives `next: code-forge keys set <name>`; `plan check` names the file it cannot read; `worker` refused by `review.workers` names the worker that holds the queue (pid and run) and gives `next: code-forge run status --run <run>`. The error log keeps the refusal line itself as the message, not the `next:` line. |
| A command prints `is not supported in this case yet (<reason>)` and exits 1. | Go does not serve this case yet and no longer hands it to Node (B690a). Nothing was changed. Run `code-forge logs report` to report it, with the reason code. |
| The doctor shows daemon `fallback`. | Check that a review worker is active and that the package versions match. With no active worker, `fallback` can be normal. Block waits and status still run in Go from the files on disk. To keep the daemon off, set `native.daemon: false` before the next worker starts. |

Contributors can rebuild from the repository root with Go installed:

```sh
sh scripts/cf-release.sh build-native --host
```

`sh scripts/cf-release.sh build-native` with no flag builds the four release targets, and
`sh scripts/cf-release.sh config-doc [--check]` writes or checks `docs/reference/config.md`; both
are Go (`native/cmd/cf-release`) since B760, which deleted `scripts/build-native.mjs`,
`scripts/gen-config-doc.mjs` and `scripts/gen-site-data.mjs`.

When a config default changes what `code-forge init` writes, the init goldens (`native/cmd/code-forge-native/testdata/b528`, `b611`, `b703`, `b726` and `b762`) are recorded again from the Go output in one run (B989): `cd native && CODE_FORGE_INIT_GOLDEN_RECORD=1 go test ./cmd/code-forge-native -run '^(TestB528InitWizardMatchesNode|TestB611InitWizardJevAndDoctorMatchNode|TestB703InitWizardMatchesNode|TestB726InitWizardMatchesNode|TestB762.*Golden)$' -count=1`. Only a golden that differs is written (a run on an unchanged tree changes nothing) and a `b762` golden of no case is removed; read the diff before you commit it. A failing golden test names the switch.

## Release tools (B570)

The maintainer commands `npm run release`, `release:site`, `docs-block` and `changelog` run a
separate Go program, `native/cmd/cf-release`, built from source by `scripts/cf-release.sh` on each
call. It is not part of the code-forge binary or the npm package, and it has no hand-over: it
does not fall back to Node. Since B574 the Node scripts it replaced are deleted and the release
workflow runs it for the GitHub release notes. Since B580 `npm run release` runs no Node on the
laptop: it builds the four native targets with `go build` itself and accepts a green `CI` run for
HEAD in place of local checks. Since B606
it also writes one platform package per target to `dist/npm/<target>/` and checks every pack size.
Since B1305 a release dry run also commits the planned files in a disposable detached clone,
runs the installed pre-commit and pre-push hooks, and refuses if either fails. Code-forge's
pre-commit review runs in the foreground there; no background review is left unawaited.
Since B1306 successful installed hooks produce one summary line naming both results, such as
`hooks: pre-commit passed, pre-push passed`; a missing hook is reported as skipped.
See [Releasing](releasing.md).

## Red→green proof for Go tests (B957)

B995 adds a built-in Go runner to `code-forge proof red-green <block> --run <r> --test
<file_test.go[::TestName]>`. It runs only the file's top-level tests (or one exact function),
using the nearest in-worktree module and `go test -count=1 -trimpath -p 2 -json` with an anchored
name filter. Assertion failures are RED; unresolved build failures, panics, skipped/missing tests and
process failures are RED_INVALID; GREEN requires every selected test to pass. Other `_test.go`
files stay at tip during source reversion. Each step has a disposable HOME inside the proof
worktree, clean Git config and `GOTOOLCHAIN=local`; test children do not inherit
`CODE_FORGE_RUN_ID`. The CLI retains its normal HOME. B827's signed proof row now supports
`runner: go`, `failed_tests` and environment key names without values. See
[proof runners](../skill/references/proof.md) for selection. B1103 shares Go result
classification and zero-value API stub construction with `cf-redgreen`. After
the real base fails to build, declarations added by the tip can be stubbed;
the test must fail by assertion on those stubs and pass on tip. A stub pass is
`RED_INVALID` ("test passes without the code"). Signed rows record `red_kind: stub`,
`classification: new_package|new_api` and `stubbed_symbols`; close accepts that
complete evidence. Remaining compile errors and panics stay invalid.
Mixed const groups blank existing names to preserve added members’ tip types, values and `iota` positions, and `stubbed_symbols` lists only added names.

New packages reached only through the tested package's `_test.go` imports are
copied from tip with their implementations, init functions and resources,
including embed assets. Their new dependencies follow the same rule. Packages
reachable through product imports in either base or tip remain zero-value
stubs, and existing base packages keep their implementations. Copying helpers
alone records ordinary assertion evidence; `red_kind: stub` and
`stubbed_symbols` describe only zeroed product declarations. Temporary helper
files are removed after the proof.

Invalid Go build and panic results include `red_output` in signed proof rows
and JSON: the first 20 lines, at most 2 KiB, of compiler or panic diagnostics.
The diagnostics explain `RED_INVALID` without changing its verdict (also
resolves B1294).


B1174 adds signed `red_kind: fixture` evidence when ordinary source reversion
passes: the runner restores every owned modified `_test.go` file to the block base,
keeps added test files, and runs the same selected regression tests. This includes
restoring the selected file when it existed at base: a new or renamed function in
a modified file may disappear and must then be classified invalid. The selected
file is kept only when the file itself was added. `TestB1174FixtureProof` covers
this boundary as `modified-selected`; preserving a modified selected file would
violate the all-modified-files rule. Only an
assertion failure followed by tip GREEN proves the fixture; compile failures remain
invalid and a passing base fixture remains GUARD. Close checks the selected test
hash, base commit and all reverted fixture hashes, and covers only reverted helper
files referenced by that test file in the same package, using B1165's caller rule.
An existing `Test*` function the selected test names explicitly (a call or
`t.Run("x", TestY)`) also counts, so a test-only change that edits the body of
that Test function is covered by the fixture proof (B1189). A reverted file whose
Test functions the selected test never names, including a new or renamed one,
gets no coverage. Unrelated fixtures and production files receive no fixture coverage.

A lane can also prove all new Go functions against a commit with the maintainer tool
`native/cmd/cf-redgreen` (not shipped):

```
go -C native run ./cmd/cf-redgreen --base <sha> [--out <file>] <test files...>
```

The new tests are the `Test` functions a file has now and did not have at `<sha>`. The tool
extracts `<sha>`'s copy of the Go module into a temp folder with `git archive` (the repository
and its worktrees are not touched), puts the current test files in and runs only the new tests:
each must fail by assertion there (or on the zero-value stubs described above;
an unresolved build error or a panic is `RED_INVALID`), then pass in the
working tree. Verdicts: `PROVEN` and `NO_NEW_TESTS` exit 0; `NOT_RED`, `RED_INVALID` and
`NOT_GREEN` exit 1. Every test file you name goes into the base copy, so a changed helper file the
new tests call is there too. `--out <file>` writes the result as JSON to the file you name (keep it
next to the block's review json); its `tip` is `HEAD`, and `dirty: true` says the working tree the
tip run used had changes `HEAD` lacks. No land or lane check reads the result yet.

## Flaky test limit per run (B958)

A failed `go test` gate gets one retry command: a single
`go test -count=3 -run '^(A|B)$' <pkgs>` call (B798). That command runs each failed
top-level test three times; all three executions must pass for the gate to pass.
A test that passes only on this retry is listed as a `flaky-test` finding of the run. A run may list at most 3: when a
gate's flaky test brings the run's list to 4 or more, that gate is red (`allOk: false`, exit 1),
prints `gates: N flaky tests in run <run> (<package.Test>, ...), more than 3: the gate is red`,
writes a `test.flaky_limit` row `{tests, max}` and adds `flaky_limit` to its JSON. In `block land`
the block's gate fails with the same text. A later gate with no flaky test is not affected.

## Flaky own tests are red (B1211)

A test that passes only on a rerun is red, not a WARN, when it is one of the block's own tests.
The block's own tests are the test files in its diff against its base commit (`base_sha`, the
worktree's when it has one), committed or untracked: a Go test is own when a changed `_test.go`
file of the failed package declares it as a top-level function; a rerun test file (node, pest) is
own when it is one of the changed files. The gate is red (`allOk: false`, exit 1) with
`reason: flaky-own-test`, `flaky_own: [names]` and a `message`, prints
`gates: flaky test <name> (<pkgs>) is in the block's own changed tests: it failed, then passed on rerun; the gate is red. Fix the test, or prove it stable, before the block lands (B1211)`
and writes a `test.flaky_own` row `{test, packages, gate}`. No `test.flaky` row or finding is
written for it. A flaky test outside the block's change keeps B798: green, WARN, finding. A block
with no base commit keeps B798 for every test. `block land` batches use the same rule.

## Land fast checks (B964)

`block land` (batch and the single-block `--merge` path) runs four quick checks on each block before
any CI read, rebase or gate, and stops at step `fast-checks` naming each problem. Each looks only at
what the block adds against its base branch (`base...head`):

- a conflict marker (`<<<<<<<`, `=======`, `>>>>>>>`) added in any file;
- a `testdata/` or `fixtures/` path git ignores, so it was never committed (`git add -f` it);
- a Markdown table row whose first cell repeats another row's (or is it plus more commands), new in the block;
- a `CHANGELOG.md` change that gives `## [Unreleased]` a shape fault the base did not have (an entry
  before the first `###` heading, or a repeated `###` heading).

A duplicate row or changelog fault already on the base is not the block's and is not refused.

## How we keep Go and Node the same

Until B690b contributors used parity tests that ran each command through the
Node CLI and through Go and compared output bytes, error output, exit codes and
saved state. B690b removed the Node CLI and those tests; the Go tests keep the
outputs they pinned as Go goldens. The sections below describe the Node rules
Go still follows.

Since B690b there is no Node `src/` tree. The review lenses, the finding
schema and the known-fixes table live only under `native/`
(`native/review/lenses/`, `native/session/finding.schema.json`,
`native/cmd/code-forge-native/data/known-fixes.json`) and are built into the
binary; `TestB690bKnownFixes*` checks the known-fixes table.

The error log (`~/.code-forge/logs/errors.jsonl`) is written by Go with Node's
rules. Every Go command that reads a run's signer key registers it as a secret,
as Node's `loadKey` does, so a failure after that point logs the key as
`[REDACTED]` in any command, not only `autopilot` (B710). The last error text
of `gates` is kept and trimmed with JavaScript's `trim` (U+FEFF is trimmed,
U+0085 is kept), as Node's stderr capture does (B711).

Go writes the standard output and error of every command with Node's
`writeSafe` rule: each write masks every registered secret as `[REDACTED]`
(B712). A command that read the run's signer key and then prints it, for
example `block open` failing on a claim path that holds the key, prints
`[REDACTED]` in Go as in Node. A child process that shares the terminal
(a gate, `git`) writes its own output, unmasked, as in Node.

Since B715 the Go set holds the same secrets as Node's: every API key the
key store reads, stores, gets from the environment, from `op read` or from a
typed answer (`keys`, `jev ask`, the Jev key that `doctor` and the worker
resolve), and every gate env value of 8 or more UTF-16 characters, which
`gates run` registers when it starts the gates. Each later line of the
command masks them once, as `writeSafe` does; for example `jev ask` with the
key in its failure line, or the `repeat_new_tests: skipped` line when a gate
env value is that word, prints `[REDACTED]`. Each command starts with an
empty set, as each Node process does. `init` keeps its own masking: Node's
`init` writes with a plain write, not `writeSafe`.

New hand-over reasons go at the end only: one constant at the end of the
`const` block and one entry at the end of the `handoverReasons` array in
`native/cmd/code-forge-native/handover_reasons.go`. That file holds only the
list; the functions that use it stay in `handover_log.go`. `.gitattributes` merges
`handover_reasons.go` with `merge=union`, so two such appends land without a
conflict (B510, B513).

### Coder memory admission (B1182)

Foreground and detached coder sessions wait while swap usage exceeds 80% or
compressed memory exceeds 25% of RAM; this supplements `caps.coders`.
A coder that is alone on the machine starts anyway when macOS reports normal
pressure (`kern.memorystatus_vm_pressure_level` is 1). "Alone" is a flock on
`~/.code-forge/queue/coder.lock` (`session/coder_lock.go`, B1399). Every coder
that starts at a known level holds it shared, and the model CLI inherits the open
file, so the lock lasts until both processes end. A lone start takes it exclusive
first, then converts it to a shared lock. flock may release the lock during that
step, so both steps run under a second lock, `coder.gate`, which no child
inherits. A lock failure keeps the limits. An unknown level (always on Linux)
opens nothing. See [Machine memory admission](machine-admission.md) for what the
check cannot see.
The wait announces free bytes, swap/compressor usage, the required thresholds,
the pressure level, whether another coder is running (yes, no or unknown),
elapsed time and its limit on stderr, then reports elapsed time and the reason
if the wait expires. A foreground coder waits up to its session timeout
(30 minutes by default) and repeats the wait line every 30 seconds with fresh
readings and the elapsed time. `spawn --background` waits at most 20 seconds, or
its shorter `--timeout` (B1394). If memory is still short, it starts nothing and
exits 1 with the elapsed time, the readings, the thresholds and a `next:` line.
Reviewers and other roles skip coder admission. Session unit tests use an
unexported resource probe with fixed healthy counters; admission tests replace
it with fake pressure, so host load cannot stall fake-coder tests.

### Named Go block gates (B1009)

`gates run --run <r> --block <id> --changed` runs tests declared in the block’s changed
`_test.go` files, `TestB<id>...` tests and acceptance/`--tests` names or files. Each selected
package gets its own anchored `-run` filter, `-count=1 -trimpath`. If any affected package
has no selected names, the declared gate runs with the ordinary changed-package or wrapper
scope and no inherited name filter; it never substitutes a compile-only pass for tests.
A wrapper with no selectable test files fails with a request to declare tests.
Changed non-Go files select a package when its `//go:embed` patterns match, including internal and external `_test.go` directives, or when they are Go build inputs directly in its directory (`.s`, `.S`, `.sx`, `.c`, `.h`, `.cc`, `.cpp`, `.cxx`, `.hh`, `.hpp`, `.hxx`, `.m`, `.syso`, `.f`, `.F`, `.for`, `.f90`, `.swig`, `.swigcxx`). Files under its `testdata/` select it at any depth; an unembedded sibling `README.md` selects nothing. Named gates select existing tests of those packages and their importers, including through Go wrappers (B1350). A file under `testdata/` that no non-test code embeds, or a file embedded only by `_test.go` directives, selects only its own package, never the importers; the one exception is a package whose `_test.go` files name its path (package-relative, such as `../review/testdata/x_golden.json`, or module-relative) or its `testdata` folder's package-relative path (`../review/testdata`), which is selected too; files embedded by non-test code and build inputs still select all tests of the importers. A changed `.go` file adds its importers to the package scope of `--changed --packages` and land gates; named gates select only its changed and block tests (B1388).
Changed `.go` files embedded as data also select their embedding packages, in addition to their own package when eligible.
Direct Go vet/build commands use the selected packages in named mode.
Go wrappers receive `CODE_FORGE_TEST_RUN`; `cf-gotest` consumes it and uses a plain named run
even when configured with `--shards`. The result and `gate.done` carry `tests_only`
(`changed tests only (N tests)`), `test_names` and `packages`. `--changed --packages` restores
the whole-package scope. Named gates use a separate FIFO queue lane capped at `max(1, cores/4)`,
passing big holders and waiters regardless of load, subject to the memory floor beside holders.
Queue notices show the wait duration. Land merge gates never reuse names-only evidence and
retain package scope; batch land and CI retain the full gate.

<!-- B1011 -->
Evidence passes require the owner's opt-in `human_check.autopilot` section before
`run start`; the entire section is frozen and `run reload` refuses changes.
Defaults: `enabled: false`, `require_proof: true`, `proof_dirs: []`,
`exclude_waits_for: []`, `require_separate_prover: true`. Enabling requires a
non-empty list of proof roots; v1 refuses `require_proof: false`.
Human-check clauses may set `approval: design|device` (only on `kind: human_check`).
Design approvals remain owner-only. See [the opt-in example](../examples/autopass.yml).

`block auto-pass` runs entirely in Go: snapshot opt-in, signed scoped grant,
proof/header/evidence hashes, design exclusions, review/gate/transcript checks,
authoritative run-lock rechecks, signed per-clause clears and final done/hook.
`autopilot start` validates `human-pass:evidence` against the frozen snapshot.

`run human-checks audit --run <r> [--json]` and owner-only `run human-checks reopen --run <r> --block <id> [--clause C<n>] --note <text> [--json]` run in Go. Reopen requires a terminal and no active grant, writes signed revocation rows, and reopens the ledger check even after land. Audit verifies the recorded proof and evidence SHA-256. Run status/list, reports, the binnacle and full log distinguish autopilot passes.

B1017: `block close <id> --run <r> --landed <sha>` checks the original commit in a private clone, using its first parent as the measurement base (including for merge commits, B1025). The full SHA must identify a commit whose subject starts with the block id and whose changed paths are all owned. Its first parent must descend from the block base. The commit must be an ancestor of `refs/heads/main`, or of a first-parent merge that introduced it through a non-first parent at the caller’s HEAD in another worktree of the same repository. The root selects the combine target by invoking close from that worktree; a lane’s own run workspace, block worktree and recorded `base_branch` never establish combine landing (B1025). All changes against the first parent, including merge conflict resolutions, must be owned and reviewed. Ordinary signed review, proof, test-gate, transcript, worker and human-check requirements still apply. Later combine edits and uncommitted files do not enter the historical check. Success records `landed_sha` in the block and a signed `block.close_landed` row; the done record names that commit. It supports `--dry-run`, and refuses `--auto-claim`, `--decide`, `--no-require-reviews` and `--remove-worktree` together with `--landed`.

B1018: `land merge-driver` checks `[Unreleased]` after heading/identical-bullet folding and refuses differently worded entries with the same leading or trailing block ID, naming the first and duplicate line. `release check` and `cf-release` use the same check. Released history is left alone. The installed union-driver wrapper preserves exit 1 refusals and their diagnostics, falling back to plain union only for an older usage status (2) or an unavailable binary (126/127).

## CI PR discovery (B1006)

Land searches older CI pull requests whenever the newest 200-row page is full, even
when it contains matching PRs. It keeps matches from every page, deduplicated by PR
number, including when a full search page requires exact branch lookups.

## Batch rebase restoration (B1007)

A batch keeps the rebase of a block stopped for CI when its preceding prefix has
landed. A CI refusal leaves that tip and recorded base ready for retry. Unlanded
blocks stopped by other failures return to their original tips and bases, including
the first unlanded block; a branch changed by the user is left alone.
## Maintainer lane ledger check

The maintainer `plans/tools/forge/p4/lane-ledger-check.py` tool accepts a findings
review resolved through answers as well as an ordinary approved result (B1024).
It uses the latest terminal `review.result` for each run, block, file and committed
content hash (B1139). A later real refusal at that hash invalidates an older
approval; a verdict for different content does not. `answers`, `stale`,
`unavailable`, and `refused` with reason `other-run` are not file verdicts.
An answers ticket records resolutions without replacing that file verdict.
Ledger rotations are read in numeric order, followed by the current file (B1028).
Every open finding needs a `review.answered` row after that verdict for the same
run, block, file and content hash. Its separate `by_file` must still match `by_hash` at the block's
last commit. Missing, incomplete or stale answers fail the check. For answer-only
reviews, every cap must be superseded by a later eligible `review.reopened`,
then a later `review.round` at the committed content hash. Eligible reopens are
human reopens, agent reopens with an `agree` verdict, or automatic reopens with
`from: stopped`, reason `auto-requeue: content changed after stopped review`
and distinct string `from_hash`/`to_hash` values, matching the native gate.
An active cap still fails this conservative answer-only check.
The checker reads local ledger evidence; `block close` verifies its signatures.
B1127 delegates ownership and review exclusions to the native `owned` and
`reviewq` packages through the maintainer lanerunner helper, honoring the run
snapshot. Directory/glob ownership includes descendants, shared files still
need ownership, and excluded lockfiles such as `native/go.sum` need no review.
This maintainer script is outside the shipped release artifacts. Run its isolated
behavior tests with `python3 plans/tools/forge/p4/test_lane_ledger_b1028.py`.

## Adaptive reviewer eligibility

Adaptive L2 routing filters candidates through the closed-book capability rule before
ranking, exploration, pinning or retry reuse (B1027). A configured Codex coder no longer
becomes an unsupported reviewer: the compatible configured route or fallback runs at
once. `review.allow_open_book_codex: true` retains its explicit opt-in behavior. An
incompatible pinned route also gives way to a compatible alternative; no eligible
candidate returns `unavailable: route-invalid`. Replacement choices get a fresh signed
`review.route` row; retries reuse the latest compatible choice without duplicate rows.

### Found work in reports (B1038)

`report --slug <slug>` includes a ledger-only `found` section in text, JSON and export. See [the found report](report-found.md) for grouping and state semantics.

### Waste in reports (B1039)

`report` includes ledger-only `waste` rows for files reaching three review rounds, unknown-price sessions and same-model retries after timeouts, with measured minutes or USD where available. See [waste report semantics and missing signals](report-waste.md).

### Waste found at block close (B1040)

After a successful close, its block’s waste observations become `autopilot found` work with source `speed` under an active grant, once per fingerprint per run. Normal findings persist in the next-release backlog (B921); without an active grant close prints observations only. Errors warn without changing the close result. See [the waste hook](report-waste.md#automatic-found-work-at-close).

### Spend thresholds (B1035)

The Go session budget gate records `budget.warn` at 50%, 80% and 100% of
actual run or autopilot-category spend, once per threshold and scope (per
grant for categories), and includes it in the binnacle timeline/full log.
Existing category `stop_at` and run budget refusals are unchanged.

`architect check` validates architecture decision tables entirely in Go.

`architect [--answers <yaml>] [--update] [--json]` runs the stack interview in Go, reusing init’s terminal prompts and stack profile detection.

`plan check` enforces configured architecture ids and pinned forbid patterns in Go; `facts` verifies decision claims from the sealed snapshot.

`facts` emits verbatim S# source paragraphs with the brief pointer and sha256, directly from the original byte buffer in Go.

`plan check` validates S# citations and verbatim source quotes in Go. Fenced source content cannot introduce executable plan tables.

## Stack pack library (B832)

`native/packs` embeds stack data, validates package entries and asset paths, and selects packages, rules, templates and checks from a plain flag set. It never executes the commands. See [pack format](architecture-packs.md). The architect CLI integration belongs to the architecture lane.

The shipped Laravel pack (B833) supplies dependency facts, short rules and copyable
PHP/Pest check templates. PHPStan refuses baselines before running level 6, and the
types check compares the canonical generated contract without leaving it changed.
Tenant boundaries require a real foundations implementation; the supplied stub fails.

## Local memory (F012)

`memory list`, `memory capture` and `memory audit` run in Go. The optional `native/memory` module captures confirmed signed events, ranks lessons per block inside the existing context cap, journals successful pack usage and ages only generated lessons. It uses local JSONL without a database, provider call or network. See [memory configuration and aging](memory.md).

- `architect apply [--dry-run] [--json]` runs in Go: ordered pack commands,
  rules/config/check templates and one idempotent foundations pipeline step (B834).

- `gates precommit [--json]`, hard custom gate enforcement at close/land,
  waiver refusal and passing-check review context run in Go (B835).

- `architect rules [--json]`, accepted/soft architecture context and architecture
  finding decision-id validation run in Go (B837).

- Docs-MCP registration during `architect apply` and the live stdio handshake,
  tool discovery and response gate in `architect docs-check` run in Go (B1056).

`architect packs list` and `architect packs show <stack> --answers <yaml> --json`
run in Go and expose the embedded pack's deterministic selection.

`mvp approve` runs in Go: owner terminal confirmation, signed plan/harden/design
prerequisites, architecture validation and a frozen scope SHA/start/target.
`autopilot start --mvp` validates the signed cut and approved In list (B844).

MVP soft delivery clocks run in Go (B845): `autopilot start --target`, signed
`mvp.report` intervals, leading `mvp.at_risk` proposals and non-stopping
`mvp.overrun` rows. Block-close publication refreshes the burn line; worker ticks
refresh clock state and binnacle files without a status read. Config init,
schemas and the upgrade fixer support `mvp.report_hours` and `mvp.at_risk_factor`.

`mvp status --run <r> [--json]` runs in Go and rebuilds the elapsed/target,
done/In, expected/actual burn, at-risk proposal, ETA and estimate-source view
from signed MVP approval and current block state (B846).

`mvp drop --run <r> --block <id,...> [--reason <text>]` runs in Go (B847):
owner terminal confirmation, transitive dependent preview, signed scope-drop
revision, phase 2 scope artifacts and removal from the active autopilot queue.
`scope:drop` is fixed-denied to delegates.

`mvp release` runs in Go (B848): signed scope/landing and full-gate guards,
a bounded local smoke check, CHANGELOG generation, atomic local branch/tag
publication and a signed `mvp.released` row. It never pushes or deploys.

`mvp start --no-clock` runs in Go (B850): owner terminal approval of the whole
plan, signed prerequisites and immutable module ordering without a time cut.
No-clock module release uses the existing full-gate/local-run guards and atomic
local publication helpers, with module-specific signed evidence and final grant
completion. Block open and land enforce release ordering; successful module
landings run full gates and local delivery. Clock refresh publishes target-free
reports, and closing all blocks preserves the grant until the final release.

`mvp next` runs in Go (B849): it promotes the released MVP Out list into a
normal-level phase 2 block plan, preserving ids and dependencies, queues full
L2 hardening debt reviews and holds single/batch phase 2 land for signed
exact-snapshot approvals. Promotion and queue retries are idempotent.

## Shared staged-review git reads (B1246)

A staged review (`review --staged`) used to repeat the same git reads once per
file or once per ticket. The Go engine now reads them once per process
(`native/review/gitmemo_shared.go`), with byte-identical results:

- **Object reads.** A tree folder listing (`ls-tree <full sha> -- <dir>/`), a
  blob by object id (`cat-file`, or one `cat-file --batch` for many blobs), a
  full commit id's check (`rev-parse --verify <sha>^{commit}`) and a root's
  common git dir are stored per repository root and object id. An object id
  names fixed bytes, so a stored read cannot go stale. A ref name (`HEAD`, a
  branch) is never stored. A repository with replace refs or a reftable store
  is never shared.
- **The staged snapshot's change listing.** `status --porcelain` and
  `diff --name-only` are shared only inside the immutable snapshot that
  `review --staged` builds (`clone --shared` and `read-tree -u` in a
  `code-forge-staged-*/repo` folder under the temp folder). They are keyed by
  the snapshot's path, its git dir and its `HEAD`. A live working tree (a
  block review) runs both reads for every ticket, so an unstaged edit or a new
  untracked file made between two tickets is always seen.
- **Review-state blobs.** In the staged snapshot, a reviewed file's blob is
  already stored, so the engine computes its id, finds the loose object and
  refreshes its time, as git does, instead of running `hash-object -w`.
  Otherwise it runs git.

Tickets that start at the same moment wait for the first read of a key and
then use its result. Only successful reads are stored, and the store starts
over above 64 MB. Set `CODE_FORGE_GIT_SHARE=off` to turn sharing off.

The 50-file sample (`TestB1233BatchQueue50Files`) dropped from 1104 git calls
to about 410, around 8 per file. What remains per file belongs to the packet
build and the per-ticket `review-file --wait` children.

Worker lifetime and `doctor --reap` cleanup run in Go. Review-only workers retain
their owner identity and stop after owner death plus grace; all workers have the
`worker.max_idle_hours` ticket-inactivity cap. Doctor lists cleanup candidates and
confirms before reaping dead-owner workers and stale marked directories; see
[doctor cleanup](doctor.md).

### Local land checks (B1278)

Single and batch `block land` execute `land.local_checks` from the run-start snapshot
on the merged tip in a temporary worktree after the merge gate, including CI-proof
skips, before main moves. Commands receive `CODE_FORGE_LAND_TIP`, run with bounded
parallelism, and write separate logs in main’s `.code-forge/tmp/land-checks/`.
Each log starts empty and appends stdout and stderr writes so concurrent pipeline
writers preserve both streams.
A failure or timeout stops at `local-checks` and leaves main and the remote unchanged.
See [configuration and output](how-it-works.md).
