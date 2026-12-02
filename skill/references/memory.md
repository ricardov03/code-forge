# Local lesson memory

`memory.enabled` defaults on. Disable it to preserve the original context pack. Memory is project-local Go code: no external service or model. Inspect `.code-forge/memory/lessons.jsonl` with `code-forge memory list --json`; use short, single-line lessons (at most 200 characters). Keep private material out of shared lessons. `context.lessons` remains the hand-written source.

Run `memory capture --run <id> --json` to learn from verified, confirmed events. Observations alone do not qualify: a fixed/waived review, green gate, or closed fix supplies confirmation. Replay is safe; memory off skips capture. B1037 papercuts require a repeated snapshot with a fix, evidence and a closed fix block.
