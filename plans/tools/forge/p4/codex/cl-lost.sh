#!/bin/sh
# B1119: combine check after each merge. The old explicit base/parents printer
# silently succeeded on loss; use the shared Go check and preserve its exit code.
# usage: cl-lost.sh <worktree> [merge-ref] (default HEAD)
set -eu
[ "$#" -ge 1 ] && [ "$#" -le 2 ] || { echo 'usage: cl-lost.sh <worktree> [merge-ref]' >&2; exit 2; }
exec python3 "$(dirname "$0")/../changelog-check.py" "$1" --merge "${2:-HEAD}"
