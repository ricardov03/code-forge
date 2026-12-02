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
