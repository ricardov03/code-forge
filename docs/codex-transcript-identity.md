# Codex transcript item identity

Typed `command_execution` events are deduplicated by their UTF-16 item ID and
command text. A start and completion with the same ID and command count as one
execution, at the start row (B1173). Distinct lone surrogate IDs remain distinct;
equivalent escaped and literal Unicode IDs pair. Reusing an ID with a different
command still exposes both commands (B1183).

Repeated object keys, including the duplicate `id` in Codex `web_search` items,
are accepted by the Go transcript scanner (B1296). Rendering keeps the key's
first position and last value, as `JSON.parse` followed by `JSON.stringify` does.
The rule scan also receives earlier values, including nested values, so a later
value cannot hide a forbidden command or path. This applies to command and file
items and Claude tool inputs too; command output remains excluded.

## B728 fixture evidence

The unchanged `TestB728AcceptHitCodexLoneSurrogateIDs` in
[b728_lone_surrogate_test.go](../native/cmd/code-forge-native/b728_lone_surrogate_test.go)
constructs exactly these seven transcript rows:

```jsonl
{"type":"thread.started","thread_id":"t"}
{"type":"item.started","item":{"id":"\ud800","type":"command_execution","command":"git stash"}}
{"type":"item.completed","item":{"id":"\ud801","type":"command_execution","command":"git stash"}}
{"type":"item.completed","item":{"id":"\ud800","type":"command_execution","command":"git stash"}}
{"type":"item.started","item":{"id":"\ud83d\ude00","command":"git stash"}}
{"type":"item.completed","item":{"id":"😀","command":"git stash"}}
{"type":"item.completed","item":{"id":"\ufffd","command":"git stash \udc00"}}
```

Rows 2 and 4 have the identical UTF-16 ID `\ud800`, identical command, and
explicit `command_execution` type. Row 4 is the completion of row 2. The
line-2 golden therefore contains exactly:

```text
git-stash 2 f7ca14511cc104ac4ce79abe1f2fe4a2cf40ab0c998b66a0d0d414917de84664
```

This file is the expected ledger for accepting the hit at line 2, rather than a
list of all hits in the transcript. The test loops over requested lines
`2`, `3`, `5`, `7`, creates a fresh fixture for each, passes that line to
`block accept-hit`, and compares that fixture's ledger to
`accept-hit-line-<line>.txt`.

The distinct ID `\ud801` at row 3 has its own unchanged
[line-3 golden](../native/cmd/code-forge-native/testdata/b728/accept-hit-line-3.txt):

```text
git-stash 3 8614f182a53e5e6309851cad1a9f490783fa24cdbc7e93191b294d3889cf3bb7
```

The line-5 and line-7 goldens are unchanged. Rows 5 and 6 omit the explicit type;
the typed-event policy above does not change their legacy handling.

[TestB1183CodexUTF16ItemIdentity](../native/gatecheck/transcript_surrogate_b1183_test.go)
also asserts exact hit lists for distinct and repeated lone surrogates,
replacement characters, equivalent Unicode spellings, empty and nonstring IDs,
and conflicting commands.
