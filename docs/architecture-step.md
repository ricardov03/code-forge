# Architecture decisions

`code-forge architect check [--file <path>] [--json]` validates
`docs/architecture.md` and prints decisions in file order. JSON includes each
id, area, decision, choice, date, status, superseded_by, do_not_revisit and line.
Invalid input exits 1 with its line; usage errors exit 2.

Keep the file at most 80 lines. Each area uses a level-two heading and a table:

```markdown
## Backend
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | existing stack | yes |
## Commands
- test: php artisan test
```

Ids are unique positive `A#` values. Status is `accepted` or `superseded by Ax`,
where Ax exists and the links have no cycle. Revisit is `yes` or `no` (JSON
`do_not_revisit: true`). Dates use YYYY-MM-DD; reasons stay on one line. Escape
a literal pipe as `\|`. Updates retain old rows so plans can cite their history.

## Interview

`code-forge architect [--answers <yaml>] [--update] [--json]` asks the stack and
domain questions in one round using init’s terminal prompts. Enter keeps each
recommendation. Without a terminal, `--answers` is required (exit 2, no file).
The backend defaults to the detected Laravel/PHP composer requirement or init
stack profile. PHP analysis is fixed at level 6 with no baseline.

```yaml
product: web app
# backend may be omitted to use composer.json
frontend: Inertia + Vue
ui:
  library: PrimeVue
  mode: styled
  tokens: resources/css/tokens.css
domain:
  money: true
  multi_tenant: true
  locks: true
  mobile_api: false
  auth: true
  search: false
  files: false
  realtime: false
  i18n: [es, en]
  audit: true
test_db: production engine
static_analysis: PHPStan level 6; no baseline
```

Money records brick/money, integer minor units/currency and backend formatting.
Money, tenant, auth and migration decisions have revisit no. Test DB defaults to
the production engine, including money/locking paths. Answers never install
packages; a foundations block handles installation under normal gates.

An existing file exits 1 without `--update`, leaving its bytes unchanged.
Updates can supply only changed fields: `ui: {library: OtherUI}` appends a new
row and marks the old UI library row `superseded by Ax`. Unchanged choices keep
their ids. Every output is validated before writing; the 80-line limit still
applies. JSON prints the resulting decision list.

## Planning and facts

Set `architecture.file: docs/architecture.md` in `.code-forge.yml` (new init
configs include it). Existing configs remain unchanged until opted in. Empty
or absent disables the plan requirement; brief-mode runs skip planning.
When missing, `plan check` exits 1 with `run code-forge architect first`.
The planning skill runs the interview before facts; the CLI's `plan` entry
point is `plan check`, so it refuses until the decision file is ready.

Cite decision ids in the plan’s Architecture decision section. Unknown ids
are refused. Tables may add a `forbid` column with semicolon-separated,
case-insensitive Go regular expressions, such as `float.*money; FormRequest`.
An invalid expression is refused with its architecture line number. If a
revisit-no decision matches the plan text, the plan is refused unless its
architecture section cites a newer decision in that row’s supersession chain.

Facts includes the architecture file as a source, including untracked changes.
A brief claim `decision A3` is verified against accepted rows in the sealed
snapshot; superseded or absent ids become NOT-FOUND. Invalid files become
UNVERIFIABLE. The configured path must stay inside the project for facts.

## Apply and foundations

Run `code-forge architect apply --dry-run` to preview ordered install and enable
commands. `--json` includes the planned files; dry-run writes nothing. Apply
requires a valid decision file and a supported pack (detected from accepted
backend decisions, or selected with `architecture.pack`). Set `architecture.file`
to use a different decision file.

`code-forge architect apply` copies the selected rules to `docs/rules/<stack>/`,
adds them to `context.rules`, and copies check templates without overwriting
project modifications. Each machine check becomes a `gates.custom` entry with
its category and `hard: true`. Existing commands with the same id must match.
Repeated apply is byte-stable. Composer/npm manifests and lock files are never
written and install commands are never executed by apply.

One `code-forge:foundations` pipeline step gets the next free lowercase block id.
Its `.code-forge/foundations/<id>.md` brief lists commands in pack order;
`<id>.acc.yml` lists package facts and one clause per selected machine check,
including Boost MCP, PHPStan level 6 without a baseline, architecture checks and
money checks when selected. Open this block with that brief and acceptance file,
install the packages, then run normal gates before closing it. Apply prepares
checks; the foundations coder implements the project-specific seams they require.

Old custom entries remain soft by default (`hard: false`, `category: other`).
`code-forge config fix` adds those explicit defaults without changing commands.
See [the config example](../examples/architecture.yml).

## Machine rules before commit

Run `code-forge gates precommit [--json]` before review and commit. It runs only
hard custom checks, names every failure and exits 1 if any fails. Checks use the existing `gates.timeout_s` deadline (default five minutes). Ordinary gates and land also run hard checks even when
`gates.kinds` omits them. Auth, money, tenant and migrations categories are always
hard; configuring one as false prints a warning naming it.

Close reruns hard checks on the current project content, including when there is
no fixed test gate. A green record or a review waiver cannot bypass this check.
Agent and autopilot waivers for hard check ids are refused without a ledger write.
The coder pack carries the exact precommit command and ids. Review preparation
runs those same checks before contacting the reviewer; only a passing result is
reported as passed in the packet. Review rounds are unchanged.

## Soft rules and promotion

`code-forge architect rules [--json]` lists selected checks and prose-only rules
once, with stable `id`, accepted `decision`, `machine` and `check_id` fields.
A machine rule names its gate; a soft rule has an empty check id. The
`machine: false` rows form the promotion list for future machine checks.
Rules link to the relevant accepted domain/UI/stack decision, falling back to
the accepted backend or first accepted decision when there is no narrower row.

Coder and reviewer context include an `architecture decisions` section with only
accepted rows and soft rules. Machine checks stay in the gate list. An accepted
UI design-source, board or tokens row also produces a `design-source: A# ...`
line. Ordinary projects without a decision file keep their existing context;
a malformed decision file is refused. Configured context paths stay local to
the project, including through symlinks.

Architecture review findings may carry `category: architecture` and `decision: A2`.
The `decision` annotation may be absent or null on every provider path, including
Codex strict output and light batch reviews. When populated, it must be an `A#` id.
The review validates that the id belongs to the project's accepted decisions;
unknown and superseded ids are refused with the id in the diagnostic.

## Live library documentation

A stack package can declare `docs_mcp` with a server `name`, executable `command`
and `args`, plus a documentation `tool` and its `arguments`. The Laravel pack
uses Laravel Boost (`php artisan boost:mcp`) and its `search-docs` tool.

`architect apply` registers selected servers in `.mcp.json`, preserves unrelated
servers, and refuses conflicting same-name registrations. It adds a hard
`docs-<server>` custom gate and a live-response foundations acceptance clause.
Dry-run previews registration without writing it. Repeat apply is byte-stable.

`code-forge architect docs-check [--server <id>] [--timeout-ms <n>] [--json]`
verifies registration, initializes the stdio server, discovers its tools, and
calls the declared documentation tool. The result must contain nonempty text;
protocol errors, missing tools, empty/error results, process failures and
non-answering servers exit 1. The default deadline is 10 seconds per server;
`--timeout-ms` accepts 1..60000. Pack loading, apply and context generation never
start the MCP. Only this explicit check makes a live request.

The coder brief names the `docs-MCP` and instructs using it for library APIs and
signatures. Unit tests provide a fake executable and never access the network.

Interview selections share one pack adapter: frontend selects Inertia/Vue/React/
Livewire flags; `UI library: PrimeVue` selects `primevue`; tenant selects
`multi_tenant`; mobile/API selects both `mobile` and `api`. Disabled and
superseded decisions never select optional packages.

Inspect embedded packs with `code-forge architect packs list` or
`code-forge architect packs show laravel --json`. Add `--answers answers.yml`
to preview the same optional-package selection as the architecture interview.
JSON preserves pack order and includes packages, rule files, check categories
and machine status. An unknown stack prints the available stack names.

Hard checks run before trivial review tickets are queued and before frozen
block-diff review, including cache eligibility. Close reruns the current hard
checks even when review approval came from cache. Auth, money, tenant and
migrations findings cannot be waived through agent or autopilot paths.

Review-cache context includes the accepted architecture decisions and their
metadata hash. Decision changes invalidate ordinary and frozen approvals.
Frozen file-check answers and refuter packets preserve optional nullable
`decision` annotations and `category: architecture`.

Facts built for a run retain the exact Specs reference (facts path and hash,
source path and hash, S# ids). Trivial/warm packs and block brief pointers carry
it in both brief and plan modes. Run start also attaches a matching standard
`plans/<task>.facts.md` or sibling facts sheet for `--task`; stale Specs require
rebuilding facts. Brief runs without Specs keep their existing checks.

Frozen exports contain reviewed files only. Their hard checks and architecture
decision validation use the live project root while the source diff stays
frozen; cache identity includes that current architecture context.
