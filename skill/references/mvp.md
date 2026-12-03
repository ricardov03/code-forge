# MVP mode

Estimates name `default` until five usable closed project blocks, then `pace`.
Default: ceil(forecast lines / 10), clamped to 8–45 min. Project pace: aggregate
forecast lines / measured first-open-to-last-close minutes; estimate ceil(lines /
pace), minimum one minute. An open/reopened block is excluded until closed.
See [MVP guide](../../docs/mvp.md).

Run `code-forge mvp cut --plan <full-plan> --hours 24 --coders 4` before scope
approval. Read both In/Out and risks; the same-stem JSON is the version 1 contract.
Capacity uses 75% utilisation and is capped at one serial land / five minutes.
Must ≤60%, total In ≤80%; dependencies are included as a group. Every activity
needs an In story (`walking_skeleton_missing` otherwise). Optional plan columns:
`story`, `activity`, `moscow`, `page`. Defaults: block id, General, Should.

Populate the full design scope with `code-forge design init --plan <full-plan>`.
Every page id, including Out pages, needs an owner-approved design via
`code-forge design approve --from <review>`. The cut synchronizes unique page ids
in plan order and refuses `mvp_design_not_approved` until the same report as
`design status --json` has `allApproved: true`; it writes no cut on refusal.
`design_sha` is that report's input hash. Missing page ids refuse
`design_scope_missing`; use a `page` column with kebab-case screen ids.
