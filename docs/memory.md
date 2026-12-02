# Project memory

F012 is an optional Go module inside code-forge. `memory.enabled` defaults to true; set it to false to keep the original context-pack behavior. It needs no SQLite, LLM, network or separate service.

Lessons live in `.code-forge/memory/lessons.jsonl`, one typed JSON record per line: `id`, `text` (1–200 Unicode characters, one line), `files` (paths/globs), `tags`, `source_event`, `created` (RFC3339), `hits`. Optional `handwritten: true` protects a record from aging. Reads return ID order; writes sort IDs, files and tags under a lock and publish atomically. Invalid records are refused. Symlinked state is refused. The directory is local and normally ignored by Git; curated JSONL can be shared deliberately after checking its text.

`code-forge memory list [--json]` inspects the current project directory without changing lessons. `native/memory` exposes replaceable `Store`, `Capture`, `Pick` and `Audit` contracts. Hand-written `context.lessons` stays independent.

## Capture

`code-forge memory capture --run <id> [--json]` captures confirmed events for the current workspace. The signed ledger and signed review payloads are verified before use. Repeated review rules need a later approved review; failed gates need a later green result for that gate; waivers need a reason and finding evidence; flaky tests and repeated papercuts need a later block close. Unconfirmed or unsigned observations are ignored. Lessons retain only a short fix or reason, paths, tags and event counters, never transcripts or raw stderr. Keys deduplicate lessons; event counters make replay idempotent and count new occurrences. With memory disabled, capture writes nothing.

B1037 integration: consumes `autopilot.found` with `fingerprint`, `labels: [papercut]`, cumulative `seen >= 2`, `fix`, `evidence` and a fix `block`. The papercut producer is absent from this base; connect its queued fix block when combining wave b.

## Per-block selection

Context assembly captures confirmed run history automatically, then ranks lessons against owned and test file tokens using BM25 (k1=1.2, b=0.75) plus a glob-match bonus. Globs use path segments, with `**` matching zero or more directories. Equal scores sort by lesson ID; irrelevant lessons are omitted. `memory.budget_lines` defaults to 40. Hand-written `context.lessons` consumes that budget first; generated lessons fit only in space remaining under the existing `context.max_lines` cap. A zero budget stops generated injection. Memory disabled performs no memory reads/writes and preserves the original pack bytes.

Combine hookup: B1042 warm packs must include lesson-store contents and memory settings in any pre-assembly cache key, or assemble before the existing hash-based reuse check. The warm-pack change is absent from this base; the existing `Publish` hash interface is preserved.
