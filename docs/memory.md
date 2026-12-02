# Project memory

F012 is an optional Go module inside code-forge. `memory.enabled` defaults to true; set it to false to keep the original context-pack behavior. It needs no SQLite, LLM, network or separate service.

Lessons live in `.code-forge/memory/lessons.jsonl`, one typed JSON record per line: `id`, `text` (1–200 Unicode characters, one line), `files` (paths/globs), `tags`, `source_event`, `created` (RFC3339), `hits`. Optional `handwritten: true` protects a record from aging. Reads return ID order; writes sort IDs, files and tags under a lock and publish atomically. Invalid records are refused. Symlinked state is refused. The directory is local and normally ignored by Git; curated JSONL can be shared deliberately after checking its text.

`code-forge memory list [--json]` inspects the current project directory without changing lessons. `native/memory` exposes replaceable `Store`, `Capture`, `Pick` and `Audit` contracts. Hand-written `context.lessons` stays independent.

## Capture

`code-forge memory capture --run <id> [--json]` captures confirmed events for the current workspace. The signed ledger and signed review payloads are verified before use. Repeated review rules need a later approved review; failed gates need a later green result for that gate; waivers need a reason and finding evidence; flaky tests and repeated papercuts need a later block close. Unconfirmed or unsigned observations are ignored. Lessons retain only a short fix or reason, paths, tags and event counters, never transcripts or raw stderr. Keys deduplicate lessons; event counters make replay idempotent and count new occurrences. With memory disabled, capture writes nothing.

B1037 integration: consumes `autopilot.found` with `fingerprint`, `labels: [papercut]`, cumulative `seen >= 2`, `fix`, `evidence` and a fix `block`. The papercut producer is absent from this base; connect its queued fix block when combining wave b.
