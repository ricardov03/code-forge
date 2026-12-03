#!/bin/sh
# B955: closed-book review of one lane before combine.
#
# usage: lane-review.sh <lane worktree> <base sha> [--max 30m] [--proof-only --block <id>]
#
# For each block commit on the lane (subject starts with B<NNN>[a-z]?), it runs
#   code-forge review --base <base> --files <that block's files> --intent <brief "## Do"> --json --max <max>
# in the lane worktree, and writes every answer to <lane>/.code-forge/lane-review/review-<lane>.json
# (one JSON object: {"lane","base","blocks":[{"block","files","exit","review":<review json>}...],"ok"}).
# Exit 0 only when every block review is ok:true. Exit 1 on findings, unavailable, not reviewed
# (B970), or a review that could not run. Exit 2 on usage.
# Combine only lanes with ok:true, or with every finding answered in a fix commit that is reviewed again.
#
# Merge commits are skipped (their changes come from the merged commits). Combine commits whose
# subject starts with a wave name (w1a:, w1b:, ...) are reviewed together as one group named after
# that prefix, with their subjects as the intent (B996). --max takes 30m, 90s or whole seconds; the
# review gets whole seconds.
#
# CODE_FORGE=<binary> picks the code-forge binary (default: code-forge on PATH). Use a binary with
# B969 (worktree root) and B970 (no ok:true without a review) or newer.
# B1121: commit, run --proof-only --block <id> with CODE_FORGE_PROOF_RUN,
# then gates run --changed and block close. Default combine review never reruns
# proof: a signed proof requires the block to remain open. It relies on close
# and the lane ledger check to verify the proof collected before close.
set -u
usage() { echo "usage: lane-review.sh <lane worktree> <base sha> [--max 30m] [--proof-only --block <id>]" >&2; exit 2; }
[ $# -ge 2 ] || usage
lane=$1 base=$2; shift 2
max=1800
proof_only=false
only_block=
while [ $# -gt 0 ]; do
  case $1 in
    --proof-only) proof_only=true; shift ;;
    --block) [ $# -ge 2 ] || usage; only_block=$2; shift 2 ;;
    --max) [ $# -ge 2 ] || usage
      n=${2%[smh]}
      case $n in ''|*[!0-9]*) usage ;; esac
      case $2 in
        *h) max=$(( n * 3600 )) ;;
        *m) max=$(( n * 60 )) ;;
        *) max=$n ;;
      esac
      [ "$max" -gt 0 ] || usage
      shift 2 ;;
    *) usage ;;
  esac
done
[ -z "$only_block" ] || [ "$proof_only" = true ] || usage
[ "$proof_only" = false ] || [ -n "$only_block" ] || usage
[ -d "$lane" ] || { echo "lane-review: no lane worktree at $lane" >&2; exit 2; }
cf=${CODE_FORGE:-code-forge}
# A signed proof needs the lane run; never guess or read another run.
proof_run=${CODE_FORGE_PROOF_RUN:-${CODE_FORGE_RUN_ID:-}}
here=$(cd "$(dirname "$0")" && pwd)
name=$(basename "$lane")
git -C "$lane" rev-parse --verify -q "$base^{commit}" >/dev/null || { echo "lane-review: base $base is no commit in $lane" >&2; exit 2; }
out="$lane/.code-forge/lane-review"
mkdir -p "$out" || exit 1
work=$(mktemp -d "$out/tmp.XXXXXX") || exit 1
trap 'rm -f "$work"/* && rmdir "$work"' EXIT

# blocks in lane order, each with its files (union over its commits)
git -C "$lane" log --reverse --no-merges --format='%H %s' "$base..HEAD" | while read -r sha subject; do
  id=$(printf '%s\n' "$subject" | sed -n 's/^\(B[0-9][0-9]*[a-z]\{0,1\}\)[: ].*/\1/p')
  if [ -z "$id" ]; then
    # a wave combine commit (w1a: ...): one group per wave prefix, subjects as its intent
    id=$(printf '%s\n' "$subject" | sed -n 's/^\(w[0-9][0-9]*[a-z0-9-]*\): .*/\1/p')
    [ -n "$id" ] && printf '%s\n' "$subject" >>"$work/subjects-$id"
  fi
  [ -n "$id" ] || { echo "lane-review: commit $sha has no block id: $subject" >&2; echo "$sha" >>"$work/noid"; continue; }
  git -C "$lane" show --format= --name-only --diff-filter=d "$sha" >>"$work/files-$id"
  grep -qx "$id" "$work/order" 2>/dev/null || echo "$id" >>"$work/order"
done
[ -s "$work/noid" ] && { echo "lane-review: every lane commit must start with its block id" >&2; exit 1; }
[ -s "$work/order" ] || { echo "lane-review: no block commits on $lane since $base" >&2; exit 1; }

[ -z "$only_block" ] || grep -qx "$only_block" "$work/order" || { echo "lane-review: no block $only_block since $base" >&2; exit 1; }

ok=true
: >"$work/blocks"
for id in $(cat "$work/order"); do
  [ -z "$only_block" ] || [ "$id" = "$only_block" ] || continue
  # files still changed against base (a later commit may have reverted one)
  files=$(sort -u "$work/files-$id" | while read -r f; do
    [ -n "$f" ] && [ -e "$lane/$f" ] && ! git -C "$lane" diff --quiet "$base" -- "$f" && printf '%s\n' "$f"
  done)
  if [ -z "$files" ]; then
    echo "lane-review: $id changes no file against $base: skipped" >&2
    continue
  fi
  # B1121: explicit pre-close mode, after the block commit.
  if [ "$proof_only" = true ]; then
    go_tests=$(printf '%s\n' "$files" | sed -n '/_test\.go$/p')
    if [ -n "$go_tests" ]; then
      if [ -z "$proof_run" ]; then
        echo "lane-review: $id Go proof needs CODE_FORGE_PROOF_RUN (the lane run id)" >&2
        exit 1
      fi
      printf '%s\n' "$go_tests" | while IFS= read -r test_file; do
        (cd "$lane" && env -u CODE_FORGE_RUN_ID "$cf" proof red-green "$id" --run "$proof_run" --test "$test_file") >"$out/proof-$id-$(basename "$test_file").json" || exit 1
      done || exit 1
    fi
    continue
  fi
  brief="$here/$(printf '%s' "$id" | tr 'B' 'b').md"
  intent=$id
  if [ -f "$work/subjects-$id" ]; then
    intent="$id combine commits: $(tr '\n' ' ' <"$work/subjects-$id" | sed 's/  */ /g')"
  elif [ -f "$brief" ]; then
    # the brief's "## Do" section, or its "Do:" line (short briefs)
    do=$(awk '/^## Do/{on=1;next} /^## /{on=0} on' "$brief")
    [ -n "$do" ] || do=$(sed -n 's/^Do: //p' "$brief")
    [ -n "$do" ] && intent="$id: $(printf '%s' "$do" | tr '\n' ' ' | sed 's/  */ /g')"
  fi
  echo "lane-review: $id: $(printf '%s\n' "$files" | wc -l | tr -d ' ') files" >&2
  # shellcheck disable=SC2086
  (cd "$lane" && "$cf" review --base "$base" --intent "$intent" --json --max "$max" --files $files) >"$work/review-$id.json"
  code=$?
  [ "$code" -eq 0 ] || ok=false
  grep -q '"ok":true' "$work/review-$id.json" || ok=false
  python3 -I - "$id" "$code" "$work/review-$id.json" "$files" >>"$work/blocks" <<'PY'
import json, sys
block, code, path, files = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4].split()
text = open(path, encoding="utf-8").read().strip().splitlines()
review = None
for line in reversed(text):
    try:
        review = json.loads(line)
        break
    except ValueError:
        continue
print(json.dumps({"block": block, "files": files, "exit": code, "review": review}))
PY
done
[ "$proof_only" = false ] || exit 0
python3 -I - "$name" "$base" "$ok" "$work/blocks" >"$out/review-$name.json" <<'PY'
import json, sys
name, base, ok, path = sys.argv[1:5]
blocks = [json.loads(l) for l in open(path, encoding="utf-8") if l.strip()]
print(json.dumps({"lane": name, "base": base, "blocks": blocks, "ok": ok == "true"}))
PY
echo "lane-review: $out/review-$name.json ok=$ok" >&2
[ "$ok" = true ]
