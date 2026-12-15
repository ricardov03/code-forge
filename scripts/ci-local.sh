#!/bin/sh
# B1320: five macOS jobs, two race halves then plain tests; shard 5 also tests other packages.
# B1321: Linux race uses 3 processes; macOS and this local layout use 2.
# TEST_PROCESSES=1 lowers the local count.
# Kept per lane because all five trial rounds on the same runner were green and cut test time by more than a third.
set -eu
cd "$(dirname "$0")/../native"
GOMAXPROCS=${GOMAXPROCS:-2}
GOFLAGS=-trimpath
TEST_PROCESSES=${TEST_PROCESSES:-2}
TEST_LANE=macos
export GOMAXPROCS GOFLAGS TEST_LANE TEST_PROCESSES
build() (
  # version resolves package.json relative to this executable's location.
  host=bin-ci/darwin-host/code-forge-native
  cleanup_build() {
    [ ! -f "$host" ] || unlink "$host"
    rmdir bin-ci/darwin-host bin-ci 2>/dev/null || :
  }
  trap cleanup_build EXIT
  trap 'exit 1' HUP INT TERM
  go build ./... || exit 1
  go build -o "$host" ./cmd/code-forge-native || exit 1
  "$host" version
)
other() (
  unset TEST_LANE RACE MACOS_FULL MACOS_SHARDS CI_LOCAL_RECORDS
  pkgs=$(go list ./... | grep -v '/cmd/code-forge-native$') || return 1
  [ -n "$pkgs" ] || { echo 'no packages' >&2; return 1; }
  go test -count=1 -timeout 30m $pkgs
)
case "${1:-}" in
  build)
    [ "$#" -eq 1 ] || { echo 'usage: ci-local.sh build' >&2; exit 2; }
    build
    ;;
  shard)
    [ "$#" -eq 2 ] || { echo 'usage: ci-local.sh build | shard <1..5> | check <records> | other' >&2; exit 2; }
    case "$2" in 1|2|3|4|5) ;; 6)
      # Runs started with the old config still ask for shard 6.
      echo 'macOS shards 1 to 5 hold every test; legacy shard 6 has no work'
      exit 0;; *) echo 'shard must be 1..5 (6 is a legacy no-op)' >&2; exit 2 ;; esac
    work=$(mktemp -d "${TMPDIR:-/tmp}/b1320-ci-local.XXXXXX")
    cleanup() { for f in "$work"/*; do [ ! -f "$f" ] || unlink "$f"; done; rmdir "$work"; }
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    status=0
    if [ "$2" -eq 1 ]; then
      build || status=1
    fi
    if [ -n "${CI_LOCAL_RECORDS:-}" ]; then mkdir -p "$CI_LOCAL_RECORDS"; fi
    for part in race plain; do
      RACE=; [ "$part" != race ] || RACE=-race
      export RACE
      re=$(CI_SHARDS_LIST_OUT="$work/list" CI_SHARDS_RACE_OUT="$work/race" sh ../scripts/ci-shards.sh regex $(( $2 - 1 )) 5 "$part") || { status=1; continue; }
      [ -n "$re" ] || continue
      if [ -n "${CI_LOCAL_RECORDS:-}" ]; then
        go run ./cmd/cf-testtimes record --lane macos --shard "$2" --of 5 --list "$work/list" --race-list "$work/race" --out "$CI_LOCAL_RECORDS/test-times-$2-$part.json" -- go run ./cmd/cf-gotest --shards "$TEST_PROCESSES" --json $RACE --count=1 --timeout 30m --run "$re" || status=1
      else
        go run ./cmd/cf-gotest --shards "$TEST_PROCESSES" --json $RACE --count=1 --timeout 30m --run "$re" || status=1
      fi
    done
    if [ "$2" -eq 5 ]; then other || status=1; fi
    exit "$status"
    ;;
  check)
    [ "$#" -eq 2 ] || { echo 'usage: ci-local.sh check <records>' >&2; exit 2; }
    go run ./cmd/cf-testtimes check --lane macos=5 --out "$2/test-times.tsv" "$2"
    ;;
  other)
    [ "$#" -eq 1 ] || { echo 'usage: ci-local.sh build | shard <1..5> | check <records> | other' >&2; exit 2; }
    other
    ;;
  *) echo 'usage: ci-local.sh build | shard <1..5> | check <records> | other' >&2; exit 2 ;;
esac
