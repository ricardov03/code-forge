#!/bin/sh
# B1278: the macOS CI commands, run on the merged tip before land moves main.
set -eu
cd "$(dirname "$0")/../native"
GOMAXPROCS=${GOMAXPROCS:-2}
GOFLAGS=-trimpath
export GOMAXPROCS GOFLAGS
case "${1:-}" in
  shard)
    [ "$#" -eq 2 ] || { echo 'usage: ci-local.sh shard <1..6> | other' >&2; exit 2; }
    case "$2" in 1|2|3|4|5|6) ;; *) echo 'shard must be 1..6' >&2; exit 2 ;; esac
    RACE=
    if [ "$2" -eq 1 ]; then
      go build ./...
      go build -o bin-ci/darwin-host/code-forge-native ./cmd/code-forge-native
      bin-ci/darwin-host/code-forge-native version
      RACE=-race
    fi
    TEST_LANE=macos
    export RACE TEST_LANE
    re=$(sh ../scripts/ci-shards.sh regex $(( $2 - 1 )) 6)
    if [ "$2" -eq 1 ]; then re="$re|^TestB1071Journey$"; fi
    go test $RACE -count=1 -timeout 30m -run "$re" ./cmd/code-forge-native
    ;;
  other)
    [ "$#" -eq 1 ] || { echo 'usage: ci-local.sh shard <1..6> | other' >&2; exit 2; }
    pkgs=$(go list ./... | grep -v '/cmd/code-forge-native$')
    [ -n "$pkgs" ] || { echo 'no packages' >&2; exit 1; }
    go test -count=1 -timeout 30m $pkgs
    ;;
  *) echo 'usage: ci-local.sh shard <1..6> | other' >&2; exit 2 ;;
esac
