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
