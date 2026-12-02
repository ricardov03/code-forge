# Found work in reports

`code-forge report --slug <slug>` includes `found`; `--json` returns the array under that key, and `--export <dir>` writes `found.json`.

Each row has `run`, `fingerprint`, `finding`, `title`, `source`, `labels`, `seen`, `block` and `state`. Rows sort by run then fingerprint. Labels remain an array (sorted, unique); absent labels give `[]`. Missing optional text or block fields give `null`.

A fingerprint is grouped within its run. The latest ledger snapshot supplies its details; `seen` is the maximum cumulative count, never the sum of duplicate snapshots. Backlog and owner-waiting findings show `open`, assigned findings show `queued`, and a completed linked block shows `fixed`. A redispatch, stop, pending human check or reopened check removes the completed state until the block completes again. These states describe work status; the original backlog/owner reason remains in `autopilot found --list`.

The section reads only ledger rows and excludes shadow rows. It works after run records have been removed and does not verify ledger signatures, like the other report sections.
