# @codedology/code-forge

A CLI and Agent Skill for cross-model, parallel, evidence-gated feature delivery.

Latest: 1.4.0 - see [CHANGELOG.md](CHANGELOG.md)

## 1.0.0: the unattended MVP

Give code-forge a brief and it takes the project to a released MVP with two kinds of owner
sign-off: the designs and the scope. Run `/code-forge mvp` ([delivery flow](docs/mvp.md#delivery-flow)):

1. **Brief and architecture.** `code-forge architect` records the stack interview and its
   decisions; [stack packs](docs/architecture-packs.md) supply packages, rules and checks.
   The brief's exact strings become numbered specs that every block cites.
2. **Plan.** The full-project plan is checked and hardened. Each story names its activity,
   MoSCoW priority and design `page`.
3. **Design review.** `code-forge design init --plan <plan>` lists every page as portable
   HTML in `design/`. Screens may link shared `design/tokens/` and `design/assets/`; the
   approval lock hashes every linked file, so a changed token marks each screen that uses it
   as stale. Review offline in the gallery (`design build`, `design open`), import the
   feedback, and sign exact screen versions with the owner-only `design approve`. The gallery
   is an approved wireframe review tool; its final visual design comes after 1.0.0.
   See [design](docs/design.md).
4. **MVP cut and one approval.** `code-forge mvp cut` proposes a dependency-closed scope that
   fits the time box; the owner approves it once with `mvp approve`. Only the owner can drop
   scope (`mvp drop`).
5. **Blocks under autopilot.** Blocks run under a frozen MVP strictness profile (L1 light
   blocks, L2 for protected paths, tests, security and review always on). `mvp status` shows
   the clock, burn line, risk and ETA; reports arrive every four hours, and an overrun keeps
   the work going. When the last block of a feature closes, one full feature review runs before land.
6. **Proof and release.** Every changed Go test carries signed red→green proof.
   `mvp release` tags a local release with full-gate evidence and a bounded run check;
   `mvp next` turns the deferred work into phase 2 with its L2 hardening debt.

`mvp start --no-clock` runs the same flow for a whole project with no time box.

Also new in 1.0.0:

- [Benchmarks](docs/bench.md): `bench mvp` runs frozen MVP briefs against hidden acceptance
  tests; `bench review` measures reviewer precision, recall, cost and latency on 24 frozen
  cases. Adaptive review routing can opt in to the recall scores (`review.adaptive.use_bench`).
- [Proof](docs/proof.md): new Go APIs are proven against zero-value base stubs, and fixture and
  expectation repairs need signed assertion failures.
- [Worker read caches](docs/worker-ledger-cache.md): parse each run-record version once, reuse verified ledger rows, and diagnose large records.
- [Pre-commit review](docs/hook.md): `code-forge hook install` reviews your own staged commits
  and refuses duplicate changelog entries. Files already proven (shared pass cache, signed
  ledger approvals, unchanged generated files) skip the reviewer, every commit gets a signed
  receipt, linked worktrees review in the background, and `hook install --pre-push` adds a
  push gate that refuses unreviewed commits.
- [Project memory](docs/memory.md): lessons are captured from runs and lane merges, shared
  across linked worktrees, and checked with `memory audit`.
- Workers leave after `worker.idle_exit_minutes` for completed lanes, with a
  `worker.max_idle_hours` cap (24 hours) even for open blocks and an owner-death grace
  for review runs. [Doctor cleanup](docs/doctor.md) lists and reaps leftover workers
  and test/staged directories. Anthropic reviewer fan-out is bounded by `review.machine_parallel`.
- Native processes use at most four cores or half the cores, never fewer than two by default; `runtime.max_procs` or an
  explicit `GOMAXPROCS` sets the cap, and worker ticket concurrency uses a floor of two unless `review.parallel_tickets: 1` is explicit.

No measured MVP benchmark results are published yet; the first real-model run is recorded
in `bench/results/`.

## The problem

An agent can write code quickly, but you still have to decide what to build and how to check it.
Long tasks lose context, parallel edits collide, and a green test can miss the intended behavior.
code-forge splits work into owned blocks, reviews each change, and records proof.
Approved content is stored in a [repository review cache](docs/review-cache.md) for repeat work. Set `review.cache: false` to require a new model review.
Use the opt-in [passive prose tier](docs/passive-review.md) for structural checks on notes and plans.
You approve the plan and keep control of budgets, permissions, and landing the result.

Projects may opt in to automatic clearance of identical rebased binaries with a frozen approved
source list and the `rebase:accept-identical` grant. See [approved binary sources](docs/autopilot.md#scopes-and-the-fixed-deny-list).

For short Go tasks, `code-forge lane start --cwd . --base <combine-tip> --run <id>`
starts a brief run in a clean lane branch at the tip you supply. A lane defaults to
`lane.max_blocks: 2`; `--max-blocks <n>` overrides the limit. Pin an existing run with
`code-forge lane pin --run <id> --base <sha>` after all block bases descend from that
commit. Lanes run Go gates by test name and close blocks locally for the wave
integrator. `code-forge lane ready --run <id>` verifies the committed evidence,
requiring review and proof for net changes from the pinned base;
`code-forge lane combine --run <integration-run> <lane-run>...` merges ready local
lanes with the full test set of every touched Go package and one regeneration. Then
`code-forge lane combine --finish --run <integration-run>` reviews the generated
tip in isolation, requires green CI for that SHA and fast-forwards local main.
It may push a combined CI branch and open a draft PR; it never pushes main.
See [fast lanes](docs/native-engine.md#fast-lanes).

`code-forge report --slug <slug> [--json]` reads current and rotated ledgers in Go,
including historical shapes. Unknown rows produce one stderr warning with counts;
found and waste remain available in text, JSON and `--export <dir>`.
See [report semantics](skill/references/ledger.md#2-forge-report---slug-slug---json---export-dir).

Embedded [stack packs](docs/architecture-packs.md) describe architecture packages, rules and checks as data; the Go loader validates and selects recommendations without running installs. The shipped Laravel pack selects DTOs, Boost, Pest, Pint, Larastan and domain-specific money, tenancy and API defaults.

## Install

Requires git, and npm to install (any Node that runs npm; code-forge itself never runs Node). Install the CLI with `npm install -g @codedology/code-forge`.
The Go binary for your system comes in its own small package, `@codedology/code-forge-<platform>-<arch>` (darwin-arm64, darwin-x64, linux-x64 or linux-arm64). npm installs only the one that matches your machine, as an optional dependency, so the main package stays under 5 MB.
npm runs no install script, so then run `code-forge setup`: it checks the Go binary for your system and prints `OK` or the one command that fixes it.
The Go binary is required: with no usable binary, `code-forge` stops with exit 69 and names the fix. To check or repair the binary on its own, run `sh "$(npm root -g)/@codedology/code-forge/scripts/install.sh"`; if that fails, run `npm i -g @codedology/code-forge` again.
macOS: worktrees default to a `.noindex` folder so Spotlight does not index them.
The scoped npm name is only for installation; the command is `code-forge`.
The unscoped npm package `code-forge` is an unrelated tool.

Inside your repository, run the setup wizard:

```bash
code-forge init
```

Press Enter for defaults for tools, harnesses, providers, multimodel review, keys, and engine.
The wizard detects gates and proof settings, marks blanks, and lets you use, customize, or defer
them. It writes `.code-forge.yml` and links the skill into detected harnesses. Re-running it
keeps what it already wrote. For a first try without a System-1 (Jev) key:

```bash
code-forge init --no-interaction --no-jev
```

When ready, use `--jev-ref <1Password item ID|link|op://vault/item/field>` or
`--jev-env MY_JEV_KEY` instead of `--no-jev`. See [setup details](docs/getting-started.md).

### What ships

- The `code-forge` CLI and one prose-only [Agent Skill](skill/SKILL.md), with supporting
  [references](skill/references/). Model IDs, efforts, commands, thresholds, and paths come from
  config or the CLI. The skill reads `.code-forge/whats-new.md` first when present.
- A JSON Schema for `.code-forge.yml` and its generated [configuration reference](docs/reference/config.md).
- A [recommended config](examples/recommended.yml): the `init` file with a comment on each setting
  and every setting added since 0.26 at its default.
- A generated [command reference](docs/reference/commands.md): per command its purpose, when to use it,
  flags, examples with real output, exit codes, the `--json` shape and related commands; agents read the
  same data in [commands.json](docs/reference/commands.json).
- An [example repository](examples/) and a [build-block map](docs/reference/blocks.json).

## 5-minute quickstart

After setup, check the configuration, selected model, and installed links:

```bash
code-forge validate
code-forge resolve L1
code-forge doctor --quick
code-forge list
code-forge keys list
code-forge models
code-forge --help
code-forge version
```

`resolve` prints the provider, model, effort, fallback, and CLI for a level. `doctor --quick`
checks config, links, and key resolution; `keys list` prints sources and expiry, never values,
and warns with less than one hour left. `keys set <name>` asks for the value with the input
hidden, so it needs a terminal; from a script, store a 1Password reference with
`keys set <name> --op <item-id|link|op://ref>`.

Write a brief describing the change and how you will know it works. In your agent, invoke
`/code-forge full path/to/brief.md`: it plans, hardens, asks you to approve the plan, then codes.
Use `/code-forge plan|harden|code <file>` for one phase at a time.
Set a per-run `budget.usd` before starting paid sessions: warnings once at 50% and 80%, no new session at 100% (B1035).
The [first-test tutorial](docs/tutorial-first-test.md) walks through a complete delivery;
[brief mode](docs/brief-mode.md) covers one small task without a plan.

### Review only

For code you already wrote, run this in the repository:

```bash
code-forge review
```

It reviews the branch against the merge base with the default branch, or uncommitted work on
the default branch, using fresh closed-book sessions. It runs no planner, coder, or proof.
Narrow with `--files <paths…>`, choose `--base <ref>`, explain with `--intent "<text>"`, or use
`--json`. Exit 0 means every file approved by this review, or nothing to review; 1 means a
finding, stop, unavailable review, or a file not reviewed (no change against the base); 2 means
usage. In a git worktree it reviews that worktree's files. See [review-only details](docs/review-only.md).

## How it works

```text
plan -> code -> review -> proof -> land
  ^       |       |
  |       +<--fix-+
  +-- human approval after hardening
```

The skill checks and hardens the plan before your approval. Coders work in blocks with explicit
owned files and acceptance clauses; independent blocks can run in parallel. A worker runs fresh
reviewer sessions outside the coder's sandbox. A file the worker cannot review fails only itself
(`unsupported`, with the reason in `block ready`); the worker keeps serving, and every worker exit
leaves a signed `worker.exit` row and `.code-forge/logs/worker-<pid>.log`. `run status` says whether a
pinned worker is alive (`worker_live`), the same way `block ready` checks it. Fix rounds are bounded;
unresolved work stops.
Under autopilot, a problem found during the work (a red gate, a failed land, a hand-over, a coder's
leftover, a flaky test) is recorded with `code-forge autopilot found`, by itself for the first four.
It goes to the backlog and the workspace's `.code-forge/next-release.md` plan; only a customer-breaking finding becomes a queued block
of the same run. Findings about scope,
security, deletes or publishing wait for you ([autopilot](docs/autopilot.md)). Each land, gate,
coder session and CI wait gets a speed budget after five samples by default (its measured median
plus a margin), or from fixed minutes in `autopilot.step_budgets`. A step over it prints a WARN
and is recorded as found work too. Reports can mark recurring friction as
`FOUND [review] [papercut] title :: evidence :: suggested fix` (fix optional).
Papercuts seen twice propose one lesson in the binnacle for the next docs block.
Reviewers can return optional `found[]` entries (`title`, `evidence`, `label`); the worker
records them under an active grant with source `review` and fingerprint dedup.
Tests and red→green proof establish that a change meets its acceptance clauses before closing.
You control the final merge and publish permissions; coders cannot push or open draft PRs by
default. See [the workflow](docs/how-it-works.md) and [concepts](docs/concepts.md).

## Key commands

| Command | Use it to |
|---|---|
| `code-forge init` | Configure the project and install the skill |
| `code-forge doctor --quick` | Check config, links, and keys |
| `code-forge review` | Review existing changes without a coding run |
| `code-forge run start\|status\|reload\|end` | Manage a run and inspect its spend |
| `code-forge block open\|close\|stop` | Track owned work and enforce its acceptance gates; `close --landed <sha>` reconciles a block commit (including a merge) already integrated into `main` or a separate combine worktree |
| `code-forge review-file` | Enqueue a file review or wait for its ticket |
| `code-forge mvp cut\|approve\|status\|drop\|release\|next\|start` | Deliver an MVP: propose a scope, approve it once (owner), follow the clock, drop scope (owner), release locally, start phase 2, or run with no clock |
| `code-forge design init\|check\|status\|build\|open\|review import\|approve` | Review every page as portable HTML in an offline gallery and sign exact screen versions (approve is owner-only) |
| `code-forge architect` | Record the stack interview and decisions; `architect packs\|check\|apply\|rules\|docs-check` |
| `code-forge bench mvp\|review` | Measure unattended MVP delivery on frozen briefs, or reviewer precision and recall |
| `code-forge hook install` | Review staged changes and check changelog entries before each human commit (`--changelog-only`: the changelog check alone; `--pre-push`: a push gate on signed review receipts); the first command after an update re-pins installed hooks automatically, preserving their modes |
| `code-forge memory list\|capture\|audit` | Inspect, capture and audit project lessons |
| `code-forge lane start\|pin\|ready\|combine` | Run short Go tasks in clean lane branches and combine them |
| `code-forge proof tier\|red-green` | Choose proof strength and prove a test fails before the fix |
| `code-forge gates detect\|run` | Discover and run project checks; CLI flag changes also select B801 help-reference checks in this repository |
| `code-forge keys list\|set\|test\|remove` | Manage key references without printing secrets |
| `code-forge report` | Inspect recorded outcomes, costs [found work](docs/report-found.md) and [waste](docs/report-waste.md); autopilot records waste found at block close |
| `code-forge outcome seal\|check` | Seal a specialist result and check its files before a caller uses it |
| `code-forge pipeline status\|next` | See specialist step states and the next ready step |
| `code-forge logs` | Inspect local errors; `logs report` previews a public issue |
| `code-forge upgrade` | Refresh installed skill copies after upgrading the package, then fix the project config |
| `code-forge release check [--json]` | Check the project is ready to release (clean tree, HEAD pushed, green CI, CHANGELOG shape, `npm ls`), suggest the bump and print the release steps; says `RELEASE NOW` at `release.max_blocks` blocks (default 8) since the last tag |
| `code-forge config fix [--dry-run]` | Rewrite `.code-forge.yml` shapes an older release accepted and this one refuses |
| `code-forge audit commands [--out <file>]` | Maintainers: run every command in a sandbox and write the audit a major release needs |
| `code-forge --help` | List every verb; each verb prints its own usage on bad arguments |

The skill normally calls `run`, `block`, `worker`, `spawn`, `s2`, `author`, `facts`, and
`review-file` for you. See the [workflow](docs/how-it-works.md) for these lower-level operations.
To upgrade, run `npm install -g @codedology/code-forge@latest`, then `code-forge upgrade` for a version summary and release notes. The first ordinary command after an update prints a notice pointing to `.code-forge/whats-new.md` in the project’s main checkout; linked worktrees share the notice and file. Add `--plain` for just the install lines. Run it in the project folder: it then fixes old shapes in `.code-forge.yml` (as `code-forge config fix` does) and prints what it changed, or `config ok`.

### Configuration reference

[schema/code-forge.schema.json](schema/code-forge.schema.json) is the source of truth.
The reference lists every key, type, and default, including budget, escalation, coder floors,
review risk, multimodel, concurrency, and timeout settings.
`review.routes` sends big files to another model with its own timeout and second level.
Oversized Markdown reviews split at headings, paragraphs and diff lines so a long section can
be approved in bounded parts; every part must pass.
[Portable deadlines](docs/portable-deadlines.md) use the built-in gate, review and wait flags
on macOS and Linux.
Adaptive routing skips models that cannot serve closed-book reviews and immediately
selects a compatible configured alternative, including on retries (B1027).
See the [routing and fallback examples](docs/how-it-works.md) for a long-context reviewer above
400 lines and fallback lists of `{provider, model}` objects (optional `effort`, never strings).
`block open --kind code|docs|contract` overrides the kind inferred from filenames.
Regenerate the reference with `sh scripts/cf-release.sh config-doc`; add `--check` to check it.
`sh scripts/cf-release.sh regen-docs` regenerates every generated doc and recorded test pin once
(commands reference, config reference, command summaries, doc example pins, init goldens);
`regen-docs --check` lists the stale ones and exits 1.
`land.local_checks` runs named shell commands on the merged tip before main moves,
with bounded parallelism and a log per command. A failed check leaves main and the remote
unchanged. See [local checks](docs/how-it-works.md).

With `land.regenerate: [sh scripts/cf-release.sh regen-docs]` a batch land runs it once on the combined
tip before the push and commits the result (B959b).

## Supported agents

Use Claude Code, Codex, or Grok as agent harnesses, or Solo as the execution engine.
Gemini, Cursor, and Copilot have detection and skill linking only.
See [agent support and limits](docs/overview.md) for adapters and degraded modes.
Closed-book role restrictions are described below.

## Security model

Review and gate rows are HMAC-signed: `signer: same-user boundary only`. A process running as
you can read the signing key; this does not defend against that process. `doctor` states the limit.
Provider and Jev keys resolve only in the worker or orchestrator: environment → OS keychain →
1Password (cached for 8 hours by default, at most 24) → setup prompt. Keys never reach coders;
key commands print no values and output is redacted. Provider deny lists restrict coder actions.

Reviewers, judges, System 2, and the plan author see only their packet: Claude has no tools and
Grok has every tool denied. Codex always has a shell, so those roles are refused by default;
`review.allow_open_book_codex: true` opts into the risk with warnings.
Errors stay in a local, cleaned log. `logs report` cleans twice, checks for keys, previews the
issue, and sends only with your yes; `CODE_FORGE_NO_ERROR_LOG=1` disables logging.
Proof uses unit/feature tests and red→green, with no mutation testing or hand mutations.
See [security details](skill/references/security.md) and [privacy](docs/privacy.md).

## Links

- [Documentation](docs/): setup, concepts, tutorials, and reference pages.
- [What's new digest](docs/whats-new.md): the Go changelog digest format and size limits.
- [CHANGELOG.md](CHANGELOG.md): all per-version release history.
- Roadmap: [public feature ideas](https://claude.ai/artifact/BmeWyqRxZYsWr7eH5vBtdF)

### Development

The engine is Go, in `native/` (B690b removed the Node code). In a checkout, run
`cd native && go build ./... && go test ./<package>` for the packages you change; CI runs the
Go suite (`cmd/code-forge-native` in parallel shards, `-race` on Go stable, the 1.22.x floor
without it) and checks the generated config and command references. Record changes with
`npm run changelog -- <type> "<text>"`; record fixed error reports by adding an entry to
`native/cmd/code-forge-native/data/known-fixes.json`. `npm run release -- <bump> [--dry-run]`
bumps versions, releases the CHANGELOG, updates the optional Latest line, checks, commits, and
tags. A dry run tests the release commit with the installed pre-commit and pre-push hooks in a
temporary detached clone, leaving the original repository unchanged. Publish with `npm publish`,
then push the tag; CI creates the GitHub release.
The merge driver and release checks flag repeated block IDs in `[Unreleased]`; combine near-duplicate entries into one before releasing.
See [releasing](docs/releasing.md).

<!-- B1011 -->
Evidence passes require the owner's opt-in `human_check.autopilot` section before
`run start`; the entire section is frozen and `run reload` refuses changes.
Defaults: `enabled: false`, `require_proof: true`, `proof_dirs: []`,
`exclude_waits_for: []`, `require_separate_prover: true`. Enabling requires a
non-empty list of proof roots; v1 refuses `require_proof: false`.
Human-check clauses may set `approval: design|device` (only on `kind: human_check`).
Design approvals remain owner-only. See [the opt-in example](examples/autopass.yml).

Owners may opt in before `run start` to evidence-based autopilot passes for device
checks. With `human-pass:evidence`, use `block auto-pass <id> --run <r> --proof
<file> --note <text>`; design approvals stay owner-only. See
[Auto-pass on green evidence](docs/autopilot.md#auto-pass-on-green-evidence).

Autopilot evidence passes stay visible for owner audit. Use `code-forge run human-checks audit --run <r> [--json]` to verify the recorded proof and evidence hashes, and `run human-checks reopen --run <r> --block <id> [--clause C<n>] --note "<reason>"` at your terminal to revoke a pass after stopping the grant.

Claude coders receive default sensitive-path read denies; projects can add `coder.read_deny` globs. See [coder inputs](docs/coder-inputs.md).

Use `context.skills` to hand coders exact `SKILL.md` paths, with stack matching for glob candidates and no skill text in the pack; see [coder inputs](docs/coder-inputs.md).

Plans that amend existing commands, flags or endpoints declare the prior behaviour
in a [`regression:` clause](docs/plan-regressions.md) with a named Go test (B1034).

Maintainers compare speed changes against the [ten frozen baseline tasks](docs/speed-baseline.md),
with named red→green acceptance tests and committed report JSON (B1031).
Tiny, risk-zero tasks can use [`block open --kind trivial`](docs/trivial-blocks.md): a separate L0 coder, at most two owned files and 40 changed lines, with a named test and signed review.
Trivial coders reuse a [warm pack and parallel quick review](docs/trivial-gates.md). A [hashed full audit](docs/trivial-audits.md) samples one in ten blocks and disables `trivial.enabled` for the project after an escaped finding; a human re-enables it after repair.
Low-risk light/trivial blocks use [two fix rounds then the L3 patch](docs/low-risk-review.md); sensitive paths keep full review.
Task mode classification: `code-forge jev ask mode --state task.json` checks risk,
understanding, containment and whether a fresh coder can resume from the brief
and git diff. Missing evidence selects plan mode. See [brief mode](docs/brief-mode.md#task-classification-b1051).

Start from a task with `code-forge run start --task plans/cart.brief.md` to choose
brief or plan mode automatically and record the reason. Use `--brief`, `--plan`
or `--mode brief|plan` for an explicit owner choice; these bypass classification.

Use `code-forge architect` for the stack interview (`--answers answers.yml` without a terminal), then `code-forge architect check` to validate a project’s [architecture decisions](docs/architecture-step.md).

Plans and coder briefs use [specs by reference](docs/spec-by-reference.md) to retain the brief’s exact strings and examples.

Project-local [lesson memory](docs/memory.md) is optional (`memory.enabled`, default on); inspect it with `code-forge memory list --json`.

`code-forge memory capture --run <id>` learns only from confirmed signed events; replay does not duplicate lessons.

Context packs rank relevant lessons by BM25 plus file globs under `memory.budget_lines` (default 40), with hand-written lessons first.

`code-forge memory audit --json` reports tokens and selected lessons for published packs. Generated lessons age after `memory.age_after_runs` (default 20); hand-written lessons stay protected.

Preview stack foundations with `code-forge architect apply --dry-run`, then apply
the rules and open the generated foundations block. See [architecture apply](docs/architecture-step.md#apply-and-foundations).

Preview architecture packages with `code-forge architect packs list` and
`code-forge architect packs show laravel --answers answers.yml --json`.
