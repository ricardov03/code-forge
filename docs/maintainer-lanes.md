# Queued lane worktrees

Each `plans/tools/forge/p4/codex/queue/<lane>.txt` prompt declares how its lane
will use a worktree. Begin the prompt with a metadata header, followed by a
blank line and task text. For a new run, use (replace the placeholders):

```text
base: <commit-or-ref>
branch: <new-lane-branch>
```

The runner creates `.claude/worktrees/cf/<lane>` with `git worktree add -b` at
the named base. It starts Codex only after Git succeeds. Existing paths,
including symlinks, are refused; pick an unused lane name or destination.
A live run in the source checkout stays in that checkout and cannot prevent the
new run from starting in its separate worktree.

To continue the **same run**, use this line instead of `base:` and `branch:`:

```text
continue-run: <existing-worktree>
```

The path must exist, be a Git worktree root, and belong to the same repository.
The runner creates or reuses a symlink to it. This declaration is the owner's
assertion that the lane continues that run; it does not start or end runs or
inspect workers. To start a different run, use the new-run form.

Either form may add `worktree: <destination>` to override the lane path. Paths
may contain spaces; relative paths resolve from the runner's repository root.
Use each metadata key once in the leading header. Task body examples are ignored. Mixed modes, empty values, missing source paths,
invalid bases and Git refusals fail immediately with the reason in
`plans/tools/forge/p4/codex/out/<lane>.log`. Codex is never started on a setup
failure. The prompt is renamed `.started` when dispatched, including a refused
setup; correct it and queue a new `.txt` file to retry.

`run-lane.sh` builds the Go `native/cmd/cf-release/lanerunner` helper into a
lane-specific cache binary and calls it. Build errors also go to the lane log.
The helper removes inherited `CODE_FORGE_RUN_ID` and Git repository selectors
from child processes and passes the prompt through stdin. It does not change
source files or any run state.
`queue-runner.sh --once` performs one dispatch scan and waits for those children;
the usual invocation keeps scanning every 30 seconds. The MAX cap counts live
lanes during build and setup as well as running Codex processes, without counting
a helper and its Codex child twice.
The runner header contains the prompt template contract.

The legacy `lane-ledger-check.py` checker selects the latest terminal verdict for
exactly the committed content hash (B1139). `answers`, `stale`, `unavailable`,
and `refused` with reason `other-run` are ticket outcomes, so they cannot replace
an approval or grant one. A later real findings/refusal verdict at that hash
still refuses the file until resolved. Native close verifies signed evidence.
Run these Python behavior fixtures through the repository gates with
`GOMAXPROCS=4 go -C native run ./cmd/cf-gotest native/cmd/cf-release/lanerunner/b1139_test.go`.

For ownership and review exclusions, the checker batches paths through
`go -C native run ./cmd/cf-release/lanerunner --ledger-rules` (B1127).
This uses the same Go directory/glob matcher as close and the same exclusion
function as review-file. Shared files remain ordinary owned files. Exclusions
skip only review requirements, never ownership. The run's frozen config,
including an empty exclusion list, overrides defaults; corrupt snapshots disable
exclusions. The checker needs Go and this repository's native sources.
The named gate entry point for these fixtures is
`GOMAXPROCS=4 go -C native run ./cmd/cf-gotest native/cmd/cf-release/lanerunner/b1127_test.go`.

Codex lanes run with `exec --json` (B1146). The runner writes pure command events
into `plans/tools/forge/p4/codex/out/<lane>.jsonl` while keeping the usual combined
`<lane>.log` for diagnostics. It replaces any inherited `CODE_FORGE_TRANSCRIPT`
with that absolute JSONL path and appends the exact, shell-quoted
`--transcript <path>` argument to the coder's instructions. Coders must pass it
on every `block close`, including retries. Close's existing transcript scanner
can then inspect executed commands while ignoring quoted prompt/reasoning text;
no close lookup rule or run registry changes are needed. The stream is live, so
close can read all events emitted before it runs, even before the lane exits.

A `continue-run:` launch reuses the original worktree's transcript path, saved
in `.code-forge/lane-transcript`, even when the continuation has a different
queue name or reaches the worktree through a symlink. The runner appends new
JSONL events to that file and repeats its `--transcript` instruction for every
close retry. Earlier command history stays available to close's scanner; lane
diagnostic logs also append on retry. An older worktree without this pointer
starts an append-only transcript at the current lane's output path on its first
launch with this runner; earlier logs remain untouched. The pointer is local
runner state, not a run registry entry. No close transcript lookup changes are
needed.
