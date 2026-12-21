#!/bin/sh
# B1382: a push to main reuses a green full CI run of the exact same commit.
# Light-mode lands push the tip to ci-<block>, wait for green, then fast-forward main to that
# same sha; main's push run would repeat the whole suite. The reuse job runs this script first.
#
#   decide <sha> <runs.json> <jobs-dir> [<own-run-id>]
#       runs.json: the GitHub "list workflow runs" reply ({"workflow_runs": [...]}) or a bare list.
#       jobs-dir:  <run id>.json per run, the "list jobs for a workflow run" reply ({"jobs": [...]}).
#       Prints skip=true and run=<id> for the newest run that qualifies, else skip=false and
#       reason=<text>. A run qualifies only when it is a completed push run of the same workflow
#       (CI_REUSE_WORKFLOW, default .github/workflows/ci.yml) on a ci-* branch for exactly <sha>,
#       concluded success, its own reuse job was skipped, every other job concluded success, and
#       the job groups in CI_REUSE_JOBS have their full counts (the macOS lane ran 5 shards).
#   candidates <sha> <runs.json> [<own-run-id>]
#       the run ids decide would look at, newest first.
#   github
#       in GitHub Actions (GH_TOKEN, GITHUB_REPOSITORY, GITHUB_SHA, GITHUB_RUN_ID,
#       GITHUB_WORKFLOW_REF): reads the runs and jobs with gh, writes skip/run to GITHUB_OUTPUT,
#       the reused run URL to GITHUB_STEP_SUMMARY and a ci-reuse notice that release check reads.
#       Any gh or jq failure means skip=false: the full suite runs.
set -eu
LC_ALL=C
export LC_ALL

die() { echo "ci-reuse: $*" >&2; exit 2; }
command -v jq >/dev/null 2>&1 || die "jq is not on PATH"

workflow=${CI_REUSE_WORKFLOW:-.github/workflows/ci.yml}
# Job name prefix -> job count of one full run (go-native 2x6, go-other 2, macOS 5 shards).
want_jobs=${CI_REUSE_JOBS:-'{"package":1,"go lint (stable)":1,"build-native (stable)":1,"go native (stable, shard ":6,"go native (1.22.x, shard ":6,"go other packages (":2,"go native (macOS stable, shard ":5,"test-times":1}'}

candidates() {
	jq -r --arg sha "$1" --arg self "${3:-}" --arg wf "$workflow" '
		(if type == "object" then (.workflow_runs // []) else . end)
		| map(select(.head_sha == $sha and .event == "push" and ((.head_branch // "") | startswith("ci-"))
			and .status == "completed" and .conclusion == "success" and ((.id | tostring) != $self)
			and (((.path // "") | split("@")[0]) == $wf)))
		| sort_by(.run_number // 0, .id) | reverse | .[].id' "$2"
}

# jobs_ok <jobs.json>: prints ok, or the reason the run does not qualify.
jobs_ok() {
	jq -r --argjson want "$want_jobs" '
		(.jobs // []) as $all
		| ($all | map(select(.name != "reuse"))) as $suite
		| if ($all | map(select(.name == "reuse")) | any(.conclusion != "skipped")) then "its reuse job ran (a reuse run)"
		  elif ($suite | length) == 0 then "no jobs"
		  elif ($suite | any(.status != "completed" or .conclusion != "success")) then
			"job " + ($suite | map(select(.status != "completed" or .conclusion != "success")) | .[0] | .name + " " + (.conclusion // .status // "unknown"))
		  else
			([$want | to_entries[] | . as $e | ($suite | map(select(.name | startswith($e.key))) | length) as $n
				| select($n != $e.value) | "\($e.key)* has \($n) jobs, want \($e.value)"] | first) // "ok"
		  end' "$1"
}

decide() {
	sha=$1 runs=$2 jobs=$3 self=${4:-}
	[ -f "$runs" ] || die "no runs file: $runs"
	ids=$(candidates "$sha" "$runs" "$self") || die "unreadable runs JSON: $runs"
	reason="no completed green push run of $sha on a ci-* branch"
	for id in $ids; do
		if [ ! -f "$jobs/$id.json" ]; then
			reason="run $id: no jobs list"
			continue
		fi
		verdict=$(jobs_ok "$jobs/$id.json") || die "unreadable jobs JSON: $jobs/$id.json"
		if [ "$verdict" = ok ]; then
			printf 'skip=true\nrun=%s\n' "$id"
			return 0
		fi
		reason="run $id: $verdict"
	done
	printf 'skip=false\nreason=%s\n' "$reason"
}

github() {
	: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GITHUB_OUTPUT:?}"
	out=${GITHUB_OUTPUT}
	summary=${GITHUB_STEP_SUMMARY:-/dev/null}
	if [ -n "${GITHUB_WORKFLOW_REF:-}" ]; then
		workflow=${GITHUB_WORKFLOW_REF#"$GITHUB_REPOSITORY"/}
		workflow=${workflow%%@*}
	fi
	work=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/ci-reuse.XXXXXX")
	result="skip=false
reason=could not read the runs of $GITHUB_SHA"
	if gh api "repos/$GITHUB_REPOSITORY/actions/workflows/${workflow##*/}/runs?head_sha=$GITHUB_SHA&event=push&status=completed&per_page=100" >"$work/runs.json"; then
		ok=1
		for id in $(candidates "$GITHUB_SHA" "$work/runs.json" "${GITHUB_RUN_ID:-}" || true); do
			gh api "repos/$GITHUB_REPOSITORY/actions/runs/$id/jobs?filter=latest&per_page=100" >"$work/$id.json" || { ok=0; break; }
		done
		if [ "$ok" = 1 ]; then
			result=$(decide "$GITHUB_SHA" "$work/runs.json" "$work" "${GITHUB_RUN_ID:-}") || result="skip=false
reason=the decision failed"
		fi
	fi
	printf '%s\n' "$result"
	skip=$(printf '%s\n' "$result" | sed -n 's/^skip=//p')
	run=$(printf '%s\n' "$result" | sed -n 's/^run=//p')
	if [ "$skip" = true ] && [ -n "$run" ]; then
		url="${GITHUB_SERVER_URL:-https://github.com}/$GITHUB_REPOSITORY/actions/runs/$run"
		printf 'skip=true\nrun=%s\n' "$run" >>"$out"
		printf '### CI reuse\n\nEvery suite job is skipped: run [%s](%s) already passed in full for %s.\n' "$run" "$url" "$GITHUB_SHA" >>"$summary"
		echo "::notice title=ci-reuse::reused run $run $url"
	else
		printf 'skip=false\n' >>"$out"
		printf '### CI reuse\n\nNo reusable run (%s); the full suite runs.\n' "$(printf '%s\n' "$result" | sed -n 's/^reason=//p')" >>"$summary"
	fi
}

case ${1:-} in
decide) [ $# -ge 4 ] && [ $# -le 5 ] || die "usage: ci-reuse.sh decide <sha> <runs.json> <jobs-dir> [<own-run-id>]"; shift; decide "$@" ;;
candidates) [ $# -ge 3 ] && [ $# -le 4 ] || die "usage: ci-reuse.sh candidates <sha> <runs.json> [<own-run-id>]"; shift; candidates "$@" ;;
github) github ;;
*) die "usage: ci-reuse.sh decide|candidates|github" ;;
esac
