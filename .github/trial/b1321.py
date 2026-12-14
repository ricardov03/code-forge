#!/usr/bin/env python3
"""B1321 trial (never lands): one CI shard's native tests in P = 1, 2 and 3 processes.

Runs from native/. All P values use the same runner, commit, shard and test binary, so the
ratios do not depend on which runner a job got. The order of P changes with the round.
A missing, repeated, failed or crashed test makes that P red, and the job red.
"""
import argparse
import json
import os
import re
import resource
import subprocess
import sys
import time

PKG = "./cmd/code-forge-native"
PKG_DIR = "cmd/code-forge-native"
ORDERS = [[1, 2, 3], [2, 3, 1], [3, 1, 2], [3, 2, 1], [1, 3, 2]]


def out(*cmd, **kw):
    return subprocess.run(cmd, check=True, stdout=subprocess.PIPE, text=True, **kw).stdout


def shard_names(index, count, part, race):
    cmd = ["sh", "../scripts/ci-shards.sh", "regex", str(index), str(count)]
    if part:
        cmd.append(part)
    regex = out(*cmd, env=dict(os.environ, RACE=race)).strip()
    return regex[2:-2].split("|") if regex else []


def read_times(path, lane):
    times = {}
    with open(path) as f:
        next(f)
        for line in f:
            test, row_lane, seconds = line.split("\t")[:3]
            if row_lane == lane:
                times[test] = float(seconds)
    return times


def split(names, times, p):
    """Longest test first, onto the least loaded process."""
    known = sorted(times[n] for n in names if n in times)
    median = known[len(known) // 2] if known else 1.0
    groups, loads = [[] for _ in range(p)], [0.0] * p
    for name in sorted(names, key=lambda n: (-times.get(n, median), n)):
        i = loads.index(min(loads))
        groups[i].append(name)
        loads[i] += max(times.get(name, median), 0.01)
    if sorted(sum(groups, [])) != sorted(names):
        raise SystemExit("the split lost or repeated a test")
    return [g for g in groups if g]


def verify(raw, names, code):
    """Return the problems of one process and its test results."""
    with open(raw, "rb") as f:
        events = subprocess.run(["go", "tool", "test2json"], stdin=f, stdout=subprocess.PIPE, check=True).stdout
    runs, results, output = {}, {}, {}
    for line in events.decode("utf-8", "replace").splitlines():
        event = json.loads(line)
        test = event.get("Test", "")
        if not test:
            continue
        root = test.split("/")[0]
        if event["Action"] == "output":
            output.setdefault(root, []).append(event.get("Output", ""))
        elif test == root and event["Action"] == "run":
            runs[test] = runs.get(test, 0) + 1
        elif test == root and event["Action"] in ("pass", "fail", "skip"):
            results[test] = (event["Action"], event.get("Elapsed", 0))
    bad = []
    if code != 0:
        bad.append("exit code %d" % code)
    for name in sorted(set(names) | set(runs)):
        count = runs.get(name, 0)
        if name not in names or count != 1:
            bad.append("%s ran %d times" % (name, count))
        elif results.get(name, ("incomplete", 0))[0] not in ("pass", "skip"):
            bad.append("%s: %s" % (name, results.get(name, ("incomplete", 0))[0]))
            print("".join(output.get(name, [])))
    return bad, results


def run_part(binary, names, times, p, tag, env, folder):
    groups = split(names, times, p)
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    start, procs = time.time(), []
    for i, group in enumerate(groups):
        raw = os.path.join(folder, "%s-p%d-%d.txt" % (tag, p, i + 1))
        with open(raw, "wb") as log:
            procs.append((group, raw, subprocess.Popen(
                [binary, "-test.paniconexit0", "-test.v=test2json", "-test.count=1", "-test.timeout=30m",
                 "-test.run=^(" + "|".join(group) + ")$"],
                cwd=PKG_DIR, env=env, stdout=log, stderr=subprocess.STDOUT)))
    ends = {}
    while len(ends) < len(procs):
        for i, (_, _, proc) in enumerate(procs):
            if i not in ends and proc.poll() is not None:
                ends[i] = time.time() - start
        time.sleep(0.1)
    wall = max(ends.values())
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    cpu = after.ru_utime + after.ru_stime - before.ru_utime - before.ru_stime
    problems, seconds = [], {}
    for i, (group, raw, proc) in enumerate(procs):
        bad, results = verify(raw, group, proc.returncode)
        problems += ["process %d: %s" % (i + 1, b) for b in bad]
        seconds.update({n: r[1] for n, r in results.items()})
    return {"tag": tag, "p": p, "tests": len(names), "wall": round(wall, 1), "cpu": round(cpu, 1),
            "process_seconds": [round(ends[i], 1) for i in range(len(procs))],
            "problems": problems, "seconds": seconds}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--round", type=int, required=True)
    ap.add_argument("--shard", type=int, required=True)
    ap.add_argument("--of", type=int, required=True)
    ap.add_argument("--times", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--only", help="regex of test names, for a local check of this script")
    args = ap.parse_args()
    lane = os.environ["TEST_LANE"]
    times = read_times(args.times, lane)
    parts = [("race", "-race"), ("plain", "")] if lane == "macos" else [("", "-race")]
    folder = os.path.abspath(args.out)
    os.makedirs(folder, exist_ok=True)
    # go test does the same for a -trimpath test binary.
    goroot = out("go", "env", "GOROOT").strip()
    env = dict(os.environ, GOROOT=goroot, PATH=os.path.join(goroot, "bin") + os.pathsep + os.environ["PATH"])

    work = []
    for part, race in parts:
        names = shard_names(args.shard - 1, args.of, part, race)
        if args.only:
            names = [n for n in names if re.search(args.only, n)]
        if not names:
            continue
        binary = os.path.join(folder, "%s.test" % (part or "race"))
        subprocess.run([a for a in ("go", "test", race, "-c", "-o", binary, PKG) if a], check=True)
        work.append((part or "race", binary, names))
    if not work:
        raise SystemExit("no tests selected")
    # Fill the build cache for the binary the tests build, so no P value pays for it alone.
    subprocess.run(["go", "build", "-ldflags", "-X github.com/ricardov03/code-forge/native/procguard.builtForTest=1",
                    "-o", os.path.join(folder, "warm"), "."], cwd=PKG_DIR, check=True,
                   env=dict(env, CGO_ENABLED="0"))

    rows = []
    for p in ORDERS[(args.round - 1) % len(ORDERS)]:
        for tag, binary, names in work:
            row = run_part(binary, names, times, p, tag, env, folder)
            row.update(lane=lane, shard=args.shard, round=args.round, cores=os.cpu_count(),
                       load=round(os.getloadavg()[0], 1))
            rows.append(row)
            print("B1321 %s shard %d %s P=%d: %s, %d tests, %.1f s wall, %.1f s cpu, processes %s" % (
                lane, args.shard, tag, p, "RED" if row["problems"] else "green", row["tests"],
                row["wall"], row["cpu"], row["process_seconds"]), flush=True)
            for problem in row["problems"]:
                print("B1321 RED P=%d %s: %s" % (p, tag, problem), flush=True)
    with open(os.path.join(folder, "result.json"), "w") as f:
        json.dump(rows, f)
    sys.exit(1 if any(r["problems"] for r in rows) else 0)


if __name__ == "__main__":
    main()
