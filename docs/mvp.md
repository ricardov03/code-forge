# MVP mode

## Strictness profile

Start with `code-forge run start --mode mvp`. MVP is a run mode because
brief/plan already describe how planning is selected; its build policy is stored
as `mvp_profile` in the run snapshot at start. Reloading project configuration
cannot change that frozen profile. No project config key is needed.

Small low-risk blocks use the existing L1 light kind (up to five exact files and
200 forecast lines). `block open` selects the level when `--level` is omitted.
Explicit higher levels are preserved. Auth, money, security, migration and
`proof.tiers.high.paths` ownership use code blocks at L2 or higher. Broad or
uncertain ownership and larger changes use full review too. Configure data paths
in `proof.tiers.high.paths` before starting the run.

Tests are required. Independent review and security checks remain in force;
MVP never opts into hand mutations or bypasses a gate. Plan, harden, architecture
and owner design/scope approvals retain their existing full workflow. This flag
selects build strictness; it does not approve scope or start the MVP clock.
