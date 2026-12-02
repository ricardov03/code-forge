# Stack packs in architecture work

Use shipped stack packs to select day-1 packages and checks for a foundations
block. Read [the format](../../docs/architecture-packs.md) before changing pack data.

The Go API is `packs.List`, `packs.Load`, `Pack.Select(packs.Flags)`, `ReadAsset`,
and `ShowJSON`. Map interview flags explicitly (`multi_tenant`, `mobile`, `api`,
`inertia`, `vue`, etc.); unknown names are refused. Preserve returned order.
Do not infer that a returned command ran: package facts, installs, rule/template
copies, enables and machine checks require separate foundations evidence.
Carry checks with `machine: false` into briefs and reviewer obligations.
`post_update` is printed advice and docs MCP declarations are not live proof.

## Laravel foundations (B833)

Use the returned rules and templates in their relative paths. Commands assume the
project root. `manager: none` entries are project-owned setup tasks, not dependency
installs. Composer can resolve compatible versions; do not remove a project's
PHPUnit dependency automatically to install Pest. Plan that migration explicitly.
Configure the TypeScript transformer provider to write
`resources/js/types/generated.d.ts` and commit it before running the drift gate.
Replace `TenantBoundaryTest.php`'s failing stub with actual cross-tenant fixtures
for every tenant model. Set `CODE_FORGE_PRODUCTION_DB_ENGINE` to the production
PDO driver and provision an isolated database for tests. Never weaken these gates.
Print the Boost `post_update` advice; never write Composer hooks automatically.
The MCP registration check proves configuration only; B1056 proves live responses.
