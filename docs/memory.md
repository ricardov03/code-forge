# Project memory

F012 is an optional Go module inside code-forge. `memory.enabled` defaults to true; set it to false to keep the original context-pack behavior. It needs no SQLite, LLM, network or separate service.

Lessons live in the primary worktree’s `.code-forge/memory/lessons.jsonl`; linked Git worktrees resolve the shared Git common directory and use that same store. Non-Git projects retain their project-local store. The usage journal and aging counters share the same location. Lessons use one typed JSON record per line: `id`, `text` (1–200 Unicode characters, one line), `files` (paths/globs), `tags`, `source_event`, `created` (RFC3339), `hits`. Optional `handwritten: true` protects a record from aging. Reads return ID order; writes sort IDs, files and tags under a lock and publish atomically. Invalid records are refused. Symlinked state is refused. The directory is local and normally ignored by Git; curated JSONL can be shared deliberately after checking its text.

`code-forge memory list [--json]` inspects the current project directory without changing lessons. `native/memory` exposes replaceable `Store`, `Capture`, `Pick` and `Audit` contracts. Hand-written `context.lessons` stays independent.

## Capture

`code-forge memory capture --run <id> [--json]` captures confirmed events only from the named run in the current workspace. Other runs’ candidates and occurrence counts are excluded. The signed ledger and signed review payloads are verified before use. Repeated review rules need a later approved review; failed gates need a later green result for that gate; waivers need a reason and finding evidence; flaky tests and repeated papercuts need a later block close. Unsigned observations are ignored. JSON capture output includes `captured` and a `candidates` array: each trusted candidate has an ID, kind and disposition in `reason` (`captured`, `already_captured`, `no_confirmation`, `insufficient_scope_count`, `insufficient_occurrences`, `missing_evidence_or_identity`, `missing_fix_block`, or `handwritten_lesson`). Review candidates include `scope_count`. Disabled capture reports `disabled: true` with no candidates. Lessons retain only a short fix or reason, paths, tags and event counters, never transcripts or raw stderr. Keys deduplicate lessons; event counters make replay idempotent and count new occurrences. With memory disabled, capture writes nothing.

Successful native `run end` captures the ended run’s confirmed lessons through the same verified-event adapter used by `lane combine`. It uses the recorded workspace and frozen memory configuration, even when invoked from another directory. Frozen `memory.enabled: false` skips capture without creating a lesson store. The last block’s confirmed lessons therefore reach the shared store without another context pack.

After run-end capture, combining that run into a linked worktree’s shared store adds no duplicate lessons or hits. A separate integration store imports each confirmed event once; later combine retries add nothing. Capture failures are warnings after the run has ended. Correct the cause, then retry `memory capture --run <id>` from the recorded workspace.

Escaped-review draft capture also stays within the triggering run. A failed gate uses its run identity; a git-revert outcome uses the run of its selected prior review. Unattributed legacy outcomes cannot replay historical runs into drafts.

B1037 integration: consumes `autopilot.found` with `fingerprint`, `labels: [papercut]`, cumulative `seen >= 2`, `fix`, `evidence` and a fix `block`. The papercut producer is absent from this base; connect its queued fix block when combining wave b.

## Per-block selection

Context assembly captures confirmed run history automatically, then ranks lessons against owned and test file tokens using BM25 (k1=1.2, b=0.75) plus a glob-match bonus. Globs use path segments, with `**` matching zero or more directories. Equal scores sort by lesson ID; irrelevant lessons are omitted. `memory.budget_lines` defaults to 40. Hand-written `context.lessons` consumes that budget first; generated lessons fit only in space remaining under the existing `context.max_lines` cap. A zero budget stops generated injection. Memory disabled performs no memory reads/writes and preserves the original pack bytes.

Combine hookup: B1042 warm packs must include lesson-store contents and memory settings in any pre-assembly cache key, or assemble before the existing hash-based reuse check. The warm-pack change is absent from this base; the existing `Publish` hash interface is preserved.

## Audit and aging

`code-forge memory audit [--json] [--age]` reports the recorded token estimate for every published pack, its selected lesson IDs, and per-lesson distinct-run hits and idle runs. `packs.jsonl` is a local usage journal; immediate replay of the same pack leaves it unchanged. Failed publications are not recorded.

Publication automatically prunes generated lessons after `memory.age_after_runs` distinct subsequent runs without use (default 20). Run order follows publication, not lexical run IDs; repeated packs in one run do not advance age. The first observed run is the baseline. `memory audit` previews the current state; `--age` reapplies the configured threshold, for example after changing it. Memory disabled skips recording and automatic aging, and refuses `audit --age`.

Only records explicitly marked `generated: true` can age. `handwritten: true`, source `handwritten`, and all records without that generated marker are protected. The module never writes or deletes the external `context.lessons` file. Lesson `hits` counts captured evidence occurrences; audit hits counts distinct runs that used a lesson.

Warm-pack combine hookup: B1042 must retain `recordMemoryPack` on a successful reuse return as well as successful rename. Regenerate command/config references and B801 pins with the wave; this lane does not regenerate them.

Aging keeps only hashed event counters in `aged.jsonl`; old ledger replay cannot recreate an aged lesson. New confirmed evidence can revive it.

Warm context packs include the memory configuration and lesson-store identity in
invalidation. Reusing verified pack bytes still records memory usage for audit;
immediate replay of the same publication remains deduplicated.

Repeated FOUND papercuts retain their evidence and fix-block provenance (run,
block and fingerprint). Capture waits for that fix block to close; closing the
reporting block or merely observing a repeated problem does not confirm a fix.
