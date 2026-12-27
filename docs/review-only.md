# Review only

`code-forge review` runs code-forge's review engine on changes you already have: your branch, your
uncommitted work, or a few files. It writes no code, runs no proof and closes no block. You get a
verdict per file, a fix list, and an exit code you can use in CI.

```text
code-forge review
```

## When to use it

- You (or another tool) wrote the code, and you want a second, independent review before you open a
  pull request.
- You want the same review a code-forge block gets (fresh closed-book sessions, depth by risk,
  a stub guard that never counts an empty answer as approval) without planning or coding through
  code-forge.
- You want a review step in CI that fails the job when a file has findings.

Use the full pipeline (`/code-forge plan|harden|code`) when you want code-forge to write the code
too. See [how-it-works.md](how-it-works.md).

## Before the first run

1. `code-forge init` in the repository, so `.code-forge.yml` exists at its root. `review` refuses
   to start without it (exit 2).
2. `code-forge doctor --quick` passes. The reviewer sessions use the providers and keys the config
   names, the same as a normal run. L2 (the reviewers) and L3 (the judge) need an anthropic or xai
   model: Codex always has a shell, so an openai L2 or L3 is refused and every file comes back
   `unavailable` (see [getting-started.md](getting-started.md#codex-and-closed-book-roles)).
3. `.code-forge/` is in `.gitignore`. `init` and `upgrade` add the line. `review` writes its review
   queue, review results and a run mirror there (see [What it writes](#what-it-writes)). Without
   the line, the run start under `review` refuses (exit 1) and prints the fix.

## The command

```text
code-forge review [--base <ref>] [--files <path…>] [--acceptance <file> | --intent "<text>"]
                  [--run <id>] [--max <seconds>] [--json] [--keep-run]
```

| Flag | Default | What it does |
|---|---|---|
| `--base <ref>` | the merge base of HEAD and the default branch | the commit the diff is taken against. The default branch is `origin/HEAD`'s branch, else `main`, else `master`. On the default branch itself the base is HEAD, so only uncommitted work is reviewed |
| `--files <path…>` | every changed file | review only these paths, given relative to the current directory. A path that is absolute, has a `..` segment, leaves the repository, is a symlink or sits under `.git/` or `.code-forge/` is refused before anything starts (exit 2) |
| `--intent "<text>"` | none | what the change is meant to do. It becomes the review's one acceptance clause, which every reviewer reads |
| `--acceptance <file>` | none | a YAML or JSON list of `{clause, tests}`, the same format `block open` takes. Used as given |
| `--run <id>` | a new run id | the run to use. An active run with that id is reused and left running; otherwise a new run starts with that id |
| `--max <seconds>` | `900` | ONE deadline for the whole run, not per file. Files that are not done when it passes are reported as `stopped: timeout` |
| `--json` | off | print one JSON document instead of the text summary |
| `--keep-run` | off | do not end the run (and its worker) afterwards. Reuse it with `--run <id>`; end it with `code-forge run end --run <id>` |

With neither `--intent` nor `--acceptance`, the clause is: "Review for correctness, security and
test quality; no intent was stated." The clauses reach every reviewer: each review packet carries
them under "Acceptance clauses", next to the file and its diff, so the reviewer judges the change
against what it is meant to do. Long clause lists are cut to fit the packet budget, with a marker.

### Which files

By default: every file in `git diff --name-only <base>` (committed, staged and unstaged changes
against the working tree), plus untracked files that git does not ignore. These are skipped, and
each skip is named on stderr:

- deleted files, binary files (a NUL byte in the first 8000 bytes), symlinks;
- secret-like names (`.env*`, `*.pem`, `*.key`, `*.p12`, `id_rsa*`, `credentials*`): never sent to
  a reviewer;
- code-forge's own state: `.code-forge/` and, when the files are found for you, `.code-forge.yml`.
- files matching `review.exclude`, named as `skipped <file> (review.exclude <rule>)`.

Excluded files appear in JSON `skipped` with their reason, outside `files` and its
totals. They do not fail the review, including staged and pre-push reviews.
Other missing-ticket answers remain `unavailable` and fail the review.

No file left means `nothing to review` and exit 0. Nothing is started.

Non-UTF-8 text is reviewed normally. Its packet includes an encoding notice and
shows each invalid byte as a hex escape such as `\xff`; literal backslashes are
doubled so they cannot be confused with escaped bytes. Valid Unicode and line
numbers are preserved. The signed verdict hashes the real file bytes, and the
fix loop preserves those bytes across rechecks. UTF-8 packets are unchanged;
binary exclusions and packet size budgets still apply.

A file you name with `--files` must have a change against `--base` in this tree (git lists it in
`git diff --name-only <base>` or as untracked). If one does not, `review` prints
`review: not reviewed: these files have no change against --base <sha> in this tree: <files>` and
exits 1 before anything starts: a reviewer would have nothing to read, so it is never a pass.

### In a git worktree

Run `review` in a linked git worktree (`git worktree add`) and it reviews that worktree's files
against `--base`. The run, its worker, the review queue and the results all live in the
worktree's own `.code-forge/`. The same holds for a run you start yourself with
`code-forge run start --cwd .` in the worktree: `review --run <id>` and `review-file --run <id>`
find that run's worker there. The rule is one root: the review queue of a run is at the top of the
run's workspace (the directory `run start` was given). A run started in the main tree, including
one whose blocks code-forge gave their own worktrees, keeps its queue in the main tree. The whole block flow follows the same rule: `block open`, `review-file`,
`review-file --wait-block` and `block close` (and `block close --dry-run`) of a run started in a
linked worktree work there; only a run of another repository or worktree is refused as
`other-workspace`.

With `proof.isolation: worktree` in `.code-forge.yml`, `review` and `review --staged` still
review the content in front of them: plain `review` reads the working tree and `review --staged`
reads the staged content. Their review-only block gets no block worktree and no
`forge/<run>/<block>` branch, so nothing is left behind when the review ends, also when it fails.
Only coder blocks (`block open` in a run) get their own worktree, and their reviews read that
worktree (B1222).

### One file at a time: `review-file`

Inside a run you started yourself (`run start`, `block open`), queue one file and wait for it:

| Command | What it does |
|---|---|
| `code-forge review-file <path> --block <id> --run <r>` | queues a review of the file; a cached result of the same content comes back at once |
| `code-forge review-file <path> --block <id> --run <r> --fresh` | queues a new review even when a cached result exists (a `split_required` retry, or a reverted substitute approval) |
| `code-forge review-file --wait <ticket> [--max 90s]` | waits for one ticket |
| `code-forge review-file --wait-block <id> --run <r> [--max 90s]` | waits for every owned file of the block |

`--wait-block` needs a block of the run. An unknown block id is refused, exit 1, with
`unknown-block`: `block <id> is not a block of run <r>`, and the fix: open it with
`code-forge block open <id> --run <r> …` (or let `code-forge review` open one), and list the run's
blocks with `code-forge run status --run <r>`. A run with no record in this repository is
refused with `unknown-run` and the `run start` command to start it here. How many files the
worker reviews at once is `review.parallel_tickets` (see [Speed](#speed)).

## Examples

Review your branch against `main` (run it on the branch):

```text
code-forge review
```

Review only uncommitted work. On the default branch that is what `review` does by itself; on another
branch, point the base at HEAD:

```text
code-forge review --base HEAD
```

Review only some files:

```text
code-forge review --files src/billing/invoice.ts src/billing/tax.ts
```

Say what the change is for:

```text
code-forge review --intent "Invoices round tax per line, not per total"
```

Use your own acceptance clauses:

```text
code-forge review --acceptance plans/tax-rounding.acceptance.yml
```

In CI, fail the job when any file is not approved, and keep the JSON for the job log:

```text
code-forge review --base origin/main --json > review.json
```

## Output

One line per file, then the fix list for every file that is not approved, then the totals:

```text
src/billing/invoice.ts  approved
src/billing/tax.ts      1 finding

fix list: src/billing/tax.ts
  F1 · warning · lines 42-44
    claim: rounding happens after the sum, so line totals drift by a cent
    fix:   round each line before adding it

totals: 2 files · 1 approved · 1 with findings (1 finding) · 0 stopped · 0 unavailable
```

A file line is one of:

| Line | Meaning |
|---|---|
| `approved` | the review converged with no blocking finding; a signed `review.approved` row is in the ledger |
| `N findings` | the reviewer raised findings that must be fixed; they are in the fix list |
| `stopped: <reason>` | the review stopped: `timeout` (`--max` passed), `split_required` (the diff alone is over the packet budget), or a fix-loop stop |
| `unavailable: <reason>` | no valid review came back (the provider failed, the answer failed the stub guard, the worker was down). Never approval |
| `unchanged` | the worker found no change against the base, so no reviewer read the file. Not reviewed: `ok` is false and the exit code is 1 |

`--json` prints one line: `{ok, base, base_from, run, block, files, skipped, totals}`. Each entry of
`files` is `{file, result, reason, findings}`, where `result` is `approved`, `findings`,
`stopped`, `unavailable` or `unchanged`, and each finding is `{id, severity, lines, claim, fix}`.

### Exit codes

| Code | When |
|---|---|
| `0` | every file is approved by a review of this run, or there is nothing to review |
| `1` | any file has findings, or is stopped, unavailable, unchanged (not reviewed) or timed out; a named file has no change against `--base`; or the run could not start |
| `2` | a usage error, not a git repository, a bad `--base`, a refused `--files` path, or no `.code-forge.yml` |

## What it does

1. Starts a run (`run start`), which launches the review worker. A repository has one live worker.
   When another `review` holds it, this one prints `waiting for review run <r> to end` and starts
   when that review ends, up to `--max` (B997). It also waits when the other worker starts
   between the check and the launch (B1225). A worker of another run, such as a lane's run,
   refuses at once: review inside it with `--run <that run>`, or end it first.
2. Opens one block, `R-<timestamp>`, at level `L2`, with the base sha, the file list as its owned
   files, and the acceptance clause.
3. Queues every file (`review-file`), then waits for all of them together under one deadline (`--max`). Each result is printed on stderr as soon as it finishes.
4. Prints the summary, in file order.
5. Stops the block (`block stop`) and ends the run (`run end`), which stops the worker.

Step 5 always runs: after an error, after a timeout, and on Ctrl-C or SIGTERM. No worker is left
behind. With `--keep-run` the block is still stopped, but the run and its worker stay up.

## What it does not do

- It writes no code and applies no fix. Fix the findings yourself, then run `review` again. Each run
  is a new round 1, so the whole file is reviewed again, not only your fix.
- It runs no proof: no measurement export, no gates, no red→green.
- It never closes a block. The review's block always ends `stopped`, never `closed`.
- It does not post comments to a pull request.

## What it writes

| Place | What |
|---|---|
| `.code-forge/` in the repository | the review queue, the signed review results, the run mirror. Add it to `.gitignore` |
| `~/.code-forge/runs/<run>.json`, `.key` | the run record and its signing key |
| `~/.code-forge/ledger/<slug>.jsonl` | the ledger rows: `review.plan`, `review.round`, `review.approved`, … |
| the temp root | the generated acceptance file (removed when `review` ends) and the worker's run root with the reviewers' empty working directories (swept by the next `run start`) |

Nothing else in your working tree changes.

## Cost

Review depth follows risk, per file, the same as in a block:

| Risk | Sessions |
|---|---|
| below 1 | one L2 `quick` review |
| 1 to below 2 | one L2 `full` review |
| 2 or more | two blind L2 reviews plus an L3 judge |
| `review.multimodel: true` | for a file above `review.single_reviewer_max_risk` (default 1): one L2 review per provider plus an L3 judge from a third provider. Files at or below it keep the rows above. When every reviewed file is docs (`.md` and similar), there is no multimodel review unless `review.multimodel_for_docs` is on |

Without a Jev key the risk comes from rules: a `proof.tiers.high.paths` match is 3, a path with
`migration`, `policy` or `middleware` in it is 2, more than 200 added lines is 1, anything else is
0. So most small files cost one L2 session each, and a file on a high path costs three sessions.
To keep a run cheap, pass `--files` with the files that matter. `code-forge report --slug <slug>`
shows the cost afterwards, and `budget.usd` in `.code-forge.yml` caps it: once the run reaches it,
no new session starts and the files left are reported `unavailable: budget`.

A reviewer session that hangs is killed after `review.session_timeout_s` (default 300 seconds) and
started once more. A timeout counts as a broken result, like an answer that fails the schema;
the two are counted together for the same packet, level and role, so one of each is enough. At
the second broken result, the file's second level is tried once in the same run:
`review.second_levels.<level>`, or for a routed file the rule's `second` (an L2 rule's `second`
does not apply in consensus mode, and consensus mode never tries). `budget.usd` refuses the
second-level try like any session. Without a second level, a second timeout makes the file
`unavailable: timeout`, as does a timeout after a schema miss once its same-model retry times out
too. Old timeout notes without the packet's hash, unsigned notes and the second level's own notes
are read but never count. `--max` is the outer limit for the whole run.

For big files, `review.routes` sets another model and timeout by
line count: a rule `{min_lines: 400, model: <id>, session_timeout_s: 900}` sends the reviewers of
every file of 400 lines or more to that model with a 900-second timeout, and leaves smaller files as they are.
`min_lines` and `model` are required. A rule's level decides which sessions it changes: an L2
rule (`level: L2`, the default) changes only the reviewers' model, and in consensus mode only
slot A — slot B stays `review.second_levels.L2`; an L3 rule (`level: L3`) changes only the
judge's model. The count is the file's lines at the reviewed state (the bytes in the review
packet): its newline bytes, plus one for a last line with no newline. A deleted file is never
routed. Rules compete only within their level: among the rules of one level, the largest
`min_lines` at or under the count wins. Two rules with the same level and the same `min_lines`
are refused (`review-routes-invalid`). A rule with no `provider` runs on the top-level
`provider` (the rule replaces the level entry, so the level's own `provider` is not inherited),
and validation checks it with that same provider; with no `effort` or `fallback` it has none.
The timeout is one value for every session of the file: the largest `session_timeout_s` among
the matched rules that set one (a matched rule without one is left out of that max), else the
timeout above. A rule's `second` replaces `review.second_levels` for its level, except for an
L2 rule in consensus mode. Each routed file gets a signed `review.route` row; its `second_model`
is the rule's `second` model when that second is used, else null — always null for an L2 rule
in consensus mode, because the consensus second reviewer (slot B) stays
`review.second_levels.L2` and is not the rule's.

## Speed

The worker reviews several files at once. `review.parallel_tickets` (1 to 16, default 6, clamped to the native process cap with a floor of two) sets how
many. Each result prints on stderr when it finishes, so you see progress while the rest run. The
final table stays in file order.

- The same file is never reviewed twice at once.
- Each provider has a session limit, `review.provider_concurrency` (defaults: anthropic 4,
  openai 2, xai 2). A session waits for a free slot.
- A rate-limited session waits about 2 seconds, then about 6, and tries again.
- `budget.usd` still holds when sessions run together: each one reserves its estimated cost
  before it starts.

Set `review.parallel_tickets: 1` to review one file at a time. `code-forge doctor` shows the
effective numbers in its `review concurrency` row.

Native processes start with at most four cores or half the cores, never fewer than two. Set
`runtime.max_procs` to a positive integer to use that many cores, capped at NumCPU;
`0` or an absent key selects auto. An explicit `GOMAXPROCS` environment variable
always wins. The setting applies when a command reads its config (including
review and hooks), and worker serve applies its frozen run config. No extra
config read is needed, so commands that do not load config keep the startup cap.
External tools retain their own settings. `doctor` reports GOMAXPROCS, the cap,
core count, and the clamped ticket count (with a floor of two unless
`review.parallel_tickets: 1` is explicit) in `review concurrency`.

Worker serve, background hook audits and deferred hook reviews lower CPU priority
with nice at least 10 on Darwin and Linux, without Darwin background I/O
throttling, so reviews that a gate waits for can make progress under load. Foreground
commands retain normal priority. A priority error writes one log line and work
continues. See [the runtime example](../examples/runtime.yml).
