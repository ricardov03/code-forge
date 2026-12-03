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
