# Architecture stack packs

A stack pack records package recommendations, short rules and checks. Selection is
read-only: install, enable and check commands are data for the reviewed foundations
block, never commands run by the loader.

The Go module embeds `native/packs/packs/<stack>/pack.yml` and sibling assets. Its
logical asset root is `packs/<stack>/`. Go embedding cannot read outside its package.
Only shipped stacks are returned by `packs.List()`; test packs live in `testdata`.

```yaml
stack: example
packages:
  - name: vendor/package
    manager: composer
    dev: false
    when: money
    install: composer require vendor/package
    enable: []
    rules: [rules/money.md]
    checks:
      - id: money-test
        command: vendor/bin/pest --group=money
        category: money
        machine: true
    facts: 'Package claim; cite the upstream documentation URL here.'
```

Required entry fields are unique `name`, `manager` (`composer`, `npm`, `go`, `none`),
`when`, nonempty `install` and `facts`. Check IDs are unique across a pack and need
nonempty commands and a category: auth, money, tenant, migrations, types, style,
arch, other. `machine: false` denotes a review obligation, not executable proof.
Rules and optional `templates` are relative existing asset paths without traversal.
`post_update` commands are printed advice, never composer script mutations.
An optional `docs_mcp: {name: ..., command: ..., args: [...]}` reserves the data
boundary for B1056; loading does not prove that a docs MCP is registered or answers.
Unknown YAML fields and multiple YAML documents are refused.

`when` accepts `always`, named flags, `!`, `&&`, `||` and parentheses. Precedence is
negation, AND, OR. Every expression is validated, including unselected branches.
Missing flags are false; unknown flag names in packs or answers are errors.
`packs.KnownFlags()` supplies the sorted vocabulary: money, multi_tenant, inertia,
vue, react, livewire, mobile, api, auth, search, files, realtime, i18n, audit,
primevue and locks. Interview answers must map onto this plain `packs.Flags` map;
that adapter is the B831/combine hookup, with no dependency on archdoc types.

Go consumers call `packs.Load(stack)`, `pack.Select(flags)`, and
`pack.ReadAsset(relativePath)`. Selection preserves YAML package/check order and
returns rule/template paths once in first-use order. `pack.ShowJSON(flags)` returns
stable indented JSON with a trailing newline; `packs.List()` sorts stack names.
This is the serialization boundary for the architecture lane's
`architect packs list | show <stack> [--answers <yaml>] [--json]` hookup; this lane
adds the library, not the architect verb. Install/apply and live MCP execution are
separate reviewed foundations work (B834/B1056).

## Laravel pack (B833)

Upstream package names and install commands were checked on 2026-12-02. Commands
are recommendations, not version locks; Composer must resolve compatibility with
the project's PHP/Laravel versions. The current Pest docs require PHP 8.4+;
foundations must choose a compatible Pest release and explicitly plan any PHPUnit
migration instead of removing dependencies automatically.

| Entry | Selection | Reason and upstream install evidence |
| --- | --- | --- |
| laravel/boost (dev) | always | Version-aware guidelines and MCP; [Boost](https://laravel.com/docs/12.x/boost) |
| spatie/laravel-data | always | One DTO validation/response contract; [Data](https://spatie.be/docs/laravel-data/v4/installation-setup) |
| spatie/laravel-typescript-transformer | always | Generate frontend types from PHP; [Transformer](https://spatie.be/docs/typescript-transformer/v3/laravel/installation-and-setup) |
| pestphp/pest (dev) | always | Behaviour and architecture tests; [Pest](https://pestphp.com/docs/installation) |
| laravel/pint (dev) | always | Consistent style via `--test`; [Pint](https://laravel.com/docs/12.x/pint) |
| larastan/larastan (dev) | always | PHPStan level 6, no baseline; [Larastan](https://github.com/larastan/larastan) |
| lorisleiva/laravel-actions | always | Explicit domain operations; [Actions](https://www.laravelactions.com/2.x/installation.html) |
| laravel/wayfinder | inertia | Typed routes; [Wayfinder](https://github.com/laravel/wayfinder) |
| brick/money | money | Exact arithmetic and explicit currency; [Money](https://github.com/brick/money) |
| tenant-context (none) | multi_tenant | One project-owned seam and two-tenant tests per model |
| production-test-db (none) | money or locks | Exercise real production-engine locking semantics |
| laravel/sanctum | mobile or api | Token expiry; documented install is `php artisan install:api`; [Sanctum](https://laravel.com/docs/12.x/sanctum) |
| spatie/laravel-activitylog | audit | Auditable domain changes; [Activity Log](https://spatie.be/docs/laravel-activitylog/v4/installation-and-setup) |
| laravel/scout | search | Search abstraction; foundations chooses driver; [Scout](https://laravel.com/docs/12.x/scout) |
| primevue, @primeuix/themes | vue | One component library and theme preset; [PrimeVue install](https://v4.primevue.org/vite/) |

The entries above are in selection order. `manager: none` represents a project
setup task and prints the obligation; it cannot make the gate pass by itself.
PrimeVue defaults apply to Vue; the interview/apply adapter must resolve explicit
alternative UI choices before using this default. The pack does not install the
optional Wayfinder Vite plugin; it enables `wayfinder:generate` and documents the
integration choice. No external package is installed when loading or selecting.

Copy `Selection.Templates` with `ReadAsset` into the project at the listed paths.
Never overwrite existing project files without foundations review. The included
`phpstan.neon` activates Larastan and Carbon extensions with level 6. Every check
command runs from the project root. `scripts/code-forge/phpstan.php` refuses a
`phpstan-baseline.neon` file or a reference in project Neon configuration (including
nested directories, excluding vendor/node_modules/.git) before running
`vendor/bin/phpstan analyse --level=6`. Pint uses `vendor/bin/pint --test`.

The TypeScript check requires a configured v3 transformer provider, explicitly
set to write `resources/js/types/generated.d.ts`. It snapshots that file, runs
`typescript:transform`, compares bytes and restores the snapshot even on failure.
It fails for a missing contract, generation errors or drift. Foundations must
configure the provider: installing the package alone generates no DTO contract.
Boost runs `boost:install`; `post_update: [php artisan boost:update]` is printed
advice to add a Composer post-update hook, never an automatic composer.json edit.
The Boost check verifies `.mcp.json` registers `php artisan boost:mcp`, not liveness.

Pest templates live in `tests/Arch/` and run with `--group=arch`. They check no
Form Request subclasses, the AsAction contract, exact Brick arithmetic, monetary
migration fields, the test database engine and tenant boundaries. The migration
helper recursively scans direct Blueprint column declarations, requires bigint
`*_minor` plus a string/char `*_currency`, and matches monetary suffix words
without treating `feedback_score` or `total_weight` as money. Extend its field
vocabulary for the domain and add checks for raw SQL or dynamic declarations;
it is a starter check, not proof about all possible monetary columns. The tenant template fails
until foundations replaces it with cross-tenant read/write tests for every model.
Set `CODE_FORGE_PRODUCTION_DB_ENGINE` to the real PDO driver (e.g. mysql or pgsql)
and provision an isolated test database; money/lock tests refuse SQLite.
Sanctum's effective expiration must be an integer or numeric integer string from
1 through 129600 minutes; booleans, null and fractional values fail.

Money, auth, tenant and migrations checks are all `machine: true`. Date formatting
and UI cohesion checks are `machine: false` and must enter briefs and review.
Rules are each under 40 lines. DTO validation, backend money/date formatting,
TenantContext, one component per job and `resources/css/tokens.css` are defaults
for foundations to implement, not claims the loader has enforced in an app.
Rector and live docs MCP probing remain separate work (B1056 for the latter).
