# Code — brief, dispatch, re-measure, gate

**Fast lanes (B1010a).** For a short Go task in an existing clean lane branch,
`forge lane start --cwd . --base <combine-tip> --run <id>` pins the tip supplied
by the integrator (main when no combine is open) and starts a brief run. Use
`proof.isolation: export`. The run defaults to `lane.max_blocks: 2`, overridden by `--max-blocks <n>`; stopped and closed blocks consume slots. `forge lane pin --run <id> --base <sha>` converts an existing run after checking HEAD and every block base descend from that commit, accommodating its existing block count. Review each block, commit it, run `forge proof red-green <id>
--run <r> --test <each new or changed _test.go>` while it is open, run the changed
gates, then `forge block close <id> --run <r>`. Proof is after commit and before
close. Open the next
on current lane HEAD; keep the recorded branch and history. Gates always use the
existing changed-test names, including acceptance tests you list for functions
you changed; `--full` and `--packages` refuse. Lane `block land` refuses: report
the local branch, tip, worktree, run id, close/review outcomes, regeneration needs
and leftovers to the wave integrator. Run `forge lane ready --run <r>` after the
commits: it verifies ownership, open timing, signed close and current committed
review hashes, clean history and the fixed 5 MB blob limit. Like block close,
review and proof cover net changes from the pinned lane base: a file restored to
that base needs neither. Commit ownership checks still cover its history. Foreign commits must
have every changed path covered by signed closed-change evidence; unowned edits
still refuse readiness (B1155). In a separate clean
integration branch and ordinary active run, `forge lane combine --run <integration>
<lane-run>...` merges local ready lanes without rebasing, tests each merged prefix
with the full test set of every touched Go package, including examples and fuzz
seeds, adds the CLI package for command vocabulary checks, and regenerates once using `land.regenerate`. Red tests reuse land's
single fix finding. Configure repo-local `user.name` and `user.email` first;
combine checks author and committer identity before creating a trial checkout,
using git children that exclude inherited `GIT_*` overrides and global config.
Run `forge lane combine --finish --run <integration>` without lane ids to
review the signed generated tip in a detached checkout, independently of lane
approvals, then require green CI for that SHA and fast-forward local main.
Finish reuses land's CI branch/PR/wait settings and ref guard. It may push a CI
branch and open a draft PR; it never pushes main. Resume the same command after
a CI timeout: an approved tip review is reused. Known-red CI allowances, dirty
checkouts, moved tips and main advances beyond the combine base refuse promotion.
Review and CI hold no block lock. Report any preserved dirty review checkout.

Go test gates (`go test` and `cf-gotest`/`cf-redgreen` Go runs) and the repository's
`cf-gotest`/`cf-redgreen` tools use a temporary
HOME, disable global/system Git configuration and force `GOTOOLCHAIN=local`.
Direct CI `cf-gotest --shards P --run REGEX` calls keep the caller environment;
existing calls without `--run` keep the clean HOME.
Fixtures configure repository-local Git identity and use the module minimum Go
version. Go build/module caches are retained across worktrees. Other test gates
(such as sh, npm, Gradle and xcodebuild) keep their inherited HOME and explicit Env.

Small changes may use `block open <id> --kind light`. Close allows at most `light.max_files` owned changed files (default 5) and `light.max_lines` added plus removed lines (default 300), including new files. Auto ticket lines are unchanged. `gates run --block` runs the block's tests through `{test_files}`, ignoring the full-suite threshold; supply block tests and a test command containing that item. A close refusal `light-limits <files> files, <lines> lines` means the block outgrew this kind: the orchestrator stops the open attempt, then opens the same id with `block open <id> --kind code --attempt <n+1>` and the original base, ownership and acceptance.

For website checks, configure `gates.custom` with up to 20 unique named `{name, argv, env?, evidence?}` gates, such as build, lighthouse and links. They run independently after the four fixed gates, including on light blocks and with `--changed`; custom argv refuses `{test_files}` and `{changed_files}`. The `gates-not-argv-array` error rule validates entries. Evidence paths/globs stay under cwd; after pass or fail, up to 200 sorted regular files are recorded as path, bytes and SHA-256 without copying content. Missing patterns are listed without failing the gate. `gate.done` carries custom summaries and, with `--run/--block`, the evidence map; red custom gates carry their name and `custom: true`.

A code-forge command's flags, exit codes and `--json` keys are in `docs/reference/commands.json` in the installed package (one entry per command: `usage`, `flags`, `examples` with their recorded output, `exit_codes`, `json`, `related`). Read it before calling a command you have not called in this run; never guess a flag or a key, and never run `--help` to discover one.

## §1 The coder's first deliverable is a facts diff

Before any forecast or code, the coder reads the code it will call and reports **every contradiction between the plan and the code** in one message — a signature, a flag, a key, a version. One stop for facts, never one per discovery. Contract corrections (a key, a rule, a signature) are the architect's alone and are recorded, not asked; a ruling reaches the human only when it changes user-visible behaviour, money semantics or an approved decision. A coder that stops three times for three true facts did nothing wrong; the protocol did.

## §2 The forecast and its floor

The coder then forecasts **cases** (tests) and **lines**. Compute the floor yourself before reading its number: test lines ≥ cases × the rate measured on the last two gated blocks (the lower of the two) and docblocks ≥ 10 % of source; reject a forecast below the floor for re-pricing. Record both numbers in the block record (`templates/block-record.md`); `forge block open … --lines <n>` stores the line forecast the gate compares against.

## §3 Dispatch — what the brief contains

Acceptance (`block open --acceptance`) is a YAML/JSON list. Code clauses need `tests: [<test ids>]`. A device check instead uses `- clause: "Check the layout on a phone"` with `kind: human_check` on the next indented line and no `tests` key (even an empty list is refused). These texts are recorded as the block's `human_checks` and skipped by test-coverage checks; every other clause still needs tests.
With an active autopilot grant, `block open` accepts human checks only under `human-pass:deferred`, or `human-pass:evidence` with the frozen owner opt-in. Otherwise it refuses `autopilot-human-check`. Acceptance amendments remain owner-only.

For design first, put `{clause: "Owner approves the design", kind: human_check, approval: design}` in `design.acc.yml`, then follow this order:

```sh
code-forge block open DESIGN --run <r> --level L1 --kind docs --owned 'design/**' --acceptance design.acc.yml --brief <file> --lines <n>
# Finish the design and pass its code gates, then:
code-forge block close DESIGN --run <r>
# The owner approves the design in their terminal:
code-forge design approve --from design/reviews/<session>.json
code-forge design build
code-forge block human-pass DESIGN --run <r> --note "Design approved" --proof design/outcome.json
code-forge block open CODE --run <r> --level L2 --owned src/feature.mjs --acceptance code.acc.yml --after DESIGN --brief <file> --lines <n>
```

Blocks owning `design/` run `design.check` during gates and close. Human-pass
requires the actual `design/outcome.json`, a passing check and current owner
approvals covering the block's screens; broad tree ownership requires full scope.
Use `design status --json`'s `allApproved` for the F010 integration signal.
See [portable designs](../../docs/design.md), [commands](design.md) and
[gallery review/import](design-gallery.md). Approval stays owner-only.

`--after <id> [<id> ...]` collects ids like `--owned` and removes duplicates. Every dependency must be `closed` in this run, checked under the same run lock as the other open checks. Open refuses with `after-not-done`, naming every blocker and its status (`open`, `awaiting_human_check`, `stopped`, or `not in run`); no rows or worktree are created. With `--json`, the refusal also prints `{block, event: "refused", code: "after-not-done", message}` (self-dependency uses `bad-after`). Only a supplied flag adds `after: [ids]` to the entry and `dispatch` row. Supply it again on each later attempt that must wait for the design; an attempt without it does not recheck dependencies.

Run a Codex coder with `codex exec --json` in its worktree, save stdout to a log, and pass that
log to `block close --transcript <file>`. A Codex JSON log (every non-empty line is an object
with a string `type`, first event `thread.started`) is checked by its commands: command items'
`command` fields, file-change paths as writes, and other item types whole (fail closed).
Agent messages, reasoning, command output (`aggregated_output`) and non-item events are skipped.

A Claude Code JSONL log is checked by the `tool_use` calls in its `assistant` records (B1400). The text of a hand-back (`SubagentHandback`) and of a `SendMessage` to `main`, in their exact known input shape, is read as words and not as an action, so naming a forbidden path or command there is no hit; any other shape, and a message to another agent, is checked (B1406).
The other recognized records are not scanned: `user`, `system`, `summary`, `attachment`,
`api-request`, `api-request-shape`, `api-request-blob`, `file-history-snapshot`, `progress`,
`queue-operation`, and `data-flow-records` in its exact metadata shape. A final Claude result
object (`claude -p --output-format json`) has no tool calls and gives no hits. Any other log,
including a Claude log with one unknown or unexpected record, is checked line by line, where a
mention of a forbidden command or path is a hit.

`--transcript` also accepts that JSONL stream with a leading `lane worktree: <path>` line and
optional `Reading additional input from stdin...` banner (B1171). Commands or sensitive paths
printed in `aggregated_output` stay output even if they look like complete `exec` records;
the same text in an executed `command` still fails, with the original JSONL line number.
Keep stdout in a separate `<lane>.jsonl` file and stderr in the text log. Human-readable Codex
logs retain the B1168/B1170 rules; printed command records can still look like execution there.
JSONL and text command records share the literal heredoc-body skip; code-forge `--help`, `-h`
and `help <command>` invocations match no `*-from-coder` rule, separate commands stay checked,
and repeated started/completed commands for one item id count once at the first command-bearing
line (conflicting commands still get checked); `~/.code-forge/keys` reads remain sensitive (B1173).

`block open` refuses a missing `--owned` or `--tests` entry containing whitespace or a comma outside a `{...}` brace group (exit 2: use spaces, not commas). A glob character does not exempt an outside comma: `src/*,lib` is refused when it is not an existing path. Brace globs like `src/{a,b}`, bracket paths like `app/[id]/page.tsx`, and new plain paths stay allowed under this check. Literal existing file and directory names remain valid.

If `run start` cannot launch because another run still has a live worker, the error names that run, its pid and `code-forge run end --run <other-run>`, and nothing is recorded: no new run appears in `status` (B871). Process start-time probes use `/bin/ps` when present, falling back to `ps` on PATH.

`forge block open <id> --run <r> [--level L<n>] --owned <paths…> --acceptance <file> --brief <file> [--attempt <n>] [--base <sha>] [--kind code|docs|contract] [--tests <paths…>] --lines <n>` records the base sha, the owned files (overlap with another active block ⇒ refused; an owned entry with no glob character — `*`, `?`, `{` — owns that path and every path below it, so `src/feature` owns `src/feature/a.swift` but not `src/featureX/a.swift`, and `src/feature` overlaps `src/feature/x.swift` or `src` in another block — unless the entry is a regular file in the workspace at `block open` (or `block claim`): then it owns only itself, recorded as `owned_kinds`, and every later check reads that answer; a glob owns what it matches, and a brace entry `src/{a,b}` is a glob, so `src/a` owns nothing below it; no trailing `/`), the block kind (declared, else detected — `decisions.md` §5), the level (a docs/contract block below `levels.coder_floor_docs`, default L1, is raised to it and the CLI prints the floor), the clauses with their test ids and the forecast, writes the ledger `dispatch` row and prints the pointer `BRIEF <path> lines=<n> sha=<sha8> <<<EOM>>>` (≤ 200 B). Call it before every spawn, in every engine. `--level` may be left out only in a brief-mode run (`plan.md` §6: the rules pick the lane from the owned entries, `--lines` and `proof.tiers.high.paths`, and a signed `decision` row with `source: rules` records it) or when autopilot recorded a level; otherwise its absence is a usage error. A docs block that owns a glob (`docs/**`) must declare `--kind docs`: a glob is judged by its literal ending, so undeclared it counts as `code`. `--tests <paths…>` (same path rules as `--owned`, else `bad-tests`; exact paths only — a file or a directory; `*` and `?` are refused, and so is a path starting with `-`, both a usage error, exit 2; `[` and `{` are allowed, as in `app/[id]/page.test.tsx`) names the block's test files, stored as `test_files` on the block and the `dispatch` row; a `{test_files}` gate runs them (`proof.md` §3). Without it the owned entries that are concrete files (no glob) and look like tests are used; `--tests` is the precise way.

Under `proof.isolation: worktree` (B62a, `proof.md` §3), `block open` first makes the block's own worktree. The output then has a second line, `worktree <path> · branch <branch>` (with `· reused` when a second `block open` took the earlier attempt's tree), before the pointer. Give the coder that path as its working directory. Two worktree blocks may own the same path. A refused worktree refuses the open, and nothing is recorded. A second `block open` keeps the tree's base: do not pass a different `--base`. The coder works in that tree path: it edits there, commits on the block's branch, and calls `review-file` there. Run `gates run --run <r> --block <id>` without `--cwd` (another `--cwd` is refused, exit 2). Gates, reviews and the close all measure the tree (B62b, `proof.md` §3): a change made only in the main checkout is not the block's work, and a block whose tree was deleted cannot close until the tree is restored.

**Shared tree (B870).** Under `export` or `lock` every open block shares the main checkout. A `gates run --run <r> --block <id>` whose test gate runs the whole suite there while other blocks of the run are open prints `gates run: full suite in a shared tree (N other open blocks); for this block's tests use --changed, or proof.isolation: worktree` on stderr, and its `gate.done` row carries `shared_tree: N`: a red result may be another coder's half-done edit. For a block's own tests use `--changed` (any language: `--tests` entries, owned test files, stem-paired tests of changed sources, appended to a test command without `{test_files}`; for Laravel `php artisan test tests/Feature/InvoiceTest.php`). With several coders (`review.workers` > 1, or any Laravel project) `init` prints this hint under the isolation line; prefer `proof.isolation: worktree`.

**`--json` on every block verb (B64a).** `block open|attempt|rebase|claim|close|stop|waive|reopen … --json` prints exactly one JSON line on success instead of the text: `{"block":<id>,"event":<open|attempt|rebased|claimed|closed|stopped|waived|reopened>, …}` with the facts the text prints — open: `level`, `asked`, `source` (`flag`/`rules`/`autopilot`), `kind`, `attempt`, the full `base_sha`, `tests` (count), `worktree` (`{path, branch, reused}` or null) and `brief` (the pointer or null); attempt: `attempt`; rebase: `old_base`, `new_base`; claim: `path`; waive: `finding`, `file`, `by`; reopen: `file`, `from`, `stop_reason`, `at_seq`, `from_hash`, `to_hash`, `ticket_cleared`, `by`; stop: nothing more; close: `status`, `reason`, `close_event` (or null), plus `worktree {removed, path, branch}` with `--remove-worktree` (on a block with no worktree that flag is a usage error, exit 2). On failure the exit code and stderr are as without the flag. A close the gate refused prints `{"block":<id>,"ok":false,"reason":<text>}`; every other refusal (usage, not open, a cancelled `--no-require-reviews`, a failed worktree removal) prints one line `{"ok":false,"error":<the stderr text>,"next":<the command it names, the verb's `--help` for a usage error, or null>}` (B872; this holds for every verb's `--json`). Without `--json` the output is unchanged.

**Block end: done file and `on_block_end` hook (B64b).** Every block end — `block close` that closes or stops it (a pin event or `ledger.tamper`) and `block stop` — writes `<run root>/blocks/<id>.done.json` (the run's state folder, `~/.code-forge/runs/<run>/`) atomically after the end's rows, overwritten on a later end; its absolute path is in the hook's `CODE_FORGE_DONE_FILE` and in `done_file` of `close`/`stop --json`. Content: `{block, run_id, status, event, reason, commit, spent_usd, unknown_usd_sessions, findings, at}` — `status` `closed`/`stopped`; `event` `block.close`, `block.stop` or the close's own stop event (e.g. `worker.replaced`, `ledger.tamper`); `reason` null for a plain close; `commit` the HEAD of the block's tree or the repository, null when unreadable; `spent_usd`/`unknown_usd_sessions` from the block's own rows as `forge status` computes them, both null when the ledger cannot be read; `findings` the open review findings, null when the ledger cannot be read or the count fails. It never holds transcript text, diff text or secrets. A failed write changes nothing else and prints `warning: done file not written: <reason>` on stderr. Wait for that file (or the hook) instead of polling `forge status` or the coder's transcript. A done file from an earlier end stays after a second `block open` of the block, so count it only when its `at` is later than the current dispatch; if no fresh done file appears by the time the coder agent reports, run `forge status` once. With `hooks.on_block_end: {argv, timeout_s}` set before `run start` (immutable; `run reload` refuses a change), the CLI runs `argv` once per end — also when a later step such as `--remove-worktree` fails — after the done file and outside the run lock: no shell, cwd = the repository top, stdin closed, output discarded, the process group killed at `timeout_s` (1–600, default 60), with `CODE_FORGE_RUN`, `CODE_FORGE_BLOCK`, `CODE_FORGE_BLOCK_STATUS` and `CODE_FORGE_DONE_FILE` (`""` when the done file was not written) added to its env; one signed `hook.ran` row per end (`ledger.md`). A hook that does not succeed (exit 0) only warns: `warning: on_block_end hook exit N` | `timed out` | `not found` | `signal <NAME>` | `failed to start (<code>)`; if the `hook.ran` row itself cannot be written, one more line `warning: on_block_end hook row not written (<code>)` follows (an error code only, never message text). With the hook set, `close --json` and `stop --json` add `done_file` (the absolute path, or null when it was not written); without it the output is byte-identical to before. The hook is the owner's command and runs outside coders: a coder never runs it (the close gate flags a transcript line that runs its argv[0] basename plus argv[1] when present and not blank — both trimmed, argv[1] one literal token even with spaces inside, which a transcript line split on spaces never matches — as `rule_break … code-forge-on-block-end-hook`), and `.code-forge.yml` is non-ownable (the same guard as `review.external.required`) with the hook set — also when `hooks.on_block_end` is the only key that guards it.

**The context pack (B63a).** The pack carries the built-in proof rule before project rules and lessons. Build the block's pack right after `block open`, before the pointer is sent, and again before every later coder task (fix rounds too): `forge context pack --run <r> --block <id>` writes `<run root>/context/<id>.md` and prints its path and `tokens ~<n>` (`--json`: `{"path":…,"tokens":…,"lines":…,"cut":…,"sha256":…}`). The pack file lives under the run root, which a brief never names (see below): paste the pack's **text** into the coder task with the pointer and with every later coder task (or copy the file to a location outside the run root and name that), and keep the run-root path out of the brief. The pack holds, in order: the block header (run, block, level, owned files, the test files when present, the worktree path and branch when present), the project's build, test, lint and format commands as argv text in POSIX shell quoting and redacted like the rules (code-forge never runs them; a control character in a token, a path or a header value is refused), the built-in proof rule, selected `context.skills` paths (never skill text), each rules file, then the lessons file, each under its source path (an empty or whitespace-only file gives its heading alone). Over `max_lines` (default 300, minimum 20) any what's-new section is cut first, then the lessons, then the rules files from the last one backwards, each cut section ending in `[cut: N lines dropped]`; the header, commands and proof rule are never cut, and all count toward the budget. Rules and lessons are read from the main tree. A missing file, or a path outside the repository (`..`, an absolute path, a symlink leading out — a broken symlink is judged by where it points), refuses the pack (exit 1, naming the key and the path, nothing written); so does a bad `context` value. Without a `context` key or update notes, the pack holds only the block header and proof rule, with a 300-line cap and no commands, rules or lessons section. Each new pack writes a signed `context.pack` row; the same pack again writes none and prints the same output. The key is read from the live config, not the run's snapshot: it is not authority, and `run reload` takes a change to it — except `context.require_coder_tests` (the close check for the TESTS line, below), which is fixed for the run. The coder may run the verb too, but a pack the coder builds (and its path) is for the coder's own use only, never what the orchestrator sends; `.code-forge.yml` stays non-ownable.

**Update notes (B1311).** The coder pack carries the main checkout's nonempty `.code-forge/whats-new.md` after rules and lessons, including from linked worktrees: `## what's new in code-forge X → Y` (generic heading if line 1 is unrecognized), followed by the body capped at 60 lines / 6144 bytes with an absolute full-notes pointer. Only a recognized digest header is removed from the body; an unrecognized first line is kept. The section counts toward `max_lines`, and absent or empty notes leave pack bytes unchanged.

**Ref guard and git rules (B797).** `block open` puts a git `reference-transaction` hook on each coder worktree: from that worktree git refuses to move or delete the base branch (`branch -f`, `update-ref`, `reset`, `fetch` into it) or another block's branch, and the message names the ref and the safe way (`git fetch origin`, then `FETCH_HEAD`). Only `block land` and the release paths carry the token that passes. Every context pack ends its header with a generated `## git rules (code-forge)` section (no force push, no `rm -rf`, no `git stash`, no `git reset --hard`, and the one push command), so a brief does not repeat them. `block land` refuses at step `main-reflog` when the base branch moved outside land since the last land (a reset, an amend, a forced move) and lists the entries; check them, then `touch` the `reviewed` file it names to accept them. `doctor` shows the guard as the `ref guard` row. A project's own `reference-transaction` hook or husky `core.hooksPath` stays in use: the guard runs first, then that hook (B809).

**Portable deadlines (B1020).** Use `gates run --timeout-ms <milliseconds>`, `review --max <seconds>` and `review-file --wait <ticket> --max 90s` instead of depending on GNU `timeout` on macOS. A wait deadline only limits the wait; `review.session_timeout_s` controls the reviewer's session. For Go tests use `go test -timeout <duration>` with the named test selection. See [portable deadlines](../../docs/portable-deadlines.md) for the command audit and units.

**Test budget (B923).** Every context pack has a generated `## test budget (code-forge)` section, and a coder spawned with `--block` gets it as a `Test budget (code-forge):` line: run only the test names you add or change (`go test <pkg> -run '^(TestA|TestB)$' -count=1 -p N`), no package-wide, full-suite or stress runs unless the owner asks; GitHub CI is the full gate. N is `gates.coder_test_parallel` (default 2; `code-forge init` writes it and a re-run keeps it). Briefs need not repeat it.

The brief file carries, in this order:

1. `id`, `title`, the level, `owned_files` ("edit ONLY these"), the acceptance clauses with test ids, `test_command`.
2. The reply contract: `ACK <sha8> lines=<n>` before any tool call; the facts diff; the forecast.
3. The file loop: *after you finish each file in `owned_files` (tests written and green) run `forge review-file <path> --block <id> --run <r>`; before the next file run `forge review-file --wait <ticket> [--max 90s]` and act on the packet.* Each worker has one registry entry in `<repo>/.code-forge/workers/<pid>-<start_time>.json` (0700 directory, 0600 files), outside the ticket queue. With no live worker, `review-file` starts the run's worker itself (B826: as `run start --add-worker` does, one stderr line `review-file: no live worker for run <r>; started worker pid <n>`) and answers as usual; that is not a failure. `worker_down` means that start failed too (the JSON carries `start_error` and `fix: code-forge run start --add-worker --run <r>`), or the run has ended. An unreadable or malformed entry blocks a new worker, and doctor names its path. A `worker_down` answer ⇒ print `===BLOCK <id> FAILED: worker down===` (never approval). A cached result that never counted (`stale`, `unavailable`, or `refused` with `other-run`, `context-unreadable` or `worktree-*`) is run again with `forge review-file <path> --block <id> --run <r> --fresh` (B75); anything else (a counted round, `review-state-lost`, or an unknown result) answers `fresh-needs-reopen` (`fresh-tampered` for a tampered state), and the coder stops and reports. A finding whose fix belongs in another owned file (a missing test, say) is fixed there and sent with `forge review-file <that file> --block <id> --run <r> --answers <ids> --of <source>` (`review.md` §5). A result with status `unsupported` (B884: the Go worker could not review that file; the reason is in the result and in the signed `review.unsupported` row) is not an approval: the coder stops and reports it; the orchestrator fixes the cause and queues the file again with `forge review-file <path> --block <id> --run <r>`, else the owner waives or rules on it. A result with status `recovered` (B918: the ticket had finished but lost its done marker, so no review result of that finish exists; signed `review.recovered` row) is not an approval either: queue the file again with the same `forge review-file` command. The worker keeps serving the other files.
4. The project's own rules digest (`CLAUDE.md`/`AGENTS.md`, ≤ 60 lines) — left out with a `context` key, because the pasted pack carries the rules and lessons — the forbidden list verbatim (`security.md` §2), and the sentinel contract: the `TESTS` line of item 6, then `===BLOCK <id> COMPLETE===` followed by the test summary and `git diff --stat`, or `===BLOCK <id> FAILED: <reason>===`.
5. **The close writes the ticket lines (B96)** (`templates/coder-brief.md`): The final report needs no `reviewed <path> ticket <id>` lines: `block close` prints one for every file the review gate accepts (approved, waived or answered), with the queue's ticket. The close prints the reviewed lines, then the `reviewed_by_waiver` lines, then the `closed` line. With `--report`, a hand line that names another ticket prints `WARN report ticket mismatch <path>` on stderr when the block closes, and the close goes on. A file with a `review.waived` finding still gets a line; only a close whose every review the human waived, or a `review.external` close, prints none. This holds for the first attempt and every fix round. Pass the report to the gate with `forge block close <id> --run <r> --report <file>`. The printed line has no `via`: `--json` and the block's done file carry the lines as `reviewed: [{file, ticket, via}]`, with `via: approved` for a file with a signed approval, `via: waiver` when at least one of its open findings was waived (also when the others were answered), and `via: answered` when every one was answered. A file the gate accepts gets no line when the queue cannot give its ticket (its content changed after the gate read it, or its path cannot be resolved): the close prints `WARN no ticket for <path>`, or `WARN bad ticket for <path>` when the ticket is not 24 lowercase hex characters. If the lines cannot be built at all, the close still goes on, with no line and one `WARN reviewed lines unavailable: <message>`. Like the mismatch WARN, these go to stderr and print only when the block closes; a refused close prints none of them. The close refuses `coder report FAILED: no review-file ticket id for <files>` only when, under `--report`, a file the review gate accepts has no reviewed line from the close and no hand line for it in the report. For that check a hand line is a report line that names that file, no other file of the block, and a ticket id of 24 lowercase hex characters. So when the lines cannot be built at all, every file the gate accepts needs a hand line, and no hand line is compared with a ticket. For the mismatch WARN only a line that is exactly `reviewed <path> ticket <id>` counts (a `- `, `* ` or `1. ` list marker and backticks are fine), and since a ticket id is 24 lowercase hex characters, an id in capitals names another ticket.
6. **The green test run.** The coder runs the block's test command and prints one line that is exactly `TESTS <command> exit=<n>` just before `===BLOCK <id> COMPLETE===` — on the first attempt and again, freshly run, in every fix round. `<command>` is the command it ran (not empty); `<n>` is its exit code as a decimal 0–255 with no leading zeros. The line is matched after trimming; a line quoted inside prose, a non-numeric, signed or out-of-range `<n>`, or a leading zero does not count. Put pass/fail counts on a separate line: nothing may follow `exit=<n>` on the TESTS line.
7. **Tests prove behaviour (B92).** The brief says: proof is behaviour, not text: never read a source file in a test to assert on its text. A test calls the code and checks what it does; reading a fixture is fine. A test file that reads a source file and asserts on its text gets a `## test-quality` section in its review packet (`review.md` §3). The section is a hint, not a finding: the reviewer checks those lines and, when the test really reads source text to assert on it, raises a `warning` (unless the file read is a fixture).

In a fix round, the fresh TESTS line may use `code-forge gates run --run <r> --block <id> --changed` (B99). Any green `code-forge gates run --run <r> --block <id>` records the owned file hashes on `gate.done`, including runs without `--changed`; when `--slug` is omitted, these rows go to the run's project ledger. More than 200 owned files means no record, so the next `--changed` falls back with `no_baseline`; unreadable inputs also leave no record. `{test_files}` expands to changed tests and stem-paired tests of changed sources; `{changed_files}` expands to changed lint/format paths. Deleted files still count for pairing and the threshold, but both tokens receive only files that exist now. Both tokens must be whole argv items and cannot be the command or the only item; config validation refuses a gate whose command or only item is `{changed_files}`. Without `--changed`, `{changed_files}` is dropped, except on a full-scope `gates run --run <r> --block <id>` (for example a block owning a directory above `gates.full_suite_threshold_files` files), where it gets the block delta (owned files changed since the block base that exist now); an empty delta drops it (B1387). Gates without tokens run as before. Rows carry `scope: changed`, including fallback rows with a `reason`: `no_baseline` uses today's scope, `unpaired` uses today's test scope when a changed source has no test pair, `threshold` runs the full suite above `gates.full_suite_threshold_files` changed files, and `no_changes` uses today's scope when nothing is left to run. The orchestrator runs the full `code-forge gates run --run <r> --block <id>` before `block close` (D2). With `gates.test` set in the config in force, close warns if the block's last gate result is not a green `gate.done`, and still closes; `gates.test: null` prints no such warning. See `proof.md`, **Fix rounds (B99)**.

**Overlap loop (B100).** `review.file_loop` accepts `wait` (default), `overlap` or `watch`. With `overlap`, the brief tells the coder to enqueue each green file and continue, then run `forge review-file --wait-block <id> --run <r> [--max 90s]` before the completion sentinel, including fix rounds. The one JSON line is `{block, files: [{file, ticket, status}], done}`; statuses are `done`, `findings`, `pending` or `not_queued` (null ticket). A current file with an earlier ticket gets its changed content enqueued with the normal ticket id after any unseen findings are delivered; the old pending ticket becomes stale when the worker starts it. `done: true` means every owned changed file has a finished ticket or delivered findings, not that reviews approved it: inspect each ticket with `--wait` and address findings. Timeout returns exit 0, `done: false`, `reason: wait_timeout`; wait again. `not_queued` returns `done: false`, `reason: not_queued`; enqueue those files. With no live worker for this run the join first starts it (B826); only a failed start returns exit 3, `status: worker_down`, `done: false` (with `start_error` and `fix`), even when all markers exist: print the FAILED sentinel. Block wait reads workspace scope, queue markers and owned content; it never reviews in process. An unreadable scope, ticket or completion marker refuses (exit 1). The orchestrator must leave the run's scope mirror readable in the workspace.

**Commit watch (B104).** With `review.file_loop: watch` (B104), commit each owned file after its tests are green and continue coding. Watch replaces per-file enqueueing. Before the completion sentinel, including fix rounds, run `forge review-file --wait-block <id> --run <r> [--max 90s]`, inspect finished tickets with `--wait <ticket>`, and fix findings. The worker watches the block worktree HEAD (otherwise repository HEAD) and reads owned content from git objects. A file's first commit is queued at once with the same ticket id as a manual request. Later commits of a file that already has a ticket of this block are held until `--wait-block`. If the last review found problems and the file changed blind, the join does not recheck it. It answers `status: findings` with that ticket and records delivery once. Read the findings with `review-file --wait <ticket>`, fix them, and the next join rechecks the latest content once. A file whose last review approved still queues its latest content at the join. A stopped file is not requeued. Each held file writes one `watch.held {block, file, content_hash}` row per new head. Older pending tickets are still marked `refused`, `reason: superseded`. A running ticket finishes for its old hash, which cannot approve newer bytes; `--wait-block` joins the current ticket per file. `--fresh` refuses a superseded marker; enqueueing that content again removes only its superseded marker so it can run, while a real result stays cached. `queue/watch/<block>.json` stores the last seen commit; missing or unreadable state restarts at `base_sha` with idempotent tickets. A rewound tick queues nothing and drops the last seen commit so the next tick restarts at `base_sha`. A `watch.skipped {block, reason}` row is written once per reason until a healthy head clears the skip reasons: `unreadable_head` (head, tree or objects cannot be read), `not_descendant` (head does not descend from the block base), `rewound` (head no longer descends from the last seen commit), or `unowned_path` (unowned paths are ignored; owned paths still queue). A skip never fails the block. After a `watch.skipped` row, use `forge review-file <path> --block <id> --run <r>` when the file needs a manual review; use `forge review-file <fix file> --block <id> --run <r> --answers <ids> --of <source>` for a fix in another owned file that answers findings. Set watch before starting the worker. With any `review.file_loop` value other than `watch` (`wait`, the default, or `overlap`), the worker does no watch work and runs no git for it.

The brief never mentions `block waive`, `block reopen`, keys, or `~/.code-forge/runs/`. The coder process gets no Jev key (the System 1 model's key, `keys.jev`) and no signer key.

**The close check for the TESTS line (B63b).** The gate reads the LAST `TESTS` line in the segment of the block's last sentinel: after the previous sentinel line of any block (an earlier attempt, or another block in a shared log) and before this one; a line after the sentinel is ignored. Set `context.require_coder_tests: true` in `.code-forge.yml` **before `run start`** to make it a close check: it is read from the run's config snapshot only, never the live file, and `run reload` refuses a change to it (`context.require_coder_tests cannot change mid-run`). With it on, `--report` is required, and `block close` refuses (exit 1, the block stays open, no `block.close` row) with one of the messages below. This check runs before the other close checks and only reads the report, so a refusal here writes no row at all — not even the human waiver row of `--no-require-reviews`:

- `coder report FAILED: context.require_coder_tests needs --report` — no `--report`;
- `coder report FAILED: --report cannot be read`;
- `coder report FAILED: no ===BLOCK <id> COMPLETE=== sentinel` — none for the block, or its last one is FAILED;
- `coder report FAILED: no TESTS line` — none in that sentinel's segment;
- `coder report FAILED: TESTS line malformed: <line>` — a line starts with `TESTS ` but fails the form above; the diagnostic cuts the line to 120 characters;
- `coder report FAILED: TESTS exit=<n>` — `<n>` is not 0.

Waived or external reviews (`--no-require-reviews`, `review.external`) do not lift it: they waive reviews, not tests. A close that passes writes a signed `coder.tests {block, command, exit}` row (the command redacted) under the run lock with the close rows, only when every other check passed — after any `gate.reviews_waived {by: config}` row, just before `block.close`. With the key false or absent the brief still asks for the line, but the gate ignores it and writes no row.

## §4 The file loop, from your side

Each `review-file` ticket is served by the worker `forge run start` launched: tools first (the project's gates on that file — red ⇒ `tools_red`, no model review), then S1 `risk`, then the planned depth (`review.md` §2). You watch the run, not the coder's output: `forge status` (B64a) is the progress check — read-only (no ledger row, never the run lock), every run of this repository that is not ended, newest first, with a blank line between runs, at most 10 lines per run: `run <id> · <status> · <plan|brief> · spent $<x>[ of $<budget>]` (money with 2 decimals; `$<x>+?` when some session has no known price, `$?` when the ledger cannot be read), then per open or in-attempt block `<id> <open|attempt-<n>> <level> · <model or -> · gate <pass|fail|none>[ (<gate>)] · findings <n>` (the gate field is `gate pass`, `gate fail (<gate>)` with the failing gate's name, `gate fail` when no gate was named, or `gate none` when no gate ran; findings = the count of open review findings the close gate would refuse today), `… +<k> more blocks` as the last block line when they do not fit, and `closed <a> · stopped <b>` only when either is non-zero — printed LAST, but it keeps its place in the cap ahead of block lines (block lines are dropped first). No such run: `no active run`, exit 0. `--run <id>` shows one run (ended too); an unknown run exits 1, a usage error exits 2. `--json` prints one line, `{"runs":[…]}`, with every open block (no cap, so `more` is always 0), `unknown_usd_sessions`, and per block `gate: {result, name}` (`name` null for `pass`, for `none` and for an unnamed fail). Use it instead of reading logs or polling the coder's transcript: it never prints transcript or diff text. `forge ledger tail --slug <slug>` shows the rows themselves (`review.plan`, `review.round`, `review.done`). Idle is a wake, never proof; the sentinel is the only completion signal (`adapters/*.md`).

**One fix round per block (B94).** After the coder's first COMPLETE, wait until every `review-file` ticket of the block is answered and the block's tests ran; then send ONE fix message with every failing test (name and first error line) and every open finding (by file and id). The message lists the block test command next to the project build/typecheck command from the context pack's `build` field (for example, `npm run typecheck`). Never one finding or one file at a time. A finding that arrives after that message waits for the next round. In that round the coder fixes, runs both commands, follows the selected file loop on every changed file, and prints its `TESTS` line. In fix rounds, follow the selected loop: `wait` uses `forge review-file` and `--wait`, `overlap` enqueues each green file, and `watch` commits each green file. Both `overlap` and `watch` run `forge review-file --wait-block <id> --run <r>` before the sentinel. The per-file cap still counts per file: one block round is one round for each file it touched (`review.md` §5).

## §5 The block gate is a re-measurement — `forge block close <id> --run <r>`

For a changed owned binary after rebase, an opted-in snapshot (`rebase.approved_binary_sources`
non-empty) and signed active `rebase:accept-identical` grant allow
`forge block rebase <id> --run <r> --accept-identical <file> --source <path-or-ref:path>`.
The bytes must match a configured source file or regular blob on the recorded base branch.
Text and other changed files still need review; a mismatch records no clearance.
The signed `rebase.accepted` row says `by: autopilot`, with the grant id and both SHA-256 hashes.
The owner configures sources before run start; reload and temporary approval cannot change them.


Paths added by `block claim` survive retries: `block open <id> --attempt N` (N > 1)
restores earlier signed claims alongside `--owned`, and `block attempt` keeps them too.
Both print `kept claims: <n>`. Do not claim the same paths again after a retry.

The orchestrator can use `code-forge block land <id> --run <r> --report <file> --transcript <file> [--max <dur>] [--merge] [--no-merge-gate] [--push] [--watch-ci] [--json]`
to join reviews, run changed gates in the recorded block worktree, then run the normal close checks.
The first failure exits 1 and names the step, findings, gate output or close refusal, and the next
command. Human checks must finish before a merge. With `--merge`, a closed block's branch is merged
with `--no-ff` in the clean main checkout on the recorded base branch; the block worktree must also
be clean. Before the real merge, land merges the current base branch HEAD and block branch in a
temporary detached worktree under the run's worktree root and runs the merge gate there. The merge
gate never runs the full suite (B404). It runs the configured gates with the Go test selection
(§5.1), taken from what the merge changed plus the block's tests and owned files. A pass prints
`merge gate: scoped tests passed (<n> files, <reason>, <s>s)`; an empty selection prints
`merge gate: no test selected (<reason>); test gate skipped`. It runs nothing when it can reuse
earlier green evidence for the exact merged tree: `merge gate: reused green full suite on tree <id>`,
or `merge gate: reused green gate on tree <id> (gate_reused)` when the block's own last green gate
ran on a clean tree equal to the merged tree and covered the merge selection (B393). A block on an
older base merges into a new tree, so its merge gate still runs.
A red suite or conflict stops at `merge-gate` with the first ten failing TAP test names (or gate
diagnostics) or conflict files and a `next:` action. Every outcome removes the temporary tree;
a refusal leaves main clean and its HEAD unchanged. `gates.merge_gate` defaults to `true` in
the run config; `false` or `--no-merge-gate` skips the check with a warning.
It never forces or switches branches. Success prints `block <id> landed`; without
`--merge`, it prints `block <id> closed; merge: <cmd>` and a hint that the merge gate runs only
with `--merge`, and leaves the base unchanged. A merge refusal
leaves the block closed; use the displayed next command after correcting the checkout. `--json`
prints one object with `block`, `event` and `merge`, or a refusal with `step`, `reason` and `next`.

`--max` defaults to `30m`; durations also accept seconds (`90s`) and milliseconds (`1500ms`).
Land makes up to three join attempts while a held findings round remains open, all within one
wait budget. Completed findings stop it. An exhausted wait stops at `join` with `wait_timeout`
and prints a `next:` land command with a larger `--max`, preserving the report and transcript.

### §5.1 Go gates, land, rebase, heal and the machine queue (0.22.0)

For test infrastructure changes, `proof red-green` can sign `red_kind: fixture`: modified test files revert to base while added tests stay, assertion RED and tip GREEN prove only the selected tests and called fixture helpers; close verifies current hashes and compile failures never count as RED (B1174). An existing `Test*` function the selected test calls by name (`t.Run("x", TestY)` or `TestY(t)`) counts as a called fixture, so editing its body is covered; an uncalled Test file stays unproven (B1189).

**Changed-test selection (B404, B427).** `forge gates run --run <r> --block <id> --changed` stays
in Go and never runs the full suite. It selects the block's `--tests`, its owned and stem-paired
tests, every test that imports a changed file (a narrow import graph; `gates.import_graph.stop`
names hub files where it stops), and for a `native/` change `test/compat/go.test.mjs` plus the
tests that build or run the native binary. A test command without `{test_files}` gets the
selection appended. An empty selection skips the test gate. The reason is `go_only` or
`import_graph`. `forge gates run --run <r> --block <id> --full` is the only local full suite.
In a Go project, a block's `gates run --changed` runs tests declared in its changed `_test.go`
files, `TestB<id>...` tests and acceptance/`--tests` names or files. Each selected package gets
its own anchored `-run` filter, `-count=1 -trimpath`. If any affected package has no selected
names, use the declared gate with its ordinary changed-package or wrapper scope and no
inherited name filter; a compile-only pass is not test evidence. A wrapper with no selectable
test files fails and asks for explicit tests.
Changed non-Go files select a package when its `//go:embed` patterns match, including internal and external `_test.go` directives, or when they are Go build inputs directly in its directory (`.s`, `.S`, `.sx`, `.c`, `.h`, `.cc`, `.cpp`, `.cxx`, `.hh`, `.hpp`, `.hxx`, `.m`, `.syso`, `.f`, `.F`, `.for`, `.f90`, `.swig`, `.swigcxx`). Files under its `testdata/` select it at any depth; an unembedded sibling `README.md` selects nothing. Named gates select existing tests of those packages and their importers, including through Go wrappers (B1350). A file under `testdata/` that no non-test code embeds, or a file embedded only by `_test.go` directives, selects only its own package, never the importers; the one exception is a package whose `_test.go` files name its path (package-relative, such as `../review/testdata/x_golden.json`, or module-relative) or its `testdata` folder's package-relative path (`../review/testdata`), which is selected too; files embedded by non-test code and build inputs still select all tests of the importers. A changed `.go` file adds its importers to the package scope of `--changed --packages` and land gates; named gates select only its changed and block tests (B1388).
Direct Go vet/build gates also use the selected packages. Wrappers receive the filter as
`CODE_FORGE_TEST_RUN` (`cf-gotest` honors it). In this repository, a direct
`go -C native run ./cmd/cf-gotest <test files...>` also infers names per package
when that variable is unset. Select `_test.go` files with top-level tests;
source-only or helper-only selections refuse instead of running whole packages
(B1026). Explicit `--shards` without `--run` and no-file runs retain their broader scope. The test result and `gate.done` say
`changed tests only (N tests)` in `tests_only`, with `test_names` and `packages` (B1009).
Changes to code-forge CLI flag literals also select the two B801 reference-contract tests,
so add each flag's command-specific meaning before closing the block (B1023).
`--changed --packages` keeps whole-package scope. Land merge gates retain the changed-package
and importer selection (B667, B723b), never reuse a names-only block gate, and a batch land runs
one full `go test ./...` at the end. CI keeps the full gate.

**Fail fast (B392, B363, B418).** Run `forge block ready <id> --run <r> --preflight [--report <file>]`
before a gate: in about a second it lists stale base, open findings, rule breaks and report
blockers, exit 0 `block <id> preflight clean` or exit 1 with the list. `gates run --run --block`
runs the same preflight first (`--no-preflight` skips it). A stale base stops the gate with the fix
`forge block rebase <id> --run <r> --accept-landed`; `--auto-rebase` runs that rebase first,
`--allow-stale-base` gates on the old base with a warning. `lint`, `types` and `format` run before
the test gate; a red one skips the tests with `reason: pre_gate_failed`.

**Close waits for review (B339, B405).** Native `block close` queues a review for each changed owned
file that has none, waits once for all of them (`review.close_wait_s`, default 600), then stops
with `not_approved` or `review_pending`. Close never approves a file itself. `block ready` and
`block close` credit the latest done review-file ticket for the file's current content, so report
ticket lines are optional.

**Rebase replays first (B431).** `forge block rebase <id> --run <r>` runs in Go. When main changed
owned files, it still replays the block's commits. A clean replay moves the base, lists those files
as `upstream_owned` and queues them for review again. Only a real conflict refuses with
`rebase-conflict` and the files: rebase the block worktree by hand (`git rebase <branch>`), resolve,
then run `block rebase` again. For `CHANGELOG.md`, add-only edits on both sides keep both, main's
lines first. Run the gates again after any rebase.

**Closed candidate base refresh (B1360).** After git rebases a closed, not-yet-landed block's
checkout onto main, run `forge block rebase <id> --run <r>` (optional `--head <new-base>`).
The default target is the recorded base branch's tip. The target must be on that branch and
already in the checkout. Reachability proves every commit touching an owned file in the range
has landed. The signed `block.rebase` row names the old/new bases, overlapping `upstream_owned`,
`by: agent` and `reason: landed-on-main`. Those files need a fresh review, including unchanged
bytes; untouched owned files keep their approvals. Main's unowned files no longer enter the
block diff. This needs no owner verb or grant; landed/stopped blocks refuse, and open blocks
keep their existing paths. Re-run the gates before land.

**Batch land (B340, B397).** `forge block land <id> <id>... --run <r>` lands closed blocks in the given
order. A block that would conflict is parked (`block <id> parked: block_rebase_conflict (<files>)`)
and the others go on. Each block is rebased onto the trial merge before it and runs its own changed
gates. One merge gate then runs on the merged trial tree with the selection for the whole batch,
never the full suite. When it fails, land names the first failing block, lands only the blocks
before it and prints `block <id> not landed (after <culprit>)` for the rest.

**Append-only conflicts (B795).** Single and batch land resolve a conflict by themselves when every
file is append-only (`land.auto_resolve`, default on): `CHANGELOG.md` bullets (one `### Kind`
heading per kind, main's lines first), rows of the tables in `land.auto_resolve.tables` (default
`docs/native-engine.md`; a row both sides only added sentences to keeps both, B890) and the
`generated` files land re-generates; the same gates then run. A clean merge or rebase whose `CHANGELOG.md` would repeat a `### Kind` in `[Unreleased]`
folds the repeats into one heading per kind (B813, proven on the real B800 and B877/B870 cases in B936); a repeat left after the fold is refused (B890). A commit the base already has by patch-id (carried from an earlier block) is dropped from the replay (B938).
`block land --merge` runs a merge-tree check before join, gates and close: a conflict land cannot
resolve (any conflict when `land.auto_resolve` is off) refuses with the block still open, prints
the conflicting paths with their kinds and `next: code-forge block rebase <id> --run <run>` (B814).
Any other conflict aborts with main unchanged, prints the files with their kinds and one `next:`
step and writes a `land.conflict` ledger row. Two blocks that both add a `### Fixed` bullet land
in one batch with no human.

**Push and CI watch (B430).** `--push` (a single block needs `--merge` too; a batch does not), or
`land.push: true` in the run-start config, runs `git push origin <base>` from the main checkout
after the merge and prints `pushed <sha> to origin/<base>`. A rejected push keeps the local merge,
stops at step `push`, queues a heal item and exits 1. `--watch-ci` (needs push) starts a detached
`forge ci watch --sha <sha> --run <r>` and returns at once; land never waits for CI. `ci watch`
exits 0 when every run is green, and on a red run names the failing jobs and tests and queues a
heal item of kind `ci`. The last poll wait is cut to `--timeout` before one final check.
A job with no steps and a `not acquired by Runner` annotation is reported as no runner and
started again at most twice. A single runnerless job uses `--job` only if every other non-green
job has completed and started at or after it ended. Several runnerless jobs use `--failed` only
if every other job is green. The watch excludes runnerless log lines only within their own run,
preserving same-named failures in other runs. The watch keeps going and `--json` records
`{run, job, attempt}` in `no_runner_reruns`.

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

A GitHub API rate limit is not a CI result (B448): the watch waits for the
reset (one `ci watch: GitHub API rate limit; retry at HH:MM UTC` line per wait) and, if the retry
is past `--timeout`, exits 4 with `rate limit, gave up` and no heal item. One watch per repo and
commit: a second start says another ci watch is already watching and exits 0.

**Newest base, rebase before CI (B942).** A new block with a worktree and no `--base` or `proof.worktree.base` starts from the newest base branch: `block open` fetches `origin <branch>` and takes the local tip when it contains origin's, or origin's tip (by sha; the local branch never moves) when it contains the local one. A repository without an origin, a detached HEAD or a fetch that fails keeps the local HEAD. Local and origin tips that diverged refuse with `base-diverged` and the `git log --left-right` next step; nothing is recorded. The context pack's git rules and a coder spawned with `--block` say: rebase on the newest base branch just before the CI push. `block ready` lists `stale_base` (fix `code-forge block rebase <id> --run <r> --accept-landed`) while the base branch moved past the block's base.

**Never build on a red base (B920).** Before anything is recorded, `block open` reads the CI of the base a new block builds on (`gh run list --commit <base>`, `--workflow <land.ci_workflow>` when set). With `land.require_ci: github` a red base refuses the open (exit 1, `base <sha8> CI is red (...)`, next `gh run view <id> --log-failed`), and so does a base with no CI run or with CI still running (next `code-forge ci watch --sha <base>`); fix main first or open on a green commit with `--base <sha>`. A red base whose only red jobs are macOS jobs that got no runner, plus the `test-times` failure they cause, counts as green when a valid signed local macOS proof for it exists; without one the refusal also names the `code-forge ci mac-proof` command (B1416). The proof also covers a base whose CI is still running only because macOS jobs wait for a machine (B1418). With the gate off a red base or a base with no run prints a `warning:` line and the open goes on; no `gh` on `PATH`, or a `gh` that cannot answer (no GitHub remote), says nothing. A re-open keeps its worktree's base and is not checked again. `spawn --role coder --run <id> --block <id>` checks the block's recorded base the same way before the coder starts, since the base may have turned red after the open: with the gate on a red, unchecked or still-running base refuses the spawn (exit 1, `spawn: base ...`), with the gate off it warns (B982).

**Red combined tip (B963).** A red batch merge gate queues ONE found fix block (source `land`)
whose brief lists every failing test with its suspect blocks. Fix them all in that block, in one
round; never hand-commit on the combined branch.

**Disk guard (B961).** `block land`, `gates run` and `run start` refuse under
`land.min_free_gb` (default 15 GB) free disk, and trim Go cache files unused for 24 h under twice
that. On the refusal free space (`go clean -cache`, old worktrees); do not lower the key to pass.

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
Land prints `local check <name>: ok|FAIL exit=<n> <seconds>s log=<path>` or one
`local_check` JSON event per command. All commands must pass; a failure or land timeout
stops at `local-checks` with the failed names and logs, leaves main and the remote
unchanged, marks no block landed, and removes the temporary worktree.
This repository runs five macOS shards with `scripts/ci-local.sh` before land.
Shards 1 and 2 split the race set, then run plain tests; shard 5 includes the
other Go packages. CI uses all five on main and `ci-*` pushes and the two race halves on
reduced runs (B1320). Native parts use 3 processes on Linux race and 2 on macOS;
local macOS shards default to 2 (`TEST_PROCESSES=1` lowers it).
See [testing](../../docs/testing.md#run-cmdcode-forge-native-in-shards) for the trial and command (B1321).

**land.after (B960).** Commands in `land.after` run in the main checkout after the merge and
before the push (build, docs stamp); their tracked changes become one commit on main. A failing
command stops the land at step `after`, merge kept, nothing pushed. Each landed block gets one
`block.landed` row (binnacle **Block landed**). Do not run the post-land tail by hand.

**No big files (B986).** A land (step `size`, before the merge) or a push (main, CI branch) of
commits that add a file over `land.max_file_mb` (default 5; `0` off) is refused and names each
file with its size; remove it from the commits or raise the key. Never commit a built binary.

**Require green CI (B765).** `land.require_ci: github` (default `off`) makes `--merge` and a batch
land merge a block only when GitHub CI is green for the block's own tip (`gh run list --commit
<sha>`, `gh` from `PATH`; `land.ci_workflow` limits it to one workflow). No run, a running or red
run, or no `gh` stops at step `ci` with exit 1; nothing is merged or written. **Docs-only tips (B1190).** A tip with no CI run yet, or with runs still going and none red, lands with no CI wait when every commit since its nearest first-parent ancestor with green CI (at most 20 commits back) changes docs files only; land prints `ci: CI for tip <sha8>: docs-only since green base <sha> (<n> commit(s), CI green on the base): <files>`. Docs files are `docs/**` except `docs/reference/`, root `*.md` and `skill/**/*.md` except `skill/scripts/`; a path with a `testdata`, `fixtures`, `golden`, `vendor` or `node_modules` folder never counts. The files must also pass the docs checks CI runs (the B690b no-project-names sweep; for `CHANGELOG.md` the `[Unreleased]` shape and no line added under a released version). Any other file, a failing docs check, a red tip or a red base keeps the rule above. `block open` treats a docs-only base on a green ancestor as green the same way and prints the same note with `base`. B796: a tip with no CI
run is pushed (never forced) to `ci-<block>` or, after a rebase, a new `ci-<block>-<n>` with a draft
PR that replaces and closes the old one (`land.ci_branch_prefix`, `land.ci_remote`); land then waits
for CI on that sha up to `land.ci_wait` (default `30m`, one progress line a minute) and a timeout
refuses with the same land command to resume; red refuses with the failed jobs. A job GitHub never
starts is reported as no runner and started again at most twice under the watch's rule above;
land keeps waiting within `land.ci_wait` (`off` returns a waiting refusal). An SSH push that
fails on auth is retried once over HTTPS with the gh credential helper. After the land the block's
CI PRs are closed. Do not write poll scripts or open replacement PRs by hand. A red run lands only
when every failing test matches a `<block> <regexp>` line of `land.ci_red_list` for a block named in
`CODE_FORGE_CI_RED_BLOCKS`; a block never covers its own red. B910: with the gate on, a batch land
skips a block's local `test` gate when the sha it lands is the sha green CI proved; a rebase that
makes a new sha pushes it to a new CI branch and waits for green CI on it first. The other gates
(lint, types, format) still run. The batch merge gate reuses CI when its tree matches a proved
tip (B980); otherwise it runs its test gate. B803: a batch land waits for CI with no
block lock held: each tip's CI is read before the locks are taken, and a block whose rebase made a
new sha ends the round (the blocks before it land), then waits for CI and lands in the next round.
The CI-stopped block keeps its rebased tip on the landed prefix for the next CI round or a retry;
other unlanded rebases return to their original tips and recorded bases (B1007).
A tip that moves while the land waits is refused at `ci`. B804: a batch lands only a commit green CI
proved; the landed marker records it as `ci_sha`. B979: a single-block `block land --merge` follows
the same rules (test gate skipped on a CI-proved tip, a moved tip refused at `ci`). B980: a batch
merge gate on a tree green CI proved skips its test suite. B805: a block's CI PRs are found past the 200
newest pull requests (a `head:` search whenever that page is full, even when some match). B806: a short
gh network error (timeout, connection reset, EOF, TLS/DNS failure, HTTP 5xx) while land reads CI is
retried with a backoff, 3 tries in all; then land refuses at `ci` with gh's message, `(after 3
tries)` and a `next:` line. B981: `pr create`/`pr close` retry too, after first checking whether
the failed call took effect (no second PR, no second close); a full `head:` search page falls back to
`pr list --head` per exact CI branch name.
`land.regenerate: [sh scripts/cf-release.sh regen-docs]` (B959b) makes a batch land run those
commands once on the combined tip after the merge and before the push, and commit what changed as
one commit on main; a failing command stops the land at `regenerate`, unpushed.
`land.require_main_ci: true` (B962) also refuses while the
newest completed push run of the base branch is red, unless each of its failing tests matches a
known-red line of a named block (the landing fix block may cover it).
Before any of that, `block land` runs the fast checks (B964) on what each block adds: a conflict
marker, an ignored `testdata/`/`fixtures/` file, a new duplicate docs table row, or a new
`[Unreleased]` shape fault in CHANGELOG.md stops the land at `fast-checks` with each problem named.

**Heal queue (B429).** `gates run --run --block`, `block rebase` and `block land` still fail on a
held lock or a transient git error, but also queue the problem and print `heal: queued <id>` as the
last stderr line. Retry with `forge heal run --run <r>` (`--once` for one pass, `--watch` to keep
going); inspect with `forge heal list --run <r>` and `forge heal show <id>`. An item that keeps
failing, or fails for another reason, becomes `needs_coder`: fix the cause, then retry by hand.

**Machine test queue (B352, B354).** Every `gates run` with a test command takes a slot in one
machine-wide FIFO queue: full and changed runs share the big-run lane. Named block gates have
a separate FIFO lane with `max(1, cores/4)` slots, passing big holders and waiters regardless of
load; the memory floor still applies beside any holder (B1009). A waiting
gate prints `queued #k`, and `forge status` shows it under the run. `forge queue` lists holders and
waiters. Wrap any other test command in `forge queue run [--kind full|changed] -- <cmd>` so it waits
its turn too.

Land automatically claims changed files outside the owned set before joining reviews.
`block close --auto-claim` also claims, queues reviews in the block worktree, waits, and
continues only after approval. Each file prints an auto-claim line and gets the same signed
`block claim` row with `auto: true` and reason `auto-claim: changed outside owned files`.
Findings stop the operation. A file owned or claimed by another open block still refuses
`unowned_change`, naming that block, including separate worktrees. `.git/`, `.code-forge/`
and paths outside the repository are never auto-claimed. Plain close keeps refusing
unowned files; manual `block claim` remains available.

To correct an open block's snapshotted clauses, the human uses `code-forge block amend-acceptance <id> --run <r> --acceptance <file> --reason <text>` with a nonblank reason and the same acceptance format as `block open`. Both terminals and confirmation are required, with no `--yes` and no active autopilot grant. Invalid or unchanged lists write nothing; a successful amendment updates the human checks and signs one `block.acceptance_amended` row with both clause-list hashes. Earlier reviews no longer count at close; review requests, block waits and watch ticks queue a fresh review with the new clauses. Coders must never run this human verb.

The human can use `block close <id> --run <r> --decide --reason <text>` to see all waivable findings, unacknowledged agent waivers and acceptable transcript hits in one numbered list, then confirm once. Yes writes the same signed human rows as the individual verbs, with the shared reason for findings and hits, then runs normal close. No writes nothing. Unreviewed or stopped content needing a new review, failed gates, unowned changes and missing proof print `cannot decide here:` and write nothing. Both terminal streams are required; no `--yes`; an active autopilot grant refuses decision close. Coders must leave this step to the human.

`close.require_human: true` in the run snapshot also makes plain close require terminal confirmation. It cannot change through `run reload`. An active `close:routine` grant permits unattended close only with signed approvals for every changed file, a signed green gate row, no waiver rows of any kind and no transcript or accepted hits; otherwise `close-not-routine: <reason>` refuses it. A routine close also signs `autopilot.close {block, grant}`. With the key absent or false, ordinary close retains its existing behavior.

For a block with `human_checks`, a successful close runs all code gates and writes the normal close rows plus `block.awaiting_human_check {block, checks}`, then sets `awaiting_human_check`. It prints each check and the next command: `code-forge block human-pass <id> --run <r> --note "<device check note>" [--proof <dir-or-file>]`. Awaiting blocks are unfinished: no done file or end hook yet, no worktree removal, and `run end` refuses and names them. Both status commands and the report list `awaiting_human_check: [ids]`. The human checks the device, then types that command in their own terminal (both stdin and stdout must be TTYs); there is no `--yes`, and an active autopilot grant refuses it. The note is required. Proof is optional: when supplied, it must name an existing path and is recorded as a string; when omitted, the row records `proof: null`. One signed `block.human_pass {block, note, proof, checks, by: human}` closes the block and emits its normal end signal; `block stop` is the alternative when a check fails. Coders must never run `human-pass`. A block with no human checks closes as before.

With `gates.repeat_new_tests: N` (integer 2..10; absent means off), a passing `gates run --run <r> --block <id>` test gate runs N additional times for only the block's added or changed test files against its base, using a whole `{test_files}` argv item; without that item it prints `repeat_new_tests: skipped (gates.test has no {test_files})`, and without changed tests it does no repeats. A failed repeat makes the gate red with `reason: flaky-test`, the file list and failing output; JSON and signed gate rows carry `repeats: {n, files, failed}`, and the report's forecast section shows the count.

A red `go test` gate (with `gates.rerun_failed` on, the default) reruns only its failed top-level test names, 3 times in one `go test -count=3 -run` call. All pass: the gate passes with a `gates: WARN flaky test ...` line, a `test.flaky` ledger row and a `flaky-test` finding in `~/.code-forge/runs/<run>/findings.jsonl`. Under autopilot, record it with `autopilot found`: it goes to the next-release backlog unless it is customer-breaking (B921). A queued fix should remove the test's dependence on wall time or load. Any rerun failure, more than 3 failed names, a panic or a build failure is a real failure (B798). A `go test -json` gate is read the same way from its events (B893). A `go run` wrapper gate's rerun keeps the build flags (`-timeout 75m`, `-p`) of the `go test` line the wrapper prints (B894). A gate that is not go at all (`make test`) but prints its `go test` line is rerun with `go test` and that line's flags (B988); one that prints no `go test` line is never rerun by name. The command must start the line, optionally after whitespace, one wrapper label (`cf-gotest:`), or shell trace `+`; prose and test failure messages are ignored (B1008). The rerun runs with `-p 2` (unless the gate set `-p`), `-trimpath` for a wrapper, and `GOMAXPROCS=cores/2` when the load is over the core count (B973). Tests set `CODE_FORGE_FLAKY_LOAD=<number>` to fake that load in a `gates run` process (B987); an unset, unreadable, negative or nonfinite value uses the machine probe.

With `gates.ram_tmp: auto` (opt-in; the default is `off` since B940 measured the RAM disk 1.2% slower, 141.08 s vs 139.36 s) the macOS gates run with `TMPDIR` on a RAM disk, `/Volumes/cf-tmp/<run>-<block>-*`, so temp git directories skip the SSD and the file-event log. The engine makes the disk once without sudo and reuses it. A RAM disk error prints one `warn: gates.ram_tmp: ...` line and the gates use the normal `TMPDIR`; it never fails a gate. `gates.ram_tmp: off` (the default) or `CODE_FORGE_RAM_TMP=off` keeps it off; `code-forge doctor` shows the `ram_tmp` row (B924). `code-forge init` writes `gates.ram_tmp` into a new config and keeps a value already set (B939). `gates.ram_tmp_mb` sets the RAM disk size in MB (default 2048, 64 to 65536); `init` writes it too, and a mounted volume keeps its size until `hdiutil detach /Volumes/cf-tmp` (B941).

The one retry is a single `go test -count=3 -run '^(A|B)$' <pkgs>` command that executes
each failed top-level test three times; all three executions must pass.
A run may list at most 3 flaky tests: the gate whose flaky test makes it 4 or more is red, prints `gates: N flaky tests in run <run> (...), more than 3: the gate is red`, writes a `test.flaky_limit` row and shows `flaky_limit` in its JSON; fix the flaky tests first. A later gate with no flaky test stays green (B958).

A flaky test that is the block's own (a test file changed or added since the block's base commit) does not pass on its rerun: the gate is red with `reason: flaky-own-test`, `flaky_own` and `gates: flaky test <name> ... is in the block's own changed tests ... the gate is red`, plus a `test.flaky_own` row. Send it to the coder as a finding: fix the test's root cause (wall time, load, order, shared state) or prove it stable; do not rerun, skip or sleep it. Only flaky tests outside the block's change keep the WARN (B1211).

With `gates.test` configured, `block close` requires a green local `gate.done` row for this run and block, newer than the last rebase. When timestamps allow comparison, the green row must be newer than the last commit touching owned paths after the block base; otherwise any green local row suffices. The history lookup must succeed; only a successful empty log means no later commit. With `land.require_ci: github`, a clean worktree can instead use completed GitHub CI for exact HEAD: the newest run per workflow and event and every job must conclude `success`, and the macOS shard jobs must be present; red runnerless macOS jobs need a valid signed B1345 local proof for that SHA. One exception: in a `push` run of the exact tip on a `ci-*` branch that is green, or red only by jobs that proof covers (B1416), the one job named `reuse` may be completed/skipped, because `ci.yml` runs it only on a push to main (B1407). That proof also covers a push run that is still going only because macOS jobs wait for a machine (B1418). Close signs a `gate.done` CI receipt containing the SHA and run IDs; a later attempt checks GitHub again rather than reusing that receipt as local proof. Any other skipped job, missing, cancelled, failed or running jobs and unreadable or wrong-SHA CI retain `no_green_gates` with the missing reason. Known-red allowances never apply, and close never changes GitHub. Without `land.require_ci: github`, the local gate requirement is unchanged. Waiving reviews does not lift the test gate; the human confirmation and other bypass diagnostics still apply.

`block accept-hit <id> --run <r> --line <n> --transcript <path> --reason <text>` asks the human once for every rule hit on that line and its paired Codex `item.completed` line (same item id), then signs one acceptance per rule and line. Add `--rule <rule-id>` to keep the single-hit behavior.

The coder's report is a claim sheet. The gate reproduces each number in the measurement export (`proof.md` §3), and so do you when you read the report:

| claim | re-measured by |
|---|---|
| only owned paths touched | file set = tracked changes since the base ∪ untracked (not ignored), listed from the repository top level, outside every `.code-forge/` folder at any depth, whatever `.gitignore` says (keep transcripts and reports there; `tree_at_open` never lists them either, B829; a `--transcript` or `--report` path elsewhere in the source tree is a change like any other); each file must be in `owned_files`, unchanged since `block open` recorded the tree (`tree_at_open`; a path unreadable at open or at close never counts as unchanged), owned by another block of the run that is still **open**, or a closed block's file still exactly at the content its gate approved — else `unowned_change <file>` until `forge block claim <id> <path> --run <r>` or the human puts it back (not lifted by `--no-require-reviews`). The gate cannot tell which coder wrote a file an open sibling owns: it passes it to that sibling's gate and prints `WARN block <id>: <file> changed and is owned by open block <other>` for each one — read those lines |
| every file reviewed | file set = owned files changed since the base ∪ owned files with any review row of the block (excluding paths absent from both base and final tree, even if never committed; real deletions and surviving files still require review) (`review.result`/`round`/`approved`/`triage`/`cap`/`late_finding`), an owned entry with no glob covering the paths below it; every path is repo-root-relative (what the worker signs), and an owned entry also matches relative to a workspace in a subdirectory; an empty set refuses `no_changes` (only the owner's `--no-require-reviews`, confirmed at a terminal, lifts it), and an empty diff with review rows WARNs (work committed before `block open`, or in another worktree — open blocks on a base without the work, in the workspace the coder edits). The close prints a `reviewed <path> ticket <id>` line per file the review gate accepts (the `--report` the orchestrator always passes needs none). The gate accepts a changed or new file with a **signed** `review.approved` row for its current content hash that no later review of the same content overrode (a `review.result` with `approved: false`, a `review.round` with findings open, a `review.cap`), or with every finding its review left open waived or answered (`reviewed_by_waiver`): else `not_approved <file> <finding>` per open finding, cleared only by a fix and a fresh approval or a waiver — a critical only by the human's `block waive` — or an architect-ruled disposition to a named successor block |
| tests green | every gate command run once in the export, each exit status read |
| clauses covered | every code clause names ≥ 1 test id; each test exists and passed in this run; `kind: human_check` clauses name no tests and wait for a human after code gates; S1 `scope` on the hunks outside the named tests says `false` |
| test count | the filtered run's delta equals the new tests' own count |
| line and case forecast | `git diff --stat` net lines against `--lines`: > 1.25 × ⇒ stop (`===BLOCK <id> FAILED: forecast exceeded, split plan <id>a/<id>b===`); cases > 1.5 × forecast ⇒ a `forecast.cases_exceeded` WARN row, never a stop |
| no rule break | the transcript grep for forbidden verbs and paths (`--transcript <file>`, else the run record's log); a missing transcript ⇒ a signed `gate.transcript_missing` row and a WARN, never silence |
| high tier proven | every changed high-tier file (`proof.md` §1) has a signed, proven red→green row with `red_kind: assertion` for this block whose `covers` names it (light tier: optional), else `unproven <file>`; only the human's `block waive <id> proof --file <path>` clears it |
| rows genuine | the MAC of every gate-relevant row verifies; the live worker matches the pinned pid (a `worker.down` line names the last `worker.exit` reason; fix `forge run start --add-worker --run <r>`, B884); `forge run status --run <r>` gives `worker_live` and `workers` (`pid`, `alive`, `started_at` per pin) from the same probe, and `forge status` / `forge doctor` (`run-worker` row) print `run <r>: no live worker; fix: forge run start --add-worker --run <r>` when no pin runs (B885); `worker_pinned` only says a pin is recorded |
| nothing left open | no unruled `late_findings` (a ruling clears only a warning or nit ruled `nit`; a critical late finding needs the human's waiver); no stopped file: every stop (`review_cap`, `l3_patch_exhausted`, `split_required`, …) writes a `review.cap` row, and the file holds the close until a signed approval of its current content comes after that row, or every open finding is waived or answered (then it closes with a `gate.review_waived_all` row) |

`forge block close <id> --run <r> --remove-worktree` (B62a, worktree isolation only) removes the block's worktree after a successful close. It runs `git worktree remove` without `--force` and keeps the branch.
- Success prints `block <id> worktree removed: <path> (branch <branch> kept)` and writes a signed `worktree.removed` row.
- A tree with modified or untracked files prints `block <id> worktree NOT removed: <reason> …` and writes `worktree.remove_failed`. The command exits 1, but the block stays closed.

Without the flag the tree stays. On a block without a worktree the flag is a usage error (exit 2). The flag is forbidden to coders: only you remove a tree.

After close, if the base moved, run `code-forge block rebase <id> --run <r>` before the fast-forward merge.

**When a file stops** (`review_cap`, `l3_patch_exhausted`, `split_required`, …), the block cannot close. The stop's `exits` name the ways out. Take them in this order; `review.md` §5 gives each one's rules and refusals:

1. **Fix, then `block reopen`.** When the fix belongs in the stopped file, have it fixed. Then print the exact command, `forge block reopen <id> --file <path> --run <r> --reason <text>` with the human's reason, and the human runs it in their own terminal, exactly like `block waive`. For this comparison, `block waive` means its human path. Never run it yourself, and never for a coder (it is on the coder forbidden list). After it, send the coder's `review-file` again: the next round is a full round 1 when the content differs from what the stop reviewed; on the stop's own content the stop repeats. For known stop content, `reopen-same-content` means the content is still what the stop reviewed: offer the waive instead. A legacy stop with unknown content accepts a current hash without a verified `review.round` of this run/block/file and records `from_hash: null`. If that hash already has such a round, change the file and reopen, or the owner can use `block close --no-require-reviews`; waivers at an old hash cannot clear the current one.
2. **`review-file --answers`.** Use it when the fix belongs in another owned file (a missing test, say). The coder fixes it there and runs `forge review-file <that file> --block <id> --run <r> --answers <ids> --of <source>`. A fresh reviewer judges the fix. It needs no human step.
3. **`block waive`.** Use `forge block waive <id> <finding-id> --run <r> --file <path> --reason <text>` per finding. The rule below sets who may run it and when `--yes` is allowed. A file whose findings are all waived or answered closes with a signed `gate.review_waived_all` row.
4. **Re-decompose.** The human decides, and the architect plans new blocks.

**`block waive` and `block reopen` (B80).** The orchestrator prints the command for the human paths of `block reopen` and `block waive`. The orchestrator may run `block reopen --yes` with evidence and agreement from a fresh judge, at most once per block and file in a run. The orchestrator may run `block waive --yes` only for a recorded warning or nit finding with evidence and agreement from a fresh judge. A coder never runs either verb. The orchestrator never runs the human paths and never answers their prompt (not through a pseudo-terminal either); the human runs them in their own terminal. The human paths ask for a yes at a terminal. Without a terminal they exit 2 and record nothing. For `block reopen` without `--yes`, the message is `block reopen needs the human at a terminal to confirm; nothing was recorded (--yes works only with evidence and agreement from a fresh judge)`. Without `--yes` and with no terminal, `block waive` prints `block waive needs the human at a terminal to confirm; nothing was recorded (--yes works only for a recorded warning or nit finding, with evidence)`. An autopilot grant does not change the human paths. The delegate waives through `forge autopilot waive`. The prompt checks only that stdin and stdout are terminals; a pseudo-terminal passes it, so it does not prove a human (`security.md` §3).

`block attempt` never resets review state: it only raises the attempt counter, and a stopped file stays stopped. Use `review-file --fresh` only after a result that never counted (`stale`, `unavailable`, round-1 `split_required`, or `refused` with `other-run`, `context-unreadable` or `worktree-*`); it never re-runs a counted round. A missing state file needs no exit: the worker first rebuilds it from its ledger anchor (`review.state_restored`). Only a state whose anchor has no `state_body` is `lost` (`review-state-lost`); that one needs the human's `block reopen`, on its current content. A `review-state-tampered` file has none of these exits: only the owner's `block close --no-require-reviews` gets past it.

A cached round-1 `split_required` ran no session and counted no round (B110). Plain `review-file` re-queues it with `retry: true`, and `--fresh` re-queues it too, with the same ticket id. After a budget change and `run reload`, the worker uses the live config. If the budget is still too small, it returns `split_required` again without a session. A recheck stop (`status: stopped`, `stopped: split_required`) keeps its `review.cap` row and still needs `block reopen` or `block waive`; plain review returns the cached stop and `--fresh` refuses `fresh-needs-reopen`.

`--no-require-reviews` is the human's way out, written as its own audit row. The human runs it themselves at a terminal: it asks for a yes, has no `--yes`, exits 2 unless stdin and stdout are both terminals, lifts `no_changes` and is refused while an autopilot grant is active — so never run it for them; tell them the command when they say so in chat. The owner's other way out is `review.external` in the config before `run start` (`review.md` §1): the gate then skips the review rows and the report's ticket ids and writes `gate.reviews_waived {by: config}`; every other check, `no_changes` included, still applies. A finding counts only under the gate's own configuration; a tautology (an expected value computed by the code under test) is a finding. Reproduce disclosures: a coder that reports its own rule break did the hard part.

## §6 Budget — the stop is the feature (R6)

`budget.block_lines` and `budget.block_cases` bind the plan; the gate's 1.25 × stop binds the block. A coder that overruns and stops before expanding did the right thing: never compress or defer coverage to fit. One raise per run, by the human, logged; a second overrun in the same run re-decomposes at the architect level. **Autopilot:** a budget raise is never delegated, and neither is `--no-require-reviews` or a merge (`autopilot.md` §5). A post-acceptance ruling that adds required lines re-baselines the cap at ruling time, priced from the assertions it orders; a STOP defined mid-turn binds from the coder's next reported boundary. A coder never trims to fit; landing exactly on a cap is a tell that is checked. Review tokens count toward `budget.block_tokens_soft` / `budget.block_tokens_hard` (`review.md` §7).

## §7 The PR contract — a draft PR only after independent review

Both `autonomy` keys default to false. Whatever they say, a block's branch is handed back, pushed or put in a PR only when conditions (1)–(4) below hold; the orchestrator pushes only a branch that meets them. **Push off** (`autonomy.coder_may_push` false or absent): the coder never pushes and never opens a PR. It commits on its block branch and hands the branch back with the evidence of (1)–(4) and the claim sheet in its hand-back report; the orchestrator (or the human) pushes and opens the draft PR with the acceptance verbatim plus the claim sheet. **Push on, draft PR off** (`autonomy.coder_may_open_draft_pr` false or absent): when (1)–(4) hold and its commit meets the commit part of (5) the coder may push its block branch, and its evidence goes in the hand-back report (claim sheet), not in a PR body; it opens no PR. The orchestrator (or the human) opens the draft PR from the pushed branch with the acceptance verbatim plus the claim sheet. **Both on:** a coder may commit, push and open a **draft** PR on its own when all five hold, each pasted as evidence in the PR body: (1) facts diff delivered and no STOP tripped; (2) the block filter and regression anchors green in one run; formatter, static analysis, safe-edit and invariants clean; (3) red→green rows for every new test (`proof.md` §2); (4) every changed file carries a signed `review.approved` row — a stub, a timeout or `review.unavailable` forbids the push; (5) the commit is path-scoped to owned files, in house style, with trailers per `commit.trailers`, and the PR body carries the acceptance verbatim plus the claim sheet. A coder may not mark the PR ready, merge, dismiss a finding, raise a cap or push after a failed review. A GO carries a checksum (plan file, revision, line count) that the coder echoes back; unsent text in a coder's input box is never an instruction. Whoever pushed, re-measurement then runs on the pushed sha; the orchestrator marks ready; the human merges — at most `wip.ready_prs` at a time.

**An outside review of the PR (B66).** When a reviewer outside code-forge (the `review.external` reviewer, a person, a CI review bot) has finished with a PR, record its rounds and findings: `forge ledger outside-review --run <r> --pr <n> --rounds <n> --findings <n> [--link <url>] [--block <id>]...` — name every block the PR carries (`ledger.md` §4). A later call for the same PR replaces the earlier one in `forge report`, whose `outside_review` section sets the rounds next to code-forge's cost for those blocks.

`report --slug <s>`, `ledger tail --slug <s>` and `ledger calibration --slug <s>` exit 1 when the ledger file is absent, naming the slug and sorted known slugs (rotations counted once, or `none`). An existing empty ledger succeeds with its empty output.

**A finding dispositioned out of the block:** only the architect may rule it, and only when severity is warning or lower, every fix site lies outside the owned paths, no shipped UI or API reaches the failure path after merge, and a **named successor block** carries the failure path as its opening clause. The verdict stays recorded; a disposition without a successor clause is a dismissal, and dismissals do not exist.

## §8 Definition of Done (per block)

1. `owned_files` untouched outside the set (`git status` read, not quoted).
2. The block's test command green, case count read from the runner and written to the block record.
3. Type check and lint green under the project's gates.
4. Every changed or new file reviewed by a fresh L2 session and converged under the convergence rule (≤ `review.max_rounds_per_file`, or a human decision on record).
5. Red→green rows for every new test; proof rows per tier (`proof.md`). A test that is not a `node:test` file (PHPUnit, Pest, pytest, Swift) is proven through the `proof.runners` entry the owner set before the run (`proof.md` §2): `forge proof red-green <id> --run <r> --test <file>::<case>`, with the case as the runner itself names it. The `::<case>` is needed only when the runner's argv has `{test_filter}`. Without `{test_filter}`, a case only labels the proof: `{test_id}` becomes `<file>::<case>`, and `{test_file}` still runs the whole file. A coder never edits `proof.runners`.
6. Forecast vs actual (cases and lines) recorded; misses attributed (architect-added scope vs coder under-forecast) — a finished green block is accepted and recorded either way.
7. One commit for the block; the draft PR (when the project uses PRs) carries the evidence.
8. Every artifact that proves something is committed, not left in a scratch dir; no claim shipped that the evidence does not carry.

<!-- B1011 -->
Evidence passes require the owner's opt-in `human_check.autopilot` section before
`run start`; the entire section is frozen and `run reload` refuses changes.
Defaults: `enabled: false`, `require_proof: true`, `proof_dirs: []`,
`exclude_waits_for: []`, `require_separate_prover: true`. Enabling requires a
non-empty list of proof roots; v1 refuses `require_proof: false`.
Human-check clauses may set `approval: design|device` (only on `kind: human_check`).
Design approvals remain owner-only. See [the opt-in example](../../examples/autopass.yml).

For evidence passes after code close, the orchestrator uses
`forge block auto-pass <id> --run <r> --proof <file> --note <text> [--clause C<n>]…`
under `human-pass:evidence`. Preview with `--dry-run` first. It checks the frozen
opt-in, active signed scoped grant, proof/header/evidence, separate prover,
green gate row, current signed approvals, no findings/current-grant waivers/hits,
and a nonblank control-free note, again under the run lock. Only the last check
cleared closes the block and emits its done/hook; partial passes stay awaiting.
`approval: design` and excluded waits_for are always owner-only. Unmarked D-prefixed
blocks and design/diseño/board/tablero/mock clauses need explicit `approval: device`
to pass automatically. The coder never runs `human-pass`.

Owner revocation: `code-forge run human-checks reopen --run <r> --block <id> [--clause C<n>] --note "<reason>" [--json]` revokes signed autopilot clause passes (all passed clauses when omitted). It requires an active run, TTY confirmation and no active grant, with no `--yes`. An unlanded closed block returns to `awaiting_human_check`; landed blocks stay closed but their checks reopen, so stop or fix the block. A later verified clear can resolve the check again. Never run reopen for the owner.

If the combine already contains a block commit before its lane run closes, run `forge block close <id> --run <r> --landed <full-sha>`. The commit subject must begin with the block id, all changed paths must be owned, and ancestry must prove it reached `refs/heads/main` or the root’s selected combine HEAD (with a merge introducing the commit through a non-first parent) in another worktree of the same repository. The root selects that target by invoking close from the combine worktree. The lane’s own run workspace, block worktree and recorded `base_branch` cannot establish combine landing. Close accepts merge commits and measures against the first parent, which must descend from the block base; all changes against that parent, including conflict resolutions, must be owned and reviewed. It measures the commit in a private clone and keeps the ordinary evidence and human-check gates. It records `landed_sha`; later combine edits do not invalidate the original review hashes. Use `--dry-run` to inspect blockers first.

Before combining lane entries, keep one `[Unreleased]` bullet per block ID across all kinds. The merge driver and release checks flag duplicate leading IDs or trailing block tags and name both lines (B1018); reconcile the wording into one entry. Identical bullets folded by the driver remain one. A real driver refusal is preserved instead of falling back to plain union.

The CHANGELOG union driver keeps additions from lanes based before a release in `[Unreleased]`; it matches complete entries, including continuation lines, when identifying shipped entries (B1021).

`regen-docs` records command summaries, examples and init goldens before generating
the command and config references; one write pass is sufficient before `--check` (B1022).

**Skill paths (B1033).** `context.skills` lists exact repository-relative `SKILL.md` paths or globs. Exact paths always apply; glob candidates use owned-file stack rules ([details](../../docs/coder-inputs.md#skill-paths-b1033)). Missing paths and escaping symlinks are context errors. Packs sort and deduplicate paths without reading skill contents. Paths count toward the existing `max_lines`; after any what's-new section, lessons cut first. If the fixed header plus skill paths cannot fit, the pack refuses instead of increasing its cap.

For architecture machine rules, run `code-forge gates precommit` before review
and commit. The context pack lists the exact command and hard check ids. Fix
failures: auth, money, tenant and migration checks cannot be waived by agents.
Close checks current content again; the ordinary gates also enforce these rules
through any block-kind selection.

Memory selection is refreshed before warm-pack reuse. A lesson or memory config
change invalidates the pack; reused packs still contribute to `memory audit`.

Repeated papercuts become memory lessons only after the recorded fix block
closes. Keep the FOUND evidence and fix text so capture can retain provenance.

When a run has facts with Specs, send the pack's facts/source pointers, hashes
and S# ids with the brief even for a trivial or automatically chosen brief run.
Rebuild facts if a source hash changes. No-Spec brief runs keep the old checks.

**Machine memory admission (B1109).** `cf-gotest` and `cf-redgreen` take a
machine queue slot before compiling; children keep the held marker so nested
gates do not deadlock. On macOS, swap above 80% or physical compressor usage
above 25% of RAM admits only a lone queued compile. New coder sessions wait for
that same pressure to clear (`caps.coders` remains the ceiling), except a lone
one: when macOS reports normal pressure and no other code-forge coder is alive on
the machine, it starts at once (B1399). The check is a lock each coder session
holds in `~/.code-forge/queue/coder.lock`; never delete it. It does not see
harness subagents, coders of an older code-forge, or coders started with the queue
off or at an unknown level. If the check fails, the limits stay. The wait line and
the refusal name the pressure level and say if another coder is running. A foreground
coder waits within its session timeout and repeats the reason every 30 seconds.
`spawn --background` waits at most 20 seconds (or its shorter `--timeout`); if
memory is still short it starts nothing and exits 1 with the readings and a
`next:` line: free memory, then run the same command again. Explicit queue-off or already-admitted children bypass admission.
For this repository, `types` uses `cf-gotest --vet {changed_files}`: selected Go
packages only, no full-module vet. `--vet` without files refuses; a selection
without Go files does nothing. Customer `init` defaults are unchanged: retain
stack-detected vet until the project config supplies a scoped wrapper.

An empty scoped gate selection is a passing no-op recorded as `no tests selected
for <gate>: skipped`; this applies to test files, changed files and test names
after runner filtering, while explicit full gates retain their full command.

Worker test fixtures must register cleanup before launch, stop and wait for their own workers, and assert none survive under the fixture HOME or binary path even when registry files are absent; a reused run id never grants ownership.
