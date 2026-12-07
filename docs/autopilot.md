# Autopilot

Autopilot lets you step away while a run keeps going. You give a **delegate** (a fresh L2 or L3
session) the right to make a few of your decisions, for a set time. Everything it does is a signed
ledger row. One live page, the **log**, shows it all, so you can review it when you come back.

You start it. The orchestrator never starts it on its own, and a coder can never run `autopilot`
(it is on the coder's forbidden list).

## Start it

Ask the orchestrator in chat ("autopilot until 7 tomorrow, the delegate may waive nits and pick the
coder level"). It runs `code-forge autopilot start` and you confirm at the prompt:

```bash
code-forge autopilot start --run <run> \
  --until 2026-10-07T07:00:00+02:00 \
  --delegate L2 \
  --allow waive:nit,waive:warning,model:choose \
  --budget review=5,coding=20 --stop-at 0.9
```

- `--until` is a time with an offset, at most 24 hours ahead. The grant ends by itself then.
- Or `--until-done` instead of `--until`: the grant ends when every planned block of the run is
  closed (below). Give one of the two, never both.
- `--delegate` is `L2` or `L3`. The delegate is a closed-book session and never Codex.
- `--allow` lists the scopes it may decide (below). `--deny` takes some away again.
- `--budget` sets a cap in USD per category (`coding`, `review`). `--stop-at` is the share of the
  cap at which that category pauses (default `0.9`).
- Without a terminal the start is refused, unless you pass `--yes` yourself.

### Until the work is done

```bash
code-forge autopilot start --run <run> --until-done \
  --deadline 2026-10-07T07:00:00+02:00 --blocks B1,B2,B3 \
  --delegate L2 --allow waive:nit,close:routine
```

- The grant ends when every planned block is closed. A block closed with its human checks
  deferred (`awaiting_human_check`) counts as closed; a stopped block does not.
- The planned blocks are the ids you give with `--blocks`. Without `--blocks` they are all the
  blocks opened in the run so far. Give `--blocks` when you plan more waves: between waves every
  opened block may be closed, and the grant would end early.
- A run with no blocks yet keeps the grant active until a block opens and closes.
- `--deadline` (optional, at most 24 hours ahead) ends it at that time if the blocks are not all
  closed by then. Without it the grant has no clock end; stop it with `autopilot stop`.
- When it ends because the work is done, the next autopilot or block command, or the worker,
  writes one signed `autopilot.expire` row with `"reason": "done"` and the planned blocks.
  `autopilot status` then says `done at <time> · every planned block closed`, and shows each
  planned block's state while it runs.

### Push the end out

```bash
code-forge autopilot extend --run <run> --until 2026-10-07T09:00:00+02:00
```

It moves a live grant's end later without stopping it: one signed `autopilot.extend` row (the old
end in `from`, the new one in `until`), and you confirm at the prompt as for `start` (`--yes`
without a terminal). For an until-done grant use `--deadline <time>` to set or move its deadline.
It refuses an earlier or equal time, a time more than 24 hours ahead, a grant that is stopped,
expired, done or absent, an ended run, and `--until` on an until-done grant with no deadline.

Only one grant is active per run. `code-forge autopilot status --run <run>` shows it: time left,
scopes, the deny list, the spend per category, and where the log is.

## Scopes and the fixed deny list

| Scope | What the delegate may decide |
|---|---|
| `waive:warning` | waive a warning finding |
| `waive:nit` | waive a nit finding |
| `round:extra` | one fix round past the review cap for a file |
| `model:choose` | choose the coder level for a block |
| `close:routine` | close a routine block when `close.require_human` is on: every changed file approved, a green gate row, no waivers, no transcript hits. Never `block close --decide` |
| `review:substitute` | run one substitute review of a file whose review stays unavailable after the built-in recovery and `review.on_unavailable`: a closed-book reviewer on a provider none of the failed sessions used. Each substitute gets a signed `autopilot.decision` row first, and `block close` counts its approval only under this scope with every gate green |
| `human-pass:deferred` | close a block whose only open items are `human_check` clauses as `closed_deferred_human` (Go engine, B632): every other close gate must pass as for a normal close. The checks stay open in `run human-checks list` (marked deferred) for you; the block may land. One signed `autopilot.decision` row (scope, block, clauses, `waits_for`) and one binnacle line per block with your `run human-checks clear` command. Clearing its last check makes the block `closed`. Never a human pass. `run end` refuses while any of these checks is open, and the binnacle's `Human checks` row names them (B633) |
| `human-pass:evidence` | pass non-design checks with verified green proof under the frozen `human_check.autopilot.enabled` opt-in. Requires a signed grant, approved files, green gates, no current-grant waivers or transcript hits, and a separate prover by default. |
| `rebase:accept-identical` | accept a changed owned binary whose bytes equal an approved source; requires non-empty `rebase.approved_binary_sources` in the run snapshot |
| `acceptance:amend` | reword a block's acceptance with `block amend-acceptance` (B1251): same clauses, same test names, cited evidence and an agreeing judge |
| `hit:accept` | accept a transcript hit with `block accept-hit` when the judge reads the line as a mention, not an action (B1251) |
| `waive:proof` | waive a proof finding with `block waive <id> proof` only with a green signed gate, all-green GitHub CI on the commit that holds the block's files, and an agreeing judge (B1251) |
| `rebase:accept-landed` | move an export-mode block's base to HEAD with `block rebase --accept-landed` when the checkout already holds every landed change to its owned files (B1251) |

**Identical binaries after rebase (B1014).** Before starting a run, opt in with
`rebase.approved_binary_sources: [design/approved/**, public/images/**]` in the project config.
The default is `[]` (disabled). The paths are repository-relative; `*`, `?` and `**` are supported.
`run reload` and `autopilot approve` refuse to change this setting during a run.
The owner must grant `rebase:accept-identical`; starting that scope without the snapshot setting refuses.

```
code-forge block rebase B1 --run <r> --accept-identical assets/logo.png --source design/approved/logo.png
code-forge block rebase B1 --run <r> --accept-identical assets/logo.png --source main:assets/logo.png
```

The first source must match the snapshot's source list; the second reads an immutable blob from
the block's recorded base branch (its fully qualified ref or resolved commit is also accepted).
The source and target must be regular files, with no symlink escape. The target must be an owned
binary changed by this replay or its signed pending checkpoint. Missing files, text and any byte
mismatch refuse. Other changed files still need their current signed review approval; this flag
clears only its named binary. Success needs no terminal and writes a signed `rebase.accepted`
row with both SHA-256 content hashes, source, `by: autopilot` and `grant_id`, followed by the
normal `block.rebase` row. These hashes use `gitx.ContentHash` (raw bytes, not a Git object id).
The existing owner-only `--accept-changed` path and `design:approve` denial keep their guards.

An extra round is a normal fix round. Fix rounds are one per block: wait for every `review-file` ticket of the block and its tests, then send ONE fix message with every failing test and every open finding; a finding that arrives later waits for the next round (`skill/references/code.md` §4).
The per-file cap still counts per file: one block round is one round for each file it touched.

**Substitute reviews** (`review:substitute`, B630). When a file's review is still unavailable
after the built-in recovery and the `review.on_unavailable` chain, the Go worker looks at the
grant. No active grant: nothing changes, the review stays unavailable. An active grant without
the scope: one signed `autopilot.decision` row to you (`acted: false`) per file and content, whose
`owner_reason` and `owner_command` name the fix: `code-forge autopilot start --run <run> --until
<time> --delegate L2 --allow review:substitute`; else the review retries when its provider
answers again. With the scope: the worker picks the first configured route (the L2 ladder, then
L3, L1, the other levels and the `review.on_unavailable` routes) on a provider none of the failed
sessions used that a closed-book reviewer may use and the session layer can run, writes a signed
`autopilot.decision` row (`decision: substitute`, `failed_providers`, `unavailable_reason`,
`provider`, `model`) and runs one review there. Its `review.result`, `review.round` and
`review.approved` rows carry `source: substitute` and `substitute: {provider, model}`. A critical
finding still blocks: the substitute writes no approval while findings are open. `block close`
counts a substitute approval only with an active grant holding the scope, the signed decision
row for that file and content, no gate blocker and a signed green `gate.done` row; otherwise it
refuses with a `substitute_review` blocker whose fix line is the `autopilot start` command above.
A normal review of the changed file replaces the substitute. When none is runnable, the
decision row says so (`owner_command: null`) and the review retries later.

The **deny list** is fixed in the code. You cannot allow these, whatever you pass:

| Scope | Never delegated |
|---|---|
| `waive:critical` | waive a critical finding |
| `reviews:skip` | close a block without its reviews |
| `limits:change` | change a limit or rule (budgets, thresholds, review caps, escalation, proof, System 1, autopilot itself) |
| `plan:approve` | approve a plan |
| `design:approve` | approve a design |
| `pr:merge` | merge a pull request |
| `destructive` | run a destructive action |
| `budget:raise` | raise a budget |

When one of these comes up while you are away, the work on it waits for you. It shows under
"Actions only you can take" in the log. Neither the orchestrator nor the delegate relaxes a rule
or a limit to keep work moving: when a limit blocks work, they stop, record the data and wait.

### Owner verbs used unattended (B1251)

Four owner verbs may run with no terminal, each only under its own scope. Without the scope each
verb refuses as before. Each one asks a fresh L3 judge with the full packet; a judge that
disagrees, or that cannot run, records nothing. The grant is checked again after the judge: a
grant that ended meanwhile records nothing (`autopilot-grant-ended`). Each success writes one
signed row with `by: autopilot`, `verb`, `grant_id`, `judge_reason` and `evidence`, shows in the
binnacle under **Owner verbs used**, and is listed by `autopilot digest` so you can revert it.

- **`block amend-acceptance`** (`acceptance:amend`): only a wording change. The clause count and
  every clause's test names and other fields (such as `kind`) stay the same; removing or renaming
  a test, changing a field, or adding or removing a clause, is refused with
  `autopilot-amend-not-wording` before the judge runs. The reason must cite
  a repo path with `:line` or a clause number (`autopilot-amend-no-evidence`). The row keeps the
  old acceptance.
- **`block accept-hit`** (`hit:accept`): the judge reads each named transcript line. `agree` means
  a mention: one signed `rule_break.accepted` row per hit (`judge_verdict: mention`). `disagree`
  is an action and is refused (`autopilot-hit-action`); only you may accept it. The gate counts
  the row only under a grant that allows `hit:accept`.
- **`block waive <id> proof --file <test>`** (`waive:proof`): needs the block's latest signed gate
  row to be a green `gate.done` whose test step passed and whose files hold the test at its
  current content (`waive-proof-no-green-gate`); every GitHub CI run on the commit (a 40-hex id in the reason,
  else HEAD) completed and green (`waive-proof-ci-not-green`, `waive-proof-ci-unknown`); and that
  commit holding the block's owned files exactly as the checkout does
  (`waive-proof-commit-differs`, checked again after the judge). The `review.waived` row names
  the commit, its CI runs and the test's `content_hash`. The gate then stops reporting the test
  as unproven, until the test file changes: a changed file makes the waiver
  `autopilot_waiver_invalid`.
- **`block rebase <id> --accept-landed`** on a block without a worktree (export mode;
  `rebase:accept-landed`): for every owned file a commit since the base changed,
  `git merge-file -p <checkout> <base> <HEAD>` must be conflict-free and equal the checkout. A
  shared file (`CHANGELOG.md` in any folder, or a Markdown file another block of the same run also
  owns) is checked by line set instead, so sibling blocks' adjacent inserts pass (B1254): blank
  lines aside, every line HEAD has more of than the base, the checkout holds at least HEAD's count
  of, and every line HEAD has fewer of, the checkout holds at most HEAD's count of. Code and every
  other file keep the strict merge-file check. Then
  the base moves to HEAD with a signed `block.rebase` row (`export: true`, `accepted_landed`,
  `old_base`, `new_base`, `by`), and the proof export holds the files siblings landed. Otherwise
  it is refused with `owned-conflict` and the base stays. You at a terminal need no judge and no
  scope.

`waive:proof` left the fixed deny list for this: a proof waiver without all of the above still
never counts.

## The delegate and its options

For every question that would reach you, the orchestrator first asks the delegate:

```bash
code-forge autopilot ask --run <run> --scope waive:nit --question "Waive nit F3 in src/a.mjs?" \
  --options waive,fix --block B2 --file src/a.mjs --finding F3
```

The delegate only picks between the options it is given. Each action has fixed option words:
`waive,fix` for a waiver, `allow,deny` for an extra round, and the candidate levels (for example
`L1,L2`) for a coder level. Its answer is **acted on** (exit 0) only when it picked one of the
options, stayed within scope, did not ask to escalate, and its confidence is at least
`autopilot.min_confidence` (default 0.7). Otherwise the question goes to you (exit 3). A question
outside the grant is refused without a session (exit 1).

Every answer is one signed `autopilot.decision` row with an id. The action then names it:
`code-forge autopilot waive|round|level … --decision <id>`. An action without a matching acted
decision (same grant, scope and block/file/finding, at most 30 minutes old) is refused. A waiver is
written `by: autopilot` and opens one tracked GitHub issue in the project's repo.

**Speed-only choices are not waited on (B922).** A question that only trades speed (batch or one
by one, which order, run now or later), where every option keeps every gate, is asked with
`--speed` and the fastest option named with `--fastest` (B983: its place in `--options` does not
count, so a list in any order is safe):

```bash
code-forge autopilot ask --run <run> --scope round:extra --question "Land B4 and B5 as one batch?" \
  --options one-by-one,batch --fastest batch --speed
```

`--speed` without `--fastest`, or a `--fastest` that is not one of the options, is a usage error
(exit 2) and decides nothing. Under a grant that lets the scope through, the `--fastest` option is
taken at once (exit 0): no delegate
session, no wait on you. One signed `autopilot.decision` row with `speed: true` records it, and the
binnacle tells you after ("Speed choice taken"). A grant that refuses the scope still sends the
question to you; an ask without `--speed` is unchanged.

While a grant is active, `block open` and `block amend-acceptance` refuse an acceptance clause
of `kind: human_check`. An unattended run never waits on a human check. Open such blocks before
the grant starts, or after it ends.

## Budget stop

With `--budget`, each category pauses when its spend since the grant started (plus what running
sessions hold) reaches `--stop-at` × its cap. New sessions in that category are refused with
"autopilot paused: … waiting for the owner", and one signed `autopilot.pause` row is written. The
other category keeps going. Only you can raise a cap.

## Approve a change for a while

`code-forge autopilot approve --run <run> --key <dot.path> --value <json> --until <time>` changes
one setting until a time, then puts the old value back by itself. Only you run it, at a terminal;
it has no `--yes`, so no script or session can approve for you. A value you change by hand in the
meantime is left alone. Keys fixed for the run are refused by name.

## The log: one live page with two tabs

At start, in Claude Code with the Claude Docs connector, the orchestrator creates one doc named
`<project> autopilot run — <date>` and keeps it current during the whole window:

- **Binnacle** (the summary): the title and byline, then 7 sections: Status at a glance,
  Decisions, Blocks, Open questions, Actions only you can take, Incidents, Timeline. When
  autopilot used an owner verb (B1251), an **Owner verbs used** table follows "Passed by
  autopilot — please audit": verb, block, file / clause / line, the judge's reason, the evidence
  and the digest id `autopilot revert` takes. Each decision
  says when, why, and what would reverse it. The timeline is newest first.
- **Full log**: every autopilot event in time order, newest first. One row per signed ledger row:
  the grant, each question and answer (with confidence and reason), each waiver and its issue
  link, each refusal, each expiry or restore, each block close with its commit, each incident.

The link is stored in the grant right after the doc is created
(`code-forge autopilot binnacle --run <run> --link <url>`), before anything is filled in.
`code-forge autopilot status` and `code-forge autopilot stop` print it. A new session after a lost
one reads the link there and continues in the same doc: one run never gets a second doc.

After each decision, block close or incident the orchestrator updates only the parts that changed.
If you edited a part, your edit stays: it re-reads that part and adds only the new rows.

**Without the Docs connector** (another harness), the same two parts are files in the run dir:
`autopilot-binnacle.md` and `autopilot-log.md`. The orchestrator creates them at start with
`code-forge autopilot binnacle --run <run> --markdown` and prints both paths. After that the CLI
rewrites both files after every delegate decision and at every `status` and `stop`, and those two
commands print both paths. You can also read them any time:

```bash
code-forge autopilot binnacle --run <run>              # the summary as Markdown, to stdout
code-forge autopilot log --run <run> --json            # the full log, as data
code-forge autopilot binnacle --run <run> --markdown   # write both files, print the binnacle path
```

The full log has one **Block landed** row per block `block land` merged (signed `block.landed`
row: `main <sha>`, and `land.after commit <sha>` when `land.after` committed something; B960).

**Settle before you ask.** Before a block close, the orchestrator runs
`code-forge block settle <id> --run <run>`. Settle re-reads the close blocker list each round and
runs every fix an orchestrator may run, in a fixed order: `block rebase --accept-landed` for a stale
base, claim the changed files under a folder the block owns, run the gates, wait for the reviews.
It never runs a verb only you may run (waive, reopen, `close --decide`, human-pass, ack-waivers). It
stops when no orchestrator blocker is left, when a fix fails, or when a round can change nothing
(at most 4 rounds), and writes one signed `block.settle` row. It exits 0 when no blocker is left,
3 when only your blockers are left, and 1 when a fix failed or an orchestrator blocker stays. Only
in the exit 3 case do **Actions only you can take**, `code-forge status` and
`code-forge autopilot status` show one line for the block with the exact command(s) to run, for
example `owner: block B3 needs you: code-forge block waive B3 F1 --run <run> --file src/a.ts --reason '<reason>'`.
While an orchestrator blocker is left, no such line is shown.

### Review it on return

1. Open the link (or the two files). Read **Status at a glance** first: the result, the spend, the
   window.
2. Read **Actions only you can take** and **Open questions**. These are waiting for you.
3. Read **Decisions**. Each row says what would reverse it. To overrule one, undo what it allowed.
4. Use the **Full log** when you want to check one event in detail.
5. Comment on any row of the doc. The orchestrator answers in that thread.

### Ratify or revert what autopilot did

```bash
code-forge autopilot digest --run <run>            # every act that waits for your look
code-forge autopilot digest --run <run> --json     # the same rows, as data
code-forge autopilot ratify <row-id> --run <run>   # keep it
code-forge autopilot revert <row-id> --run <run>   # undo it
```

The digest (Go engine, B635) lists one row per autopilot act you have not ratified or reverted:

| Kind | What autopilot did | What revert does |
|---|---|---|
| `deferred-human` | closed a block as `closed_deferred_human` with its human checks open | the block goes back to `awaiting_human_check` |
| `substitute` | approved a file with a substitute review | the approval no longer counts at close; `review-file <file> --block <id> --run <run> --fresh` runs the normal review |
| `waiver` | waived a finding (by autopilot, or a counted agent waiver) | a signed `review.unwaived` row: the finding is open again |
| `temp-config` | a `.code-forge.yml` value approved for a while that is still active | the window ends now and the old value comes back |
| `extend` | moved a grant's end later | nothing: ratify only |
| `until-done-end` | ended an until-done grant when every planned block closed | nothing: ratify only |
| `acceptance-amend` | reworded a block's acceptance (B1251) | the old acceptance comes back, with a signed `block.acceptance_amended` row by you |
| `hit-accept` | accepted a transcript hit as a mention (B1251) | the hit counts at the gate again |
| `proof-waive` | waived a test's proof on green CI (B1251) | a signed `review.unwaived` row: the test is unproven again |
| `accept-landed` | moved an export-mode block's base to HEAD (B1251) | the old base comes back, with a signed `block.rebase` row by you |

Each row shows its id, kind, block, time, why, and the exact `ratify` and `revert` commands.
Ratify and revert are yours only: they ask at a terminal (there is no `--yes`), and they are
refused while a grant is active (stop it first). Each writes one signed `autopilot.ratify` or
`autopilot.revert` row, and the row leaves the digest. Ratify works on an ended run too; revert
needs an active run, except for a temporary config change.

## Found work: backlog by default, customer-breaking joins the run

After a low-risk file exhausts its fix-round cap and its one L3 patch check, the worker asks the existing L3 agent-waiver judge about remaining warnings (B1102). The packet carries the warning and current file content. Agreement records a signed `review.waived` row with `by: agent`; refusal or an unavailable judge records found work in the next-release backlog, leaving that file stopped while the worker continues other tickets. Repeated tickets for the same content reuse that decision. Critical findings stay stopped without a waiver; no open findings means no judge session. Protected paths retain ordinary review. An active autopilot grant is required, and existing owner waiver-acknowledgement settings still apply.


Scope is fixed (B921): a problem found while the run works goes to the backlog (the next release)
by default; only a customer-breaking finding becomes a block of the same run. Record it either way
with `code-forge autopilot found` (Go engine, B800):

```bash
# one finding: a red gate, a failed land, a flaky test, a hand-over hit, a review finding
code-forge autopilot found --run <run> --source gate --title "go vet fails on x.go" \
  --evidence "vet: x.go:41:2: unreachable code" [--label docs] [--severity customer-breaking] [--from B4]
# every FOUND line of a coder's report
code-forge autopilot found --run <run> --report coder-report.txt --from B4
# found → block → state
code-forge autopilot found --run <run> --list [--json]
```

While an autopilot grant is active, code-forge records four of them by itself (B821), deduped by
fingerprint and never changing the command's exit code:

- a red gate of a block (`gates run`): source `gate`, titled with its first `--- FAIL:` test;
- a land that stops (exit 1): source `land`, with its last error text;
- a refused command that names the run (`--run`, a hand-over): source `handover`;
- the `FOUND` lines of the coder report given to `block close` (and to `block land`, which closes
  through it): source `coder`.

`--source` is one of `gate`, `land`, `coder`, `flaky`, `handover`, `review` or `speed`. A coder writes its
leftovers in its report as `FOUND [<source>] [<label>,…] <title> :: <evidence>` (the source is
`coder` when it is left out); bare sources such as `FOUND review …` remain valid.
Add `[papercut]` for a recurring friction and an optional fix after the evidence:
`FOUND [review] [papercut] unclear help :: help.go:12 omits the default :: show the default`.
The fix is stored separately and does not change the title/evidence fingerprint. Repeated
entries increment `seen`; labels and the first suggested fix enrich the existing entry.
A papercut seen at least twice proposes one lesson in the binnacle's Found work row. The next
docs block writes that lesson once; intake does not edit lessons automatically.
A FOUND line without ` :: <evidence>` is skipped with a WARN.

Review answers may also include an optional `found` array for work outside the block:
`{"found":[{"title":"unclear help","evidence":"help.go:12 omits the default","label":"papercut"}]}`.
The quick, full, A and B lenses request it. Missing `found` remains valid. Intake drops malformed
entries with a `review_found` warning and keeps the review verdict and valid entries. Titles and
evidence must be nonblank (at most 200 and 4000 characters); `label` is one lowercase label word.
Under an active grant, each valid entry uses the normal `review` source intake, including
fingerprint dedup, `seen`, owner-scope guards and the next-release backlog. It never changes
`passed` or adds a finding against the current file; without a grant it records no found work.


For each finding the autopilot:

- gives it an id (`F1`, `F2`, …) and a fingerprint from the title and the evidence, with numbers,
  times and hashes folded. The same finding again (or the same `--fingerprint <key>`) adds nothing;
  its `seen` count goes up.
- keeps it for you when it is out of scope for the autopilot: a label `scope`, `product`,
  `security`, `secret(s)`, `delete`, `destructive`, `publish` or `release`; a secret in the text
  (it is masked); a title or evidence that names a secret, a credential, a password or a key; a
  title that names a publish, a tag, a delete, a force push or a scope change. Such a finding
  waits for the owner and never runs.
- puts a finding that is not customer-breaking in the backlog (B921, scope fixed): state `backlog`,
  the next release; no block id, no brief, no plan entry and no owner action. Only a finding with
  `--severity customer-breaking` (or the label `customer-breaking` on a `FOUND` line) joins the run.
  Each new backlog finding is also one line of the workspace's next-release plan file,
  `.code-forge/next-release.md` (B984): `- [ ] F1 · run <run> · <source> · <day>: <title> — <first
  evidence line>`, with a fingerprint marker so a finding seen again, or found again by a later run,
  adds no second line. Automatic gate, land, handover and speed intake uses this same persistent backlog step, including fingerprint deduplication (B1089). The text output (`plan`) and `--json` (`next_release`) name the file; plan
  those lines into the next release and tick or remove each once it has a block.
- queues the customer-breaking rest, up to `autopilot.max_found_blocks` per run (default 10; past it a finding waits
  for the owner): the next free block id of the run (one past the highest of its blocks), a brief
  and an acceptance file under `~/.code-forge/runs/<run>/found/`, and the exact
  `code-forge block open` command to run. When the evidence names a failing test (a
  `--- FAIL: TestX` line or a findings.jsonl `"test": "TestX"`), the acceptance lists it as the
  clause's test (B822); with none, the file carries a `# needs-test` marker and `tests: [needs-test]`:
  write the red test and name it there before `block open`.
- writes one signed `autopilot.found` row.

A queued block joins the run's planned blocks at once, so an until-done grant does not end while it
is open. The binnacle shows a **Found work** table (found, source, title, block, state), and every
finding that waits for you is listed under **Actions only you can take**.

A red batch merge gate records its finding by itself (B963, source `land`): one block for the
whole red combined tip, with every failing test and its suspect blocks in the brief.

## Release size

`code-forge release check` counts the blocks landed since the last `v*` tag (B951; distinct
`B<id>` commit subjects). From `release.max_blocks` − 3 (default 8, so 5 to 7) it prints an info
line; at `release.max_blocks` or more it prints `RELEASE NOW: N blocks since vX (release.max_blocks M)`.
The `autopilot stop` final report carries the same line, and the binnacle adds a `Release size`
status item while it applies.

## A speed budget per step

Every land, gate, coder session and CI wait has a speed budget (Go engine, B950). `block land`
and `gates run --run <run> --block <id>` record their wall time themselves; the coder session and
the CI wait report theirs:

```bash
code-forge autopilot step --run <run> --step <land|gate|coder|ci-wait> --ms <n> [--block <id>] [--json]
```

The budget is the median of the project's earlier samples of that step plus a margin
(`autopilot.step_budgets.margin`, default `0.5` = 50%), once `min_samples` (default 5) samples
exist; before that the step has no budget. A number of minutes under
`autopilot.step_budgets.<land|gate|coder|ci_wait>` fixes that step's budget instead. The samples
(the newest 50 per step) are kept per project under `~/.code-forge/stepbudget/`.

A step over its budget:

- prints `WARN step budget: <step> took <time>, over its budget <time> (<basis>)` on stderr;
- writes a signed `step.over_budget` row, shown in the binnacle log and under Incidents;
- while an autopilot grant is active, records an `autopilot found` finding with source `speed`
  (one per step: a later slow run of the same step counts as seen again).

A step under its budget prints and writes nothing more.

## Stop it

```bash
code-forge autopilot stop --run <run>
```

It ends the grant now, with one signed `autopilot.stop` row, and prints the link or the file
paths. The orchestrator adds the stop as the newest Timeline and Full log row, writes a final
Status at a glance, and leaves the doc as the record. Then it tells you in chat: the link, and
"review Open questions and Actions only you can take before work resumes". At `--until`
(or, for `--until-done`, when every planned block is closed or at the deadline) the grant expires
by itself; the next autopilot or block command writes one `autopilot.expire` row.

## Privacy

- The doc and the files are written from the ledger. Every text passes the same scrub as the error
  log: secret-shaped tokens are masked, your home folder shows as `~`, the project folder as
  `<project>`, and `op://` references as `op://<ref>`.
- The files in the run dir are readable only by you (mode 0600).
- The doc is private to you until you share it. The link must be a plain `https` URL: a link with
  credentials or secret-shaped text is refused.
- The delegate sees only a short packet: the question, the options, the scopes and a bounded
  context. Never a whole file, never a key.

See also: [concepts.md](concepts.md) (grant, delegate, binnacle, full log, scope, deny list,
approval) and [privacy.md](privacy.md).

<!-- B1011 -->
Evidence passes require the owner's opt-in `human_check.autopilot` section before
`run start`; the entire section is frozen and `run reload` refuses changes.
Defaults: `enabled: false`, `require_proof: true`, `proof_dirs: []`,
`exclude_waits_for: []`, `require_separate_prover: true`. Enabling requires a
non-empty list of proof roots; v1 refuses `require_proof: false`.
Human-check clauses may set `approval: design|device` (only on `kind: human_check`).
Design approvals remain owner-only. See [the opt-in example](../examples/autopass.yml).

## Auto-pass on green evidence

The owner opts in before starting a new run with the section in
[`examples/autopass.yml`](../examples/autopass.yml). Then grant
`--allow human-pass:evidence,close:routine` (add `human-pass:deferred` to defer
checks at close). `autopilot start --allow human-pass:evidence` refuses
`human-pass-evidence-off` without the snapshot opt-in.

A separate QA session writes a `.json` proof object, or an `.html` file with
`<script type="application/json" id="code-forge-proof">` containing that object:

```json
{"block":"B1","run":"example-run","prover":"qa-session","created_at":"2026-11-20T00:00:00Z","all_green":true,"checks":[{"clause":"C2","result":"pass","evidence":["shots/phone.png"]}]}
```

```sh
code-forge block auto-pass B1 --run example-run --proof /proof/index.html --note "Phone flows passed" --dry-run
code-forge block auto-pass B1 --run example-run --proof /proof/index.html --note "Phone flows passed"
```

Proof and evidence must be non-empty regular files. Resolved proof must stay in
`proof_dirs`, outside the project worktree and every `.code-forge/export/` folder.
Evidence names are relative descendants of the proof directory; symlink escapes
are refused. Every target clause needs a passing result and evidence. The header
must match the run/block and name a prover; by default it must differ from all
coder session ids recorded for the block. When no coder session id was recorded,
the signed rows explicitly store `coder_sessions: []`.

`--clause C2 --clause C4` selects open checks. Without selectors the command passes
all open device checks, leaving design checks for the owner. An explicitly selected
design check refuses `auto-pass-design` and writes nothing. `approval: design`,
excluded `waits_for` values, and unmarked design-looking checks are owner-only.
The heuristic covers block ids starting with D and clause text containing design,
diseño, board, tablero or mock; `approval: device` explicitly overrides only the
heuristic. `design:approve` remains on the fixed deny list.

All checks run before and inside the run lock. Refusals and `--dry-run` write
nothing; dry-run lists each check, with `--json` for machine-readable results.
An `awaiting_human_check` or `closed_deferred_human` block becomes `closed` only
when its last open check clears, then emits the done file and runs the end hook.
Rows say `by: autopilot`, carry the grant and decision ids, and sign SHA256 hashes
of the proof and its evidence. The `autopilot.decision` row comes first and sets
`to_owner: true`. `block human-pass` and `run human-checks clear` keep their terminal
and active-grant guards. Owner audit/reopen and report presentation are separate
follow-up work in this wave (B1013).

### Audit evidence passes

`run human-checks list` and `run status` include a separate `auto_passed` list for verified autopilot passes, with grant, decision, proof path and SHA-256. The binnacle and full log show **Passed by autopilot — please audit**, including a per-clause revoke command. Human passes retain their existing attribution.

Run `code-forge run human-checks audit --run <r> [--json]` to check every signed autopilot clause pass. Status is `ok`, `changed`, or `missing`; the audit checks the proof and each recorded evidence file, resolving relative evidence paths next to the proof. It writes nothing and retains historical passes for audit. JSON returns `{run, passes}` with `status` and `evidence_audit` per pass.

After stopping an active grant, the owner can run `code-forge run human-checks reopen --run <r> --block <id> [--clause C<n>] --note "<reason>" [--json]`. It needs an active run and terminal confirmation, has no `--yes`, and refuses under an active grant. Omit `--clause` to reopen all passed autopilot checks of that block. A signed `human_check.reopened` row names the revoked decision. An unlanded closed block becomes `awaiting_human_check`; a landed block stays closed, with an open check and the instruction to stop or fix the block. Either holds `run end` until addressed. Design approvals remain owner-only (`design:approve` stays denied).

## Soft delivery target

`autopilot start --run <r> --until-done --target <ISO-8601 with offset>
--delegate L2 --allow close:routine` records an advisory delivery target.
It continues after the target with unfinished blocks. A target uses an
until-done grant without a hard `--until` or `--deadline`.

For an approved MVP, pass `--mvp`: its signed scope supplies both target and
planned In blocks. A different target or shorter block list refuses. Only the
owner may drop scope. Status and the binnacle expose the clock, expected versus
completed blocks, and a scope-at-risk proposal with Could blocks first.
`mvp.report_hours` defaults to 4; `mvp.at_risk_factor` defaults to 1.2.
Clock refresh catches up signed report intervals and records an overrun once,
with remaining blocks and ETA. Refresh never changes the approved scope or grant.
