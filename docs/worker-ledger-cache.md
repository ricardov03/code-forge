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
Both `readRows` and `readObjects` request history and preserve rows from other
runs for compatibility; consumers continue to select their run as before.

The regression fixture generates 40,000 rows at test time and checks full-read
equality, less than 120 MB heap after garbage collection following twenty ticket
cycles, and less than 20 ms for a warm pair of ticket reads. No large fixture is
shipped in the repository.
