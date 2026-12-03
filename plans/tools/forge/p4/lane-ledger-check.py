#!/usr/bin/env python3
"""B965b: check that every block of a lane ran inside code-forge, before combine.

usage: lane-ledger-check.py <lane worktree> <base sha> --run <run id> [--json]

For each block commit on the lane (subject starts with B<NNN>[a-z]?, as lane-review.sh), it checks,
from the run record (`code-forge run status --run <id>`) and the ledger (~/.code-forge/ledger/<project>*.jsonl,
the project from ~/.code-forge/runs/<id>.json; every ledger file when that is missing):
  open      the block is in the run, and its opened_at is before the block's first commit
  owned     every file the block's commits change is one of its owned_files
  approved  every file the block's commits change (still present at the block's last commit) has a
            latest terminal review.result of that run, block, file and content with approved:true
            for its content at that commit
            (content_hash = sha256 of the file bytes), or every open finding is answered
            at matching reviewed-file and answering-file hashes in that commit
  closed    the block's status in the run record is "closed"
Exit 0 when every block passes, 1 when one fails or the run cannot be read, 2 on usage.
CODE_FORGE=<binary> picks the code-forge binary (default: code-forge on PATH); HOME picks the ledger.
Run it from the root before combine, next to lane-review.sh; a failing lane is not combined.
Run it on the commits the lane reviewed (its own base), before any rebase onto a moved main: a rebase
merges main's lines into shared files (CHANGELOG.md, docs), so their content no longer has the reviewed hash.
"""
import datetime
import hashlib
import json
import os
import re
import subprocess
import sys


def usage():
    print("usage: lane-ledger-check.py <lane worktree> <base sha> --run <run id> [--json]", file=sys.stderr)
    sys.exit(2)


def git(lane, *args, raw=False):
    out = subprocess.run(["git", "-C", lane, *args], capture_output=True, check=True)
    return out.stdout if raw else out.stdout.decode()


def when(text):
    return datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))


def owned_braces(pattern):
    """Expand the registry's nested {a,b} alternatives."""
    start = pattern.find("{")
    if start < 0:
        return [pattern]
    depth, bounds = 0, [start]
    for i in range(start, len(pattern)):
        if pattern[i] == "{":
            depth += 1
        elif pattern[i] == "}":
            depth -= 1
            if depth == 0:
                bounds.append(i)
                return [expanded for a, b in zip(bounds, bounds[1:])
                        for expanded in owned_braces(pattern[:start] + pattern[a + 1:b] + pattern[i + 1:])]
        elif pattern[i] == "," and depth == 1:
            bounds.append(i)
    return [pattern]


def owns_file(entry, file):
    """B1140: native/owned rules, including directory descendants and globs.

    Only *, ? and { introduce globs; [] stays literal. ** spans path
    segments, while * and ? stay inside one segment. Exact recorded files
    never gain directory ownership.
    """
    def units(text):
        raw = text.encode("utf-16-le", errors="surrogatepass")
        return "".join(chr(int.from_bytes(raw[i:i + 2], "little")) for i in range(0, len(raw), 2))

    def match(parts, pattern):
        if not pattern:
            return not parts
        if pattern[0] == "**":
            return any(match(parts[i:], pattern[1:]) for i in range(len(parts) + 1))
        regex = "".join(".*" if c == "*" else "." if c == "?" else re.escape(c) for c in units(pattern[0]))
        return bool(parts and re.fullmatch(regex, units(parts[0]), re.DOTALL) and match(parts[1:], pattern[1:]))

    kinds = entry.get("owned_kinds") or {}
    for path in entry.get("owned_files") or []:
        if not isinstance(path, str) or not path:
            continue
        if not any(c in path for c in "*?{"):
            root = path.rstrip("/")
            if root and (file == root or kinds.get(path) != "file" and file.startswith(root + "/")):
                return True
        elif any(match(file.split("/"), pattern.split("/")) for pattern in owned_braces(path)):
            return True
    return False


def reviewed_result(row):
    """Match gatecheck.NeverReviewed: ticket outcomes are not file verdicts."""
    return (row.get("event") == "review.result"
            and row.get("status") not in {"answers", "stale", "unavailable"}
            and not (row.get("status") == "refused" and row.get("reason") == "other-run"))


def cap_superseded(rows, at, digest):
    """Mirror native/gatecheck/rules.go superseded (signature checks stay native).

    The caller supplies only this run/block/file's rows, in ledger order.
    A cap needs an eligible later reopen AND a still later current-content round.
    """
    for i in range(at + 1, len(rows)):
        row = rows[i]
        verdict = row.get("verdict")
        agent_agrees = row.get("by") == "agent" and isinstance(verdict, dict) and verdict.get("verdict") == "agree"
        automatic = (row.get("by") == "auto"
                     and row.get("reason") == "auto-requeue: content changed after stopped review"
                     and row.get("from") == "stopped"
                     and isinstance(row.get("from_hash"), str) and isinstance(row.get("to_hash"), str)
                     and row["from_hash"] != row["to_hash"])
        if row.get("event") != "review.reopened" or not (row.get("by") == "human" or agent_agrees or automatic):
            continue
        if any(r.get("event") == "review.round" and r.get("content_hash") == digest for r in rows[i + 1:]):
            return True
    return False


def ledger_order(name):
    """Native ReadAllRows: numeric rotations first, current ledger last."""
    rotation = re.fullmatch(r"(.+)\.([0-9]+)\.jsonl", name)
    if rotation:
        return rotation[1], 0, int(rotation[2])
    return name.removesuffix(".jsonl"), 1, 0


def answered_approval(rows, block, file, digest, hash_at):
    """Answers count only for all findings of a findings review at this content.

    Like the existing approval check, this consumes the owner's local ledger;
    native block close remains responsible for MAC verification and waiver policy.
    Unknown/capped evidence fails closed rather than inventing an approval.
    """
    mine = [r for r in rows if r.get("block") == block and r.get("file") == file]
    if not any(r.get("event") == "review.round" and r.get("content_hash") == digest for r in mine):
        return False
    # Answers tickets record resolutions, not replacement file verdicts.
    result_at = max((i for i, r in enumerate(mine)
                     if reviewed_result(r) and r.get("content_hash") == digest), default=-1)
    if result_at < 0:
        return False
    result = mine[result_at]
    findings = result.get("open")
    if result.get("status") != "reviewed" or result.get("content_hash") != digest or not isinstance(findings, list) or not findings:
        return False
    ids = set()
    for finding in findings:
        fid = finding.get("id") if isinstance(finding, dict) else finding
        if not isinstance(fid, str) or not fid or fid == "proof":
            return False
        ids.add(fid)
    for i, cap in enumerate(mine):
        if cap.get("event") == "review.cap" and not cap_superseded(mine, i, digest):
            # An active cap remains fail-closed; only the native reopen/round
            # sequence retires it for this answer-only path.
            return False
    answered = set()
    for row in mine[result_at + 1:]:
        by = row.get("by_file")
        if (row.get("event") == "review.answered" and row.get("content_hash") == digest
                and isinstance(by, str) and by and by != file
                and row.get("by_hash") and row.get("by_hash") == hash_at(by)):
            answered.add(row.get("finding"))
    return ids <= answered


def main(argv):
    pos, run, as_json = [], None, False
    i = 0
    while i < len(argv):
        if argv[i] == "--run" and i + 1 < len(argv):
            run = argv[i + 1]
            i += 2
        elif argv[i] == "--json":
            as_json = True
            i += 1
        elif argv[i].startswith("-"):
            usage()
        else:
            pos.append(argv[i])
            i += 1
    if len(pos) != 2 or not run:
        usage()
    lane, base = pos
    if not os.path.isdir(lane):
        print(f"lane-ledger-check: no lane worktree at {lane}", file=sys.stderr)
        return 2
    try:
        git(lane, "rev-parse", "--verify", "-q", base + "^{commit}")
    except subprocess.CalledProcessError:
        print(f"lane-ledger-check: base {base} is no commit in {lane}", file=sys.stderr)
        return 2

    cf = os.environ.get("CODE_FORGE", "code-forge")
    status = subprocess.run([cf, "run", "status", "--run", run], cwd=lane, capture_output=True, text=True)
    try:
        record = json.loads(status.stdout)
        blocks = record["blocks"]
    except (ValueError, KeyError, TypeError):
        print(f"lane-ledger-check: cannot read run {run}: {(status.stdout + status.stderr).strip()[:300]}", file=sys.stderr)
        return 1

    # block commits in lane order: id -> [(sha, committed at, files changed)]
    order, commits, noid = [], {}, []
    for line in git(lane, "log", "--reverse", "--format=%H %cI %s", f"{base}..HEAD").splitlines():
        sha, at, subject = (line.split(" ", 2) + [""])[:3]
        m = re.match(r"^(B[0-9]+[a-z]?)[: ]", subject)
        if not m:
            noid.append(sha)
            continue
        bid = m.group(1)
        files = [f for f in git(lane, "show", "--format=", "--name-only", sha).splitlines() if f]
        if bid not in commits:
            order.append(bid)
            commits[bid] = []
        commits[bid].append((sha, at, files))
    if noid:
        print(f"lane-ledger-check: commits without a block id: {' '.join(noid)}", file=sys.stderr)
    if not order:
        print(f"lane-ledger-check: no block commits on {lane} since {base}", file=sys.stderr)
        return 1

    # Review evidence of this run, preserving native rotation and row order.
    # `run status` does not print the project; the run file holds it
    home = os.path.join(os.environ.get("HOME", ""), ".code-forge")
    project = record.get("project")
    if not project:
        try:
            with open(os.path.join(home, "runs", run + ".json"), encoding="utf-8") as fh:
                project = json.load(fh).get("project")
        except (OSError, ValueError, AttributeError):
            project = None
    ledger_dir = os.path.join(home, "ledger")
    latest = {}
    review_rows = []
    try:
        names = sorted(os.listdir(ledger_dir), key=ledger_order)
    except OSError:
        names = []
    for name in names:
        if not name.endswith(".jsonl"):
            continue
        if project and not (name == project + ".jsonl" or re.fullmatch(re.escape(project) + r"\.[0-9]+\.jsonl", name)):
            continue
        with open(os.path.join(ledger_dir, name), encoding="utf-8", errors="replace") as fh:
            for line in fh:
                if run not in line:
                    continue
                try:
                    row = json.loads(line)
                except ValueError:
                    continue
                if not isinstance(row, dict) or row.get("run") != run:
                    continue
                review_rows.append(row)
                if reviewed_result(row):
                    bid, file = row.get("block"), row.get("file")
                    if isinstance(bid, str) and isinstance(file, str):
                        latest[bid, file, row.get("content_hash")] = row

    report, ok = [], not noid
    for bid in order:
        problems = []
        entry = blocks.get(bid)
        first_sha, first_at, _ = commits[bid][0]
        last_sha = commits[bid][-1][0]
        changed = sorted({f for _, _, files in commits[bid] for f in files})
        if not isinstance(entry, dict):
            problems.append(f"open: {bid} is not a block of run {run}")
        else:
            opened = entry.get("opened_at")
            if not opened or when(opened) >= when(first_at):
                problems.append(f"open: opened_at {opened} is not before the first commit {first_sha[:12]} at {first_at}")
            for f in changed:
                if not owns_file(entry, f):
                    problems.append(f"owned: {f} is changed by the block but not owned")
            if entry.get("status") != "closed":
                problems.append(f"closed: status is {entry.get('status')!r}")
        hashes = {}
        def hash_at(file):
            if file not in hashes:
                try:
                    hashes[file] = hashlib.sha256(git(lane, "show", f"{last_sha}:{file}", raw=True)).hexdigest()
                except subprocess.CalledProcessError:
                    hashes[file] = None
            return hashes[file]
        for f in changed:
            try:
                data = git(lane, "show", f"{last_sha}:{f}", raw=True)
            except subprocess.CalledProcessError:
                continue  # deleted by the block: nothing to review
            digest = hashlib.sha256(data).hexdigest()
            verdict = latest.get((bid, f, digest), {})
            approved = verdict.get("approved") is True and verdict.get("content_hash") == digest
            if not approved and not answered_approval(review_rows, bid, f, digest, hash_at):
                problems.append(f"approved: {f} has no approved review of its content at {last_sha[:12]} ({digest[:12]})")
        ok = ok and not problems
        report.append({"block": bid, "commits": [c[0] for c in commits[bid]], "files": changed, "ok": not problems, "problems": problems})
        for p in problems:
            print(f"lane-ledger-check: {bid} {p}", file=sys.stderr)
        if not problems:
            print(f"lane-ledger-check: {bid} ok ({len(changed)} files)", file=sys.stderr)
    out = {"lane": os.path.basename(os.path.abspath(lane)), "base": base, "run": run, "blocks": report, "ok": ok}
    if as_json:
        print(json.dumps(out))
    print(f"lane-ledger-check: ok={str(ok).lower()}", file=sys.stderr)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
