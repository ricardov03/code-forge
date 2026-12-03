#!/bin/sh
# Codex lane coder. usage: run-lane.sh <lane> <worktree> <prompt-file>
# B1122: Go creates/validates the lane worktree before Codex can start.
set -eu
[ "$#" -eq 3 ] || { echo 'usage: run-lane.sh <lane> <worktree> <prompt-file>' >&2; exit 2; }
lane=$1; wt=$2; pf=$3
case "$lane" in ''|*[!A-Za-z0-9_-]*) echo 'invalid lane name' >&2; exit 2;; esac
tools=$(CDPATH= cd "$(dirname "$0")" && pwd)
repo=$(CDPATH= cd "$tools/../../../../.." && pwd)
out="$tools/out"
mkdir -p "$out"
# Each lane has its own build output; simultaneous starts never overwrite an
# executable another lane is using. Build failures also get the lane's log.
bin="$repo/node_modules/.cache/code-forge/lanerunner-$lane"
if ! (mkdir -p "$(dirname "$bin")" && GOFLAGS=-trimpath GOMAXPROCS=4 go -C "$repo/native" build -o "$bin" ./cmd/cf-release/lanerunner) > "$out/$lane.log" 2>&1; then
  exit 2
fi
exec "$bin" "$lane" "$wt" "$pf"
