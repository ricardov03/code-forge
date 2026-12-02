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
