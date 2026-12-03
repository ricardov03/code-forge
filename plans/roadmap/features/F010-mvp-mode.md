---
id: F010
title: MVP Mode
status: planned
area: Workflow
value: high
cost: medium
summary: Give a project, approve design and a 24 h scope once, and code-forge delivers a released MVP that runs locally, unattended. Target release 1.0.0.
updated: 2026-12-02
---

# F010 · MVP Mode

## The idea
Owner, 2026-11-14: "MVP Mode: A fast workflow that allow us to generate a prototype in 24H."

Owner, 2026-11-19: "We start the plan and enforcement. The interview push the Design of all the desired pages in the MVP version of the project. MVP means we define the whole project scope, and AI analyze what we can accoumplish in 24 hours after the plan approval. The MVP requires plan, enforcement and design approved, then AI analyze the whole platform goal, identify the best MVP scope in 24 hours or less and deliver this MVP in autopilot until release in that time."

## Owner decisions (interview 2026-11-19)
| Question | Answer |
|---|---|
| Who approves the 24 h MVP scope? | The owner, once. The AI shows the cut (in / out list, risks); after OK the autopilot clock starts. |
| What is "delivered"? | Released in the repo and runs locally. Deployment comes later. |
| Which pages get a design? | All pages of the full project scope. The MVP builds a subset; later phases reuse the approved designs. |
| What if 24 h end with work left? | Keep going until the MVP scope is done, and report the overrun. |

## Flow (draft from owner words)
1. Plan the whole project scope.
2. Harden ("enforcement") the plan.
3. Architecture step (F014): stack, UI library, stack defaults.
4. Design every page of the full scope; owner approves.
5. AI picks the best MVP cut that fits 24 h; owner approves once.
6. Autopilot builds, reviews, lands and releases the MVP with no human input.

## What the studies say

### Picking the cut
- **Story mapping (Patton).** The backbone of user activities is all needed. Its top stories form the walking skeleton. Each release is a horizontal slice across the map (https://jpattonassociates.com/the-new-backlog/). For MVP Mode: the cut is the first slice, across every activity, not one finished module.
- **Walking skeleton (Cockburn).** A tiny end-to-end function that links the main architecture parts and grows, not thrown away (wording widely quoted; original not fetched, unverified; https://henricodolfing.com/2018/04/start-your-project-with-walking-skeleton.html). This argues for "promote", not "throw away".
- **MoSCoW (DSDM).** Must haves are at most 60% of the time box effort; Could haves about 20% as the buffer. The split is by effort, not by count (search snippet, unverified; https://www.agilebusiness.org/?p=1907).
- **RICE (Intercom).** Reach × Impact × Confidence ÷ Effort. Confidence 100/80/50%; under 50% is a "moonshot" (https://www.intercom.com/blog/rice-simple-prioritization-for-product-managers/). Useful to rank stories inside one activity.
- **Shape Up.** Appetite: fix the time first and shape the scope to fit it. Fixed time, variable scope (https://basecamp.com/shapeup/1.2-chapter-03). Circuit breaker: no extension by default (https://basecamp.com/shapeup/2.2-chapter-08). Hill charts: uphill is unknowns, downhill is execution; a dot that stops moving is stuck (https://basecamp.com/shapeup/3.4-chapter-13). Scope hammering: nice-to-haves marked "~" (https://basecamp.com/shapeup/3.5-chapter-14).
- **Dependency first.** code-forge plans already carry `depends_on` and waves (`skill/references/plan.md:52`). The cut must be closed under dependencies: a story is in only if all it depends on is in.

### How wrong estimates are
- Planning fallacy: people predicted 33.9 days and took 55.5; only about 30% finished on their own estimate (https://en.wikipedia.org/wiki/Planning_fallacy).
- Cone of uncertainty: early software estimates can be off about 4× either way (https://en.wikipedia.org/wiki/Cone_of_Uncertainty). After plan, harden and design are approved, MVP Mode sits later in the cone, so the error is smaller, but not zero.
- METR time horizons: agents succeed near 100% on tasks under 4 minutes and under 10% on tasks over 4 hours (2025 models); horizons doubled about every 7 months (https://metr.org/blog/2025-03-19-measuring-ai-ability-to-complete-long-tasks/). METR warns measurements above 16 h are unreliable (https://metr.org/time-horizons/). So a 24 h MVP must be many small blocks, never one long task.
- METR trial 2025: experienced developers were 19% slower with AI while they believed they were 20% faster (https://metr.org/blog/2025-07-10-early-2025-ai-experienced-os-dev-study/). Lesson: estimate from measured times, not from feeling.

### code-forge's own timing history (repo docs, not runs)
- Old flow, one L1 block: about 35–45 min with review rounds (`plans/run-speed/dogfood-b116.md:18`).
- New flow: about 8–11 min wall per small block (`plans/run-speed/dogfood-b116.md:18,31`).
- A late full-suite failure costs about 10 min plus a round (`plans/run-speed/dogfood-b116.md:76-81`).
- Hand mutations cost 15–30 min of coder time per block (`plans/run-speed/mutation-research.md:18`).
- These are code-forge's own Go/Node blocks. A new web project has no history; its first estimate must use a default, then correct from the project's own `pace` report after the first blocks.

## Tools that exist today
Prices are monthly USD as shown on 2026-11-19.

| Tool | Output / how | Limits | Cost | Plan step or time box? |
|---|---|---|---|---|
| Bolt.new | Full-stack app in the browser, hosted on Bolt | Its platform; token-metered | Free 1M tokens; Pro $25 (https://bolt.new/pricing) | Plan Mode chat; no time box |
| Lovable | Web app on Supabase, hosted | Weak row-level security defaults; a 2025 CVE exposed many apps (unverified) | Pro $25 (unverified) | Plan Mode (https://lovable.dev/pricing); no time box |
| v0 (Vercel) | Next.js + shadcn/ui code, deploy to Vercel | Vercel stack only | Free; Plus $30 (https://v0.app/pricing) | None found |
| Replit Agent | Builds and hosts; Agent 3 self-tests up to 200 min | Hosted; cost grows with effort | Core $20; Pro $100 (https://replit.com/pricing) | Budget caps, checkpoints (https://docs.replit.com/billing/ai-billing) |
| Devin | PRs from a cloud VM | ACU limits; per-session limit pauses work (unverified) | Pro $20; Max $200 (https://devin.ai/pricing) | Interactive planning, auto-proceeds (unverified) |
| Factory Droids | CLI/desktop agent | Usage relative to plan | Pro $20 (https://factory.com/pricing) | Spec Mode: plan, approve, pick autonomy |
| Cursor cloud agents | VM per agent, branch + PR, many in parallel | Premium plan or higher | From $30 (https://cursor.com/pricing) | Spend limit only |
| GitHub Copilot coding agent | One PR per task | 59-min hard cap per session; GitHub only | Pro $10 (https://github.com/features/copilot/plans) | No |
| Claude Code | Local agent, plan mode, background agents | — | Pro $20 (https://claude.com/pricing) | Plan mode; no clock |
| Codex cloud | Isolated workspace per task, then PR | 5-hour and weekly usage windows | Plus $20 (https://learn.chatgpt.com/docs/pricing) | None found |
| Jules / Firebase Studio | Async tasks (15/day base) | Firebase Studio closing 2027 (unverified) | Google AI plans | Editable blueprint (unverified) |

## What no tool does yet
- Cut a full scope to fit a delivery clock, show the in/out list, and get one approval.
- Design every page of the full scope before any build.
- Limit by delivery time. Today's limits are money or session minutes.
- Warn that scope is at risk, offer to drop a Could, and report the overrun against the plan.
- Release through tests, independent review and security gates (the Lovable case shows the cost of skipping them).
- Plan parallel coders against a clock with a progress view like a hill chart.
- Keep the stack open: prototype builders lock hosting (v0 to Vercel, Lovable to Supabase, Replit and Bolt to their own).

## What code-forge already has
| Flow step | What exists | Where |
|---|---|---|
| 1. Plan | facts → author → harden → plan check → owner approval in plan mode | `skill/SKILL.md:41-44`; `skill/references/plan.md:3`, `:52`, `:54-62` |
| 1. Block sizing | `cases = 2 × clauses`, `lines = 26 × cases`; split above `budget.block_cases` (80) / `block_lines` (600) | `skill/references/plan.md:40`; `schema/code-forge.schema.json:525-538` |
| 1. Fast lane | Brief mode: no plan doc; rules lane by owned entries and `--lines` | `skill/SKILL.md:14`; `skill/references/plan.md:69-79`; `native/cmd/code-forge-native/run_start.go:584` |
| 2. Harden | L3 adversary loop; human answers; never delegated | `skill/references/harden.md:7`, `:26` |
| 3. Architecture | Not yet; F014 is researched | `plans/roadmap/features/F014-architecture-step.md` |
| 4. Design | website-kit phase 4: 3 directions, Final tab, `design-approve.mjs`; multi-page `design-site.mjs --manifest`; per-page approval lock; copy rule | `~/.claude/skills/website-kit/SKILL.md:17`, `:23`, `:25`, `:53-59`; impeccable `SKILL.md:19-21` |
| 4. Design approval is owner-only | `design:approve` and `plan:approve` in the autopilot fixed deny list | `native/cmd/code-forge-native/autopilot_cmd.go:481-482`; `skill/references/autopilot.md:51` |
| 5. Strictness per risk | Light blocks: ≤ 5 files, ≤ 300 lines; levels L0–L3 by risk | `native/cmd/code-forge-native/block_light.go:15-19`; `schema/code-forge.schema.json:58-63` |
| 6. Autopilot | `--until-done [--deadline] [--blocks]`; grant ends when blocks close or at the deadline; `extend`; binnacle doc with Status at a glance | `native/cmd/code-forge-native/autopilot_cmd.go:34`, `:52`, `:658-691`, `:868-901`; `native/autopilot/grant.go:62`; `skill/references/autopilot.md:7-13` |
| 6. Budgets | `--budget <category>=<usd>`, `--stop-at`; `budget.usd` with 80% warning | `autopilot_cmd.go:34`, `:718`; `skill/references/ledger.md:35-37` |
| 6. Parallel coders | `caps.coders` (default 2; owner uses 4) | `schema/code-forge.schema.json:300-303` |
| 6. Land | `block land` single or batch, `--push`, `--watch-ci`; `pr:merge` denied to the delegate | `native/cmd/code-forge-native/block_cmd.go:46-47`; `autopilot_cmd.go:483` |
| Timing data | `report` sections `pace` (open → close → land per block) and `run_time`; `wallMs` per block | `native/cmd/code-forge-native/report_cmd.go:39`, `:875-912`; `skill/references/ledger.md:13-25` |
| Release | Only code-forge's own `npm run release`. No release verb for a customer project | `package.json:33`; `docs/releasing.md` |

Gaps in code-forge: no scope-cut step, no soft target clock (the `--deadline` stops the grant; it does not report an overrun and go on), no scope-at-risk alert, no project release verb, no `mvp` mode flag.

## Draft design

### Commands
- `/code-forge mvp <brief>`: runs the whole flow below in one run.
- `forge mvp cut --plan <plan> --hours 24 [--coders 4] --out plans/<slug>/mvp-scope.md`: proposes the cut. Deterministic math, an L3 session only for the ranking text.
- `forge mvp approve --run <r>`: owner-only, at a terminal (like `autopilot start`). Records a signed `mvp.approved` row with the scope sha and the clock start.
- `forge autopilot start --run <r> --until-done --target <ISO> --blocks <in-list>`: `--target` is a new soft clock. Passing it never stops work; it writes `mvp.overrun` and reports.
- `forge mvp status --run <r>`: one screen (see Reports).
- `forge mvp drop --run <r> --block <id,...>`: owner-only confirmation drops blocks and their dependents from the approved scope.
- `forge mvp release --run <r>`: tag + CHANGELOG + "runs locally" smoke check.
- `forge mvp next --run <r>`: promote the released MVP Out list into phase 2 under the normal workflow.

### Steps and strictness
| Step | Who | Strictness |
|---|---|---|
| 1. Plan full scope | L3 author, facts first | Full. Every story gets a block id, `depends_on`, cases, lines. |
| 2. Harden | L3 adversary, owner answers | Full, but MVP stories first; Could stories may be `skipped`. |
| 3. Architecture (F014) | Interview, owner answers | Full. Decisions are hard to change later. |
| 4. Design all pages | website-kit / impeccable, owner approves | Full for all pages. The MVP builds a subset; later phases copy the rest. |
| 5. MVP cut | `forge mvp cut`, owner approves once | Clock starts at approval. |
| 6. Build | Autopilot, until done | L1 light blocks where risk is low; L2 full review on auth, money, data paths, migrations (`proof.tiers.high.paths`). Tests always on. No hand mutations. Security and review never skipped. |
| 7. Release | Autopilot | Full suite once, tag, local run check. No deploy. |

### `mvp-scope.md`
- Header: plan sha, design sha, clock hours, coders, estimate source (project `pace` or default).
- **In** table: block, story, activity (backbone column), MoSCoW, estimate min, depends on.
- **Out** table: block, story, why out (time / dependency / low RICE), phase it moves to.
- Math line: Must effort ≤ 60% of capacity; Should up to 80%; the rest is buffer. Capacity = hours × coders × utilisation, capped by the serial land queue.
- Risks: unknown estimates (no history), uphill blocks, external services.
- Walking skeleton check: every backbone activity has at least one In story.

### Estimate
- Per block minutes = lines / measured lines-per-minute from the project's `pace` report; default from code-forge history (8–45 min per block, `plans/run-speed/dogfood-b116.md:18,31`) until the project has 5 closed blocks.
- Re-estimate after each block close; the cut never changes on its own.

### Clock and reports
- Clock starts at `mvp.approved`. Shown as "elapsed / 24 h" and "blocks done / in".
- Every block close: update burn line (expected vs actual done at this hour).
- **Scope-at-risk alert:** when remaining estimate > remaining hours × 1.2, write `mvp.at_risk` and put it first in the binnacle and status. The delegate may not cut scope; it proposes "drop Could X, Y" for the owner.
- At 24 h with work left: write `mvp.overrun` with the blocks left and a new ETA; keep going (owner decision). Report again every 4 h.
- Final report: planned vs actual hours, per block estimate error, what slipped and why. Feeds F011.

### From MVP to the full project
- Promote, not throw away (walking skeleton). The Out blocks stay in the same plan, with designs already approved.
- `forge mvp next --run <r>` opens phase 2 from the Out list under the normal workflow.
- Blocks built light in the MVP get a "hardening debt" list: review rounds at L2 on high-risk paths before phase 2 lands on top.

## Open decisions
| Decision | Options | Recommendation |
|---|---|---|
| Strictness during the MVP build | A: light (L1) blocks, L2 only on high-risk paths / B: normal per-risk levels everywhere | A. Fast where safe; auth, money and data never light. |
| Exit path | A: promote the MVP into phase 2 blocks / B: throw away and rebuild | A. Walking skeleton evidence; designs and plan are already full scope. |
| Clock start | A: at MVP cut approval / B: at plan approval | A. Matches the owner's interview answer; plan, harden and design time are human-paced. |
| Overrun rule | A: keep going, report every 4 h, alert at risk / B: hard stop at 24 h (Shape Up circuit breaker) | A. Owner decided "keep going"; add the alert so the owner can drop scope. |
| Who may drop scope mid-run | A: owner only, from the alert / B: delegate drops Could stories itself | A. Scope is an approval, and approvals are never delegated today. |
| Estimate source for a new project | A: code-forge default, then the project's `pace` after 5 blocks / B: L3 guess per block | A. Facts over feeling (METR trial). |
| Release in the MVP | A: new `forge mvp release` (tag, CHANGELOG, local smoke) / B: owner releases by hand | A. Owner asked for "until release" with no human input. |
| Design depth for Out pages | A: full approved mocks for all pages / B: full mocks for In pages, wireframes for Out | A. Owner decision: all pages designed. Note the cost before the clock. |

## Related
- F014 Architecture step: step 3 of the flow; its decisions are fixed before the cut.
- F013 Work dashboard: shows the MVP clock, burn line and at-risk alert.
- F011 Reports: the final MVP report (planned vs actual, estimate error) is one of its views.

## Owner decisions (2026-11-19 10:51)
| # | Decision | Owner pick |
|---|---|---|
| 6 | Strictness | A: L1 light, L2 for auth, money, data and migrations. Full review only at block delivery. When parts build one section or feature, the full review runs once, after the last part |
| 7 | After the MVP | A: promote the MVP to the full project. Also: a "no clock" mode that runs the whole project until done, delivering module by module |
| 8 | Clock start | A: at MVP-cut approval |
| 9 | Reports | A: every 4 h + a scope-at-risk alert |
| 10 | Dropping scope | A: only the owner |
| 11 | Estimates | A: defaults, then the project's own pace after 5 blocks |
| 12 | Release | A: new `mvp release` command |

## Blocks

| Block | Goal | Depends on | State |
|---|---|---|---|
| B840 | MVP run mode: strictness profile | — | planned |
| B841 | parts of one feature: one full review after the last part | B840 | planned |
| B842 | estimates: defaults, then the project's own pace after 5 blocks | — | planned |
| B843 | `mvp cut`: the deterministic 24 h scope | B842 | planned |
| B844 | `mvp approve`: owner approval starts the clock | B843, B830 | planned |
| B845 | soft clock: 4 h reports, scope-at-risk alert, overrun | B844 | planned |
| B846 | `mvp status`: one screen | B845 | planned |
| B847 | `mvp drop`: only the owner drops scope | B845 | planned |
| B848 | `mvp release`: released in the repo and runs locally | B845 | planned |
| B849 | promote the MVP to the full project (`mvp next`) | B848, B841 | planned |
| B850 | no-clock mode: the whole project, module by module | B848, B844 | planned |
| B851 | `/code-forge mvp` flow in the skill and docs | B846, B847, B849, B850, B836 | planned |

## Release plan (2026-12-02)
Release plan: `plans/iteration/2026-12-02-release-plan.md`; blocks in `plans/pipeline.md` § "2026-12-02 sprint: unattended MVP".
Owner picked: page plan + full F010 MVP mode, split into releases. F010 is the 1.0.0 release; the releases before it build what it stands on.

| Release | What F010 gets from it |
|---|---|
| 0.29.0 Solid base | regression clause per touched command (B1034), 50 % spend warning (B1035), speed baseline (B1031) |
| 0.30.0 Speed | trivial lane, refuter + 2-round cap, block-diff review, review cache, auto brief/plan choice (B1041–B1053) |
| 0.31.0 Spec, architecture, memory | `S#` spec clauses (B1054–B1055), F014 architecture step B830–B837 + live docs MCP (B1056), F012 memory (B1057–B1060) |
| 0.32.0 Design review | all pages designed and approved through the F019 tool (B1061–B1068); owner signs in the terminal, autopilot never approves designs (owner decided 2026-12-02) |
| 0.33.0 Proof | MVP benchmark with hidden suites (B1069–B1070), scripted journey test (B1071) |
| **1.0.0 Unattended MVP** | B840–B851 + B1078 (design tool wiring), B1082 (speed levers in the MVP profile), B1079 (MVP acceptance run), B1080 (major-release audit), B1081 (README numbers) |

New blocks for 1.0.0:
| Block | Goal | Depends on | State |
|---|---|---|---|
| B1078 | MVP flow uses the design tool: scope from the plan, `mvp cut` refuses until `allApproved` | B843, B1067 | planned (1.0.0) |
| B1079 | MVP acceptance: one benchmark brief unattended to `mvp release`, 0 interventions | B851, B1070 | planned (1.0.0) |
| B1080 | major-release audit of all commands (owner rule B801/B802) | all 1.0.0 verbs | planned (1.0.0) |
| B1081 | README and site with measured numbers (row 49) | B1053, B1074, B1079 | planned (1.0.0) |
| B1082 | MVP strictness profile uses the 0.30 speed levers | B840, B1041–B1047 | planned (1.0.0) |
