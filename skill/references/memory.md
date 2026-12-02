# Local lesson memory

`memory.enabled` defaults on. Disable it to preserve the original context pack. Memory is project-local Go code: no external service or model. Inspect `.code-forge/memory/lessons.jsonl` with `code-forge memory list --json`; use short, single-line lessons (at most 200 characters). Keep private material out of shared lessons. `context.lessons` remains the hand-written source.

Run `memory capture --run <id> --json` to learn from verified, confirmed events. Observations alone do not qualify: a fixed/waived review, green gate, or closed fix supplies confirmation. Replay is safe; memory off skips capture. B1037 papercuts require a repeated snapshot with a fix, evidence and a closed fix block.

Context assembly captures confirmed history and picks lessons for the owned/test files. `memory.budget_lines: 40` is the default; hand-written `context.lessons` goes first. BM25 plus path globs ranks the remainder with deterministic ID ties. The existing context cap wins; budget 0 stops generated injection. B1042 warm-pack reuse must check the newly assembled content hash (or include memory inputs in an earlier cache key).

Use `memory audit --json` for per-pack tokens, selected IDs, distinct-run usage and idle runs. Publication ages only explicitly generated lessons after `memory.age_after_runs: 20` distinct later runs without use. Repeated packs in one run do not advance age. Hand-written records and `context.lessons` are protected. `audit --age` reapplies the configured threshold; memory off skips capture, picks, usage and aging.
