#!/bin/sh
# Codex lane queue runner (B1088/B1122). Run from the repo root.
# Starts queue/<lane>.txt -> .started while fewer than MAX real coders run.
# Every prompt MUST begin with one metadata header (blank line ends it):
#   NEW run: base: <sha-or-ref> + branch: <new-branch>
#   SAME run continuation: continue-run: <existing-worktree>
# Optional for either: worktree: <lane-path> (absolute or relative to repo root).
# New runs use git worktree add, never a symlink. Only an explicit continuation
# may reuse a symlink. Setup refusals go to out/<lane>.log in the current tick.
# --once dispatches one queue scan and waits for its children (fixture/cron use).
set -eu
once=false
case "${1:-}" in '') :;; --once) once=true;; *) echo 'usage: queue-runner.sh [--once]' >&2; exit 2;; esac
Q=plans/tools/forge/p4/codex/queue; MAX=${MAX:-4}
# Reserve every live child, including build/setup time. Codex children of those
# helpers are already reserved, so count only other Codex processes separately.
children=
capacity() {
  ps -axo pid=,ppid=,command= | awk -v own="$children" '
    BEGIN { n=split(own,pids," "); for(i=1;i<=n;i++) tracked[pids[i]]=1 }
    tracked[$1] { active++; live=live " " $1; next }
    !tracked[$2] && $3=="codex" && $4=="exec" && $5=="-s" { active++ }
    END { print active+0, live }'
}
while true; do
  dispatched=
  for f in "$Q"/*.txt; do
    [ -e "$f" ] || continue
    set -- $(capacity)
    active=$1; shift; children="$*"
    [ "$active" -ge "$MAX" ] && break
    l=$(basename "$f" .txt); mv "$f" "$Q/$l.started"
    sh plans/tools/forge/p4/codex/run-lane.sh "$l" "$PWD/.claude/worktrees/cf/$l" "$PWD/$Q/$l.started" &
    children="$children $!"
    dispatched="$dispatched $!"
    if ! "$once"; then sleep 2; fi
  done
  if "$once"; then
    failed=0
    for child in $dispatched; do wait "$child" || failed=2; done
    exit "$failed"
  fi
  sleep 30
done
