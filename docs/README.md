# code-forge documentation

These pages explain what `@codedology/code-forge` is, how it works, and how to run it for the first
time. Every command they show exists in the CLI as built. When a page and a verb's own usage line
disagree, the verb is right: each verb prints its own usage line when its arguments are wrong.

## Reading order

| # | Page | Read it when you want to… |
|---|---|---|
| Start here | [step-by-step.md](step-by-step.md) | run the whole tool, step by step, from install to your project's release |
| 1 | [overview.md](overview.md) | know what code-forge is, the problem it solves, who it is for, and what it is not |
| 2 | [concepts.md](concepts.md) | look up a word: block, level, lane, tier, S1/S2, waiver, ledger, budget, block kind, closed book, plan approval, owner rule, autopilot grant, known fix… |
| 3 | [how-it-works.md](how-it-works.md) | follow the full workflow from a brief to a closed block (plan approval, parallel review, the escalation ladder, the rules the orchestrator keeps), and see who does what and where state lives |
| 4 | [getting-started.md](getting-started.md) | install it, answer `init`, install the recommended tools (`code-forge tools`), run `doctor`, set a budget, upgrade, and read or report errors (`code-forge logs`) |
| 5 | [tutorial-first-test.md](tutorial-first-test.md) | run one real end-to-end test: build the code-forge marketing site in a new repo |
| 5a | [review-only.md](review-only.md) | only review code you already wrote: a branch, uncommitted work or some files, with CI exit codes |
| 5b | [autopilot.md](autopilot.md) | step away while a run goes on: grant a delegate a few decisions for a set time, and review the live log (Binnacle and Full log) when you return |
| 5c | [brief-mode.md](brief-mode.md) | code one small task from a brief, with no plan: a brief-mode run with an outside reviewer, related tests, worktrees, the context pack and the done file, step by step |
| 6 | [examples/marketing-site/brief.md](https://github.com/ricardov03/code-forge/blob/main/docs/examples/marketing-site/brief.md) | copy the brief the tutorial uses (on GitHub; not in the npm package) |
| 7 | [marketing.md](https://github.com/ricardov03/code-forge/blob/main/docs/marketing.md) | read the product story: the problem, the promise, the honest limits (on GitHub; not in the npm package) |

New to the tool? Start with [step-by-step.md](step-by-step.md), then do 5. Keep 2 open as a glossary. Only want reviews? Read 4,
then 5a. Going away while a run goes on? Read 5b. One small task, no plan? Read 5c.

## The unattended MVP flow (1.0.0)

1.0.0 joins the pieces into one flow: brief → architecture interview → plan → design review →
MVP cut → one owner scope approval → autopilot builds the blocks → one full feature review →
local release with a run check → phase 2. Read the pages in this order:

| Page | Read it when you want to… |
|---|---|
| [mvp.md](mvp.md) | run `/code-forge mvp`: estimates, `mvp cut`, the owner-only `mvp approve` and `mvp drop`, the soft clock and four-hour reports, `mvp status`, `mvp release`, `mvp next` (phase 2 with L2 debt) and the no-clock `mvp start` |
| [architecture-step.md](architecture-step.md) | record the stack interview with `code-forge architect`, check decisions, preview and apply foundations |
| [architecture-packs.md](architecture-packs.md) | see what a stack pack holds (packages, rules, checks) and how the shipped Laravel pack is selected |
| [spec-by-reference.md](spec-by-reference.md) | keep the brief's exact strings as numbered `S#` specs that plans and coder briefs cite |
| [plan-regressions.md](plan-regressions.md) | declare the prior behaviour of a command, flag or endpoint a plan changes |
| [design.md](design.md) | review every page as portable HTML: `design init/check/status/build/open`, `design review import`, the owner-only `design approve`, shared tokens and assets under a hash lock, and the offline gallery (approved as a wireframe; its final look comes after 1.0.0) |
| [memory.md](memory.md) | turn on or off the local lesson memory and use `memory list`, `memory capture` and `memory audit` |
| [bench.md](bench.md) | measure an unattended MVP with `bench mvp` (frozen briefs, hidden acceptance) and reviewers with `bench review` (precision, recall, cost, latency) |
| [hook.md](hook.md) | review your own staged commits before they land with `hook install` |

## Feature pages

| Page | What it covers |
|---|---|
| [proof.md](proof.md) | red→green proof: signed rows, Go test proof, new APIs against zero-value base stubs, fixture and expectation-repair proofs |
| [whats-new.md](whats-new.md) | the Go changelog digest library, Markdown shape and size limits |
| [trivial-blocks.md](trivial-blocks.md), [trivial-gates.md](trivial-gates.md), [trivial-audits.md](trivial-audits.md) | the trivial lane: tiny risk-zero blocks, a warm pack and quick gates, a hashed 1-in-10 full audit |
| [low-risk-review.md](low-risk-review.md) | one review of the frozen block diff, two fix rounds then the L3 patch, for low-risk blocks only |
| [review-cache.md](review-cache.md) | reuse of approved reviews for identical content |
| [passive-review.md](passive-review.md) | the opt-in structural tier for notes and plans |
| [coder-inputs.md](coder-inputs.md) | what coders receive: context pack, skills, sensitive-path read denies |
| [types-gate.md](types-gate.md) | how `{changed_files}` feeds types gates and vet |
| [close-ownership.md](close-ownership.md) | how close accounts for files from other runs' closed blocks and imported releases |
| [report-found.md](report-found.md), [report-waste.md](report-waste.md) | found work and waste in `code-forge report` |
| [portable-deadlines.md](portable-deadlines.md) | built-in deadline flags on macOS and Linux |
| [machine-admission.md](machine-admission.md) | memory-pressure admission for compiles, proofs and coders |
| [worker-ledger-cache.md](worker-ledger-cache.md) | how workers cache ledger reads between tickets |
| [journey.md](journey.md) | the offline brief-to-land journey test that runs in CI |

Maintainer pages in the package: [speed-baseline.md](speed-baseline.md), [ci-macos.md](ci-macos.md),
[codex-transcript-identity.md](codex-transcript-identity.md).

## Maintainers (repo only)

These pages are for developing code-forge itself. The npm package does not ship them; the links
open them on GitHub:
[testing.md](https://github.com/ricardov03/code-forge/blob/main/docs/testing.md),
[proof-speed.md](https://github.com/ricardov03/code-forge/blob/main/docs/proof-speed.md),
[maintainer-lanes.md](https://github.com/ricardov03/code-forge/blob/main/docs/maintainer-lanes.md),
[maintainer-combine.md](https://github.com/ricardov03/code-forge/blob/main/docs/maintainer-combine.md),
[b1169-disk-fixtures.md](https://github.com/ricardov03/code-forge/blob/main/docs/b1169-disk-fixtures.md),
[release-0.27.0-audit.md](https://github.com/ricardov03/code-forge/blob/main/docs/release-0.27.0-audit.md)
(the 55 v0.27.0 entries, their documentation pages and code),
[marketing.md](https://github.com/ricardov03/code-forge/blob/main/docs/marketing.md) and
[marketing/code-forge-story.md](https://github.com/ricardov03/code-forge/blob/main/docs/marketing/code-forge-story.md)
(the marketing content bank: copy, lessons, what not to claim).

## Reference pages (already in the repo)

| Page | What it is |
|---|---|
| [reference/commands.md](reference/commands.md) | the generated command reference: per command its purpose, when to use it, flags, examples with real output, exit codes, the `--json` shape and related commands. [reference/commands.json](reference/commands.json) holds the same data for agents. Both come from the Go help table |
| [native-engine.md](native-engine.md) | how the Go engine starts commands and refuses cases it does not serve yet |
| [../CHANGELOG.md](../CHANGELOG.md) | what changed in each version; `## [Unreleased]` is the next one |
| [reference/config.md](reference/config.md) | every `.code-forge.yml` key, its type and default. Generated from `schema/code-forge.schema.json` |
| [../examples/recommended.yml](../examples/recommended.yml) | the recommended `.code-forge.yml`: the `init` file with a comment on each setting and every setting added since 0.26 at its default |
| [outcomes.md](outcomes.md) | specialist result fields, approval statuses, and the outcome seal and check commands |
| [pipelines.md](pipelines.md) | specialist steps, dependencies, and the pipeline status and next commands |
| [reference/blocks.json](reference/blocks.json) | the build blocks of this package and what each one owns |
| [privacy.md](privacy.md) | what the local error log holds (errors, warnings, the last command names), every cleaning rule, the AI check, the setup check (`--with-doctor`), known fixes, and how to turn the log off or delete it |
| [releasing.md](releasing.md) | for maintainers: record changes (`npm run changelog`) and known fixes (`data/known-fixes.json` and its Go test); release history lives only in CHANGELOG; releases update the optional README `Latest:` line; checks, commit, tag, manual publish, GitHub Releases, and the error-triage Action |
| [`skill/SKILL.md`](../skill/SKILL.md) and [`skill/references/`](../skill/references/) | the Agent Skill the orchestrator follows. The deepest and most exact description of the rules |

## Conventions in these pages

- `code-forge <verb>` is the CLI installed globally with `npm install -g @codedology/code-forge`
  (see [getting-started.md](getting-started.md#install); a per-project pinned install is covered
  there too). Inside the skill the same CLI is called `forge` (a shim at `skill/scripts/forge` that
  runs the package's `bin/code-forge` launcher, so Go first, like the `code-forge` command).
- `<run>` is a run id, `<slug>` is the project slug (`project.slug` in `.code-forge.yml`, else the
  folder name), `<id>` is a block id such as `B1`.
- "Not yet" marks something that is designed but not built. Nothing else on these pages is a plan.
