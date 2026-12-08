# Worker ledger reads

Workers cache complete ledger rows between ticket cycles (B1107). A refresh reads
only bytes appended since the previous read. Numeric rotation order, JSON values,
object property order and lone surrogate escapes remain identical to the full
worker read. An unfinished last line is withheld until its newline arrives;
malformed complete lines and unreadable files still fail the read.

A worker process retains one cache for its runner. Changing runners releases the
previous cache. Concurrent ticket reads share the same cache under a mutex.
Rotations are loaded when the first caller requests history, then reused across
reads and inode renames. Truncation or replacement refreshes the affected file.
`CompleteIndex.RefreshRun` keeps only objects whose `run` exactly matches the
requested run, in the same order and with the same object key order as selecting
that run from the full view. It still validates every complete line, including
foreign rows. Changing the requested run or project releases the old view.

Run-only consumers use `readRunRows` or `readRunObjects`: route-row deduplication,
route outcome streaks, substitute decisions, answer handling, frozen and light
review state, approval-cache writes, fix-loop state, schema fallback and file
carry. Adaptive routing, timeout fallback, escaped-review draft capture and the
public `LedgerRows` activity reader keep the full view. Activity also validates
non-object rows, so filtering it would change error behavior.

The worker retains one run cache and lazily loads a separate full cache only
when a history consumer asks for it. Both reset when the runner changes. A
history consumer therefore still incurs the cost of retaining full history;
run-only reads do not populate that full cache. Injected full-reader seams are
filtered by the same run-only helpers, preserving test and embedding behavior.

The regression fixture generates 40,000 rows at test time and checks full-read
equality, less than 120 MB heap after garbage collection following twenty ticket
cycles, and zero additional ledger bytes read during warm ticket cycles. Cached
row and ordered-object identities must survive both warm reads and an append;
the append must advance both views while reading exactly the new tail bytes.
These deterministic checks catch full-history rereads, including cache rebuilds,
without depending on shared-runner scheduling. Warm read timings are logged for
diagnosis only (B1186). No large fixture is shipped in the repository.

B1135 adds a generated five-run / 60,000-row fixture: twenty run-only read cycles
retain 12,000 rows and stay below the same 120 MiB heap bound. Run-view values
and ordered objects are compared with the full-read projection, including
rotation, incomplete-line, replacement, truncation and malformed-line cases.
Existing per-caller review/answer/fix-loop goldens remain the outcome oracle;
no golden files are regenerated for the filtered view.

## Shared git reads (B1243)

Each review ticket of a block used to read the diff of every other file of the
block (moved-code peer diffs, the approval cache), the index listing and its own
diff, so the git calls of a block grew with the square of its file count: 50
staged files made about 13,400 git calls. One worker process now keeps one
shared store of six reads: `git ls-files -z`, `git ls-files -z -- <file>`,
`git diff <base> -- <file>`, `git diff --no-index -- /dev/null <file>`, and the
moved-code peer reads `git ls-tree <base> -- <peers>` and
`git check-ignore -z --stdin`. The 36-file staged sample makes about 17 git
calls per file, and three times the files make about 2.6 times the calls.

A read is keyed by every input that changes its output: the repository root,
the argv, the stdin, the child env, the base (shared only as a full hex commit id; `HEAD`
or a branch name is never shared), the index, the repository config,
`info/attributes`, `info/exclude`, `packed-refs`, `HEAD` and the loose ref
it names, the global attributes and
ignore files, the `.gitattributes` and `.gitignore` of every parent folder, and
the mode and bytes (or absence) of each file the read names. A read is stored only when its key
is the same before and after git ran. Files are fingerprinted by content; a
remembered fingerprint is reused only when the stat is the same and the change
time is at least 2 s older than the hash. A repository whose config uses an
include or a configured attributes or excludes file, that has replace refs or reftable refs,
whose git dir is not at `<root>/.git`, or whose git-dir or global files are
symlinks, is never shared, and neither is a read
whose env turns the global or system config on or sets any other `GIT_`
variable. The store holds at most 64 MiB of output and starts over when full.
Packets are byte-identical with and without the store; `review.provider_parallel`
is unchanged.

## Run records and MVP clock reads (B1266)

One process retains one parsed run record, shared by ticket readers, watch,
expiry checks and MVP/autopilot maintenance. The cache key is the file path,
device/inode, byte size and nanosecond mtime. Atomic replacement invalidates it
even when size and mtime match. Concurrent reads of the same version parse once.
Returned records are deep copies, so changing nested blocks, arrays or config
snapshots cannot change another reader's cached record. Copies share immutable
strings; a hit does not read or parse the record bytes.

Set `CODE_FORGE_RECORD_CACHE=0` before starting a command or worker to disable
record caching for diagnosis. Default behavior enables it. Ticket results,
signed ledger rows and status output are the same in either mode.

`code-forge status` warns on stderr when a selected run record exceeds 8 MB,
naming the run and size. The worker logs the same warning once per process.
End that run with `code-forge run end --run <id>` and start a new run to keep
record reads small. The existing save-time `caps.run_record_warn_mb` warning
continues to describe the largest record keys.

MVP `SignedRows`, including clock ticks, uses the incremental ledger index with
`ReadAllRows` ordering and last-line handling. Stable row identities retain their
HMAC verdicts. Unchanged ledger files do no row parsing or verification; appended
rows alone need verification. Replacement, truncation, same-size rewrite or a
changed signer invalidates the affected view. Returned rows are copies. The
process retains only the most recently selected home/project/run/signer view.
