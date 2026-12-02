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
