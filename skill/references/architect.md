# Architecture interview

Run `code-forge architect` before facts for a new project. Without a terminal,
provide `--answers answers.yml`. Ask the owner in one round: product shape;
detected backend and version; frontend; UI library, styled/unstyled mode and
tokens path; domain flags (money, multi-tenant, locks, mobile/API, auth, search,
files, realtime, i18n languages, audit); test database; static analysis.

Enter keeps the displayed recommendation. The backend comes from init’s stack
profile and composer requirements. Test DB defaults to the production engine;
PHP uses PHPStan level 6 with no baseline. Money uses brick/money with integer
minor units and a currency. Money, tenant, auth and migrations have revisit no.

Check the result with `code-forge architect check`. An existing file requires
`--update`: supply only changed fields to append new ids and supersede their
previous accepted rows. History remains available to old plans. When the
80-line limit is reached, stop and review the architecture with the owner.
See [answers format](../../docs/architecture-step.md).

Apply decisions with `code-forge architect apply [--dry-run] [--json]`.
Preview first when inspecting an existing project. Apply prints install/enable
commands, copies selected rules and check templates, and adds one foundations
pipeline step. It does not execute installs or write package manifests/locks.
The foundations brief and acceptance live under `.code-forge/foundations/`;
open that block under normal gates. Repeated apply is byte-stable, and differing
project templates or same-id custom commands are refused instead of overwritten.
`architecture.file` defaults to `docs/architecture.md`; `architecture.pack`
selects the embedded pack. Machine checks carry `category` and `hard: true`.

Selected docs MCP declarations are registered by apply in `.mcp.json`, with one
hard `docs-<server>` gate in the foundations block. Use
`code-forge architect docs-check [--server <id>] [--timeout-ms <n>] [--json]`
to prove a live documentation response (default deadline 10 seconds per server).
An error, empty response or timeout fails the gate. The coder context names the
`docs-MCP`; use it for current library API signatures. Apply itself starts no
server and executes no install command (B1056).

The accepted interview choices drive pack selection, including the UI library
and both mobile/API flags. Superseded choices do not select packages.

Use `architect packs list` and `architect packs show laravel --answers answers.yml
--json` to inspect the selected pack before applying it.
