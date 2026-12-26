# Pre-commit review

Install from the repository checkout, outside a block worktree:

```sh
code-forge hook install
```

The executable `pre-commit` hook first runs `code-forge hook check-changelog`.
It checks the staged `CHANGELOG.md` for repeated block IDs in `[Unreleased]`,
including IDs repeated across `### Added` and `### Fixed`. A duplicate refuses
before review, naming both line numbers. Merge the second entry's text into the
first entry under its original heading, remove the second entry, then run
`git add CHANGELOG.md` and retry. The check leaves the index and worktree intact;
unstaged edits are excluded. Partial commits use Git's temporary index for the
intended commit (B1151).

The same check compares staged released sections (`## [x.y.z]`) with HEAD.
An added or changed line under a released heading refuses with its line number
and text: put it under `## [Unreleased]`, stage `CHANGELOG.md` and retry.
This shares the released-history rule with `release check`. A release commit
may move the complete existing `[Unreleased]` body into one new version heading,
leaving `[Unreleased]` empty, and update the comparison links (B1293).

`code-forge hook install --changelog-only` installs only this check: no staged
review, no model and no cost. It cannot be combined with `--max`; a later plain
`hook install` turns the review back on (B1198).

The hook then runs `code-forge review --staged --max 300`.
It uses the project's configured reviewers, lenses and budgets through
the normal review flow. It reviews an isolated local snapshot of the index;
unstaged edits are excluded. Runtime `.code-forge.yml` and `.code-forge/`
state are excluded from review, like ordinary discovered review.
Files matching `review.exclude` are reported as `skipped <file> (review.exclude <rule>)`
and listed in JSON `skipped`, outside the reviewed-file totals. They do not refuse
the commit or the pre-push review; other missing-ticket answers still fail closed.

A commit cannot relax the checks that judge it (B1209). The review reads
`.code-forge.yml` from HEAD (`git show HEAD:.code-forge.yml`), never the staged
or working-tree copy, and the `context.rules` and `context.lessons` files that
HEAD tracks are also read from HEAD. A staged or unstaged edit of any of them
prints `note: <file> differs from HEAD; this commit is judged by HEAD's copy,
the change takes effect after it is committed`, and is used from the next
commit on. The rules file's own change is still reviewed (B1228): a commit
that stages an edit to a tracked `context.rules` or `context.lessons` file,
alone or with other files, sends that file to the reviewer with its staged
content and its diff against HEAD, like any other staged file, while the
project rules that judge it stay HEAD's text. A staged deletion of such a file
is skipped like any deleted file. Context files HEAD does not track (git-ignored or untracked ones
such as `AGENTS.md` or `.claude/` files) are read from the main tree; a new
rules file staged in this commit is read as staged. With no `.code-forge.yml`
in HEAD, or one that does not load, the working-tree copy judges the commit and
a note says so; commit the config to pin it. Before the first commit there is
no HEAD and the working tree is read (the review itself still needs an initial
commit, below). The bytes used are part of the pass-cache key, so editing an
untracked rules file, or committing a change, reviews again. A missing one refuses the commit with
`unavailable: context-unreadable (context.rules: "<path>" does not exist)` (B1196). A finding, unavailable reviewer or timeout refuses
the commit.

The main tree is the source of a git-ignored or untracked context file under
every `proof.isolation` mode, including `worktree`, where the review runs in a
block worktree that git builds without ignored files (B1221). The review prints
one line per such file: `note: <path> is git-ignored; read from the working
tree` (or `is not tracked`). The file must be a regular file inside the
repository. When it is not, the commit is refused with the true reason and one
fix line instead of "does not exist":

- `context.rules: "<path>" leads outside the repository`, when a folder on the
  path (for example `.claude`) is a symlink to a folder elsewhere. Fix: make the
  folder a real folder in the repository, or point the context entry at a file
  inside it.
- `context.rules: "<path>" is a symlink`, when the file itself is a symlink.
  Fix: replace the symlink with the file.

The pre-push review and the background review of a commit in a linked
worktree read a git-ignored or untracked context file from your folder too:
the worktree where you ran the commit or push (B1379). They review a
throwaway copy of the commit that never holds such a file; the copy is told
your folder only when it is a worktree of the same repository, and the same
checks apply there (a missing file, a symlink or a folder leading outside is
refused with the texts above). The pass-cache key is the same as for
`review --staged` run in your folder, so a pass from one is reused by the
others.

Git-ignored files the reviewer may read (B1380). Generated code such as route
helpers is often git-ignored, so a reviewer that asks for it with `needs_file`
is refused and the review ends `needs_file-refused`. List such files in HEAD's
committed config:

```yaml
context:
  readable_ignored:
    - resources/js/actions/**
    - routes/**
    - wayfinder/**
```

A requested git-ignored file that matches a glob is then attached from your
folder (the same folder as above; in a block review the block worktree, then
the main checkout) as context only: it is never a reviewed file, never in
`reviewed_hunks` and gets no findings. Secret-like paths (`routes/.env`) are
refused first, then symlinks, paths leading outside the repository and
non-regular files; the `needs_file` size budget applies. The review prints one
line per file it read: `note: read git-ignored context file <path>
sha256:<short> (context.readable_ignored; context only, not reviewed)`, and
`--json` lists them in `ignored_context`. The hashes of all matching ignored
files join the pass-cache key, so editing one reviews again. Globs only in a
staged or working `.code-forge.yml` do not apply; commit the config first. The
same holds for the commit hook, the background review, pre-push,
`review --staged` and block reviews. Empty (the default) changes nothing.

### Time limit (`--max`)

`--max` is the longest the hook waits for the review, in seconds; a review
that is not done by then refuses the commit (`timeout; commit refused`). The
default is 300 seconds in `hook install --help`, the command reference's
`--max` data and the installed hook (B1199; it was 60). Field data from real
hook runs: the median review takes 29 s and the 90th percentile 121 s per file,
so `--max 120` refuses about 1 commit in 10. Keep 300 or more; lower it only
for small, fast commits. `hook install --max 600` changes the wait to 600
seconds. A cached approval answers at once, whatever the limit.

On macOS, `--max` counts awake time only. A Mac that slept during a review used
to end every file of that review as a timeout, because the wait counted the
sleep too. Now the review goes on after the Mac wakes. When a wait held more
than 60 seconds of sleep, the review names it in one line on stderr: `this
computer slept 802 s during this review (or its clock was set ahead); sleep does
not count against --max`. The `--json` result does not change (B1397).

An outer deadline also bounds the review process startup and cleanup
(review wait plus 10 seconds). Preparing the local snapshot shares one
`--max` budget across its clone and checkout, so a busy machine can take
longer than 30 seconds without losing the review. Generator checks likewise
share their `--max` budget with their snapshot preparation. A snapshot that
exceeds its budget refuses the commit. Ordinary short git calls retain their
30-second deadline.
The hook pins the installing binary's absolute path. When that file is gone (an
npm or nvm reinstall moved it), the hook uses `code-forge` on `PATH` and says so;
with none on `PATH` it refuses the commit with the old path and
`Run: code-forge hook install` instead of a bare exit 127 (B1197).
After an update, the first ordinary command automatically re-pins installed
code-forge pre-commit and pre-push hooks to the current binary, preserving
`--changelog-only` and each `--max` value; no manual `hook install` is needed.
It uses the main checkout's hooks directory, leaves foreign hooks and block
worktree hooks alone, and leaves an already-current pin byte-identical.

An exact approved index/base/config/lens/intent match uses the authenticated
B1048 pass cache before starting a worker or model. The cached path has no
model spend. Changed staged bytes, base, configuration, lenses or acceptance
invalidate that pass. `review.cache: false` disables reuse. The normal review
cache also remains active inside the review flow. A failed review never seeds
the whole-index cache; individual approved files are kept as described below.
This cache is a same-user boundary, like the normal review cache.

Block worktrees already require reviews at their block gate. After the changelog
check, the hook skips review when the checkout has the block guard marker or
uses the default `forge/` block branch prefix. `review --staged` also skips
those checkouts. Install refuses from a block worktree.

A foreign pre-commit hook is preserved unless `--force` explicitly replaces
it. Replacement does not chain or back it up. Reinstalling a code-forge hook
is safe. The install respects Git's effective `core.hooksPath`.

`git commit --no-verify` can bypass any Git pre-commit hook. At the next
`run start`, commits since the previous run (or hook installation) without a
review receipt are listed by full SHA in the binnacle's Found section. Git
does not record `--no-verify`, so the wording also covers a hook that was
removed or not run. Reviewed parent/index pairs and commits recorded in block-branch reflogs
are excluded. Expired or missing reflogs are conservative: a block commit
without a receipt may also be listed. The audit checkpoint advances after
a successful audit. The receipt and checkpoint live in the git common
directory; the approval cache lives in `.code-forge/review-cache`.

You can run `code-forge review --staged` directly, including `--json`,
`--intent`, `--acceptance`, or `--max`. It cannot be combined with `--base`,
`--files`, `--run`, or `--keep-run`. A repository needs an initial commit.

### Generated files (B1236)

A staged file that HEAD's `land.auto_resolve.generated` lists is not sent to
the reviewer. The staged review runs its `argv` in a checkout of the staged
tree (once per distinct command, within the `--max` time) and compares the
output with the staged bytes:

- Equal: the file leaves the review list. A commit that stages only such
  files passes with no model call.
- Different (a hand edit): the commit is refused before any reviewer call,
  one line per file, for example
  `review --staged: docs/reference/commands.md differs from its generator output; run: sh scripts/gen-commands-doc.sh and stage the result`.
  Run that command, `git add` the file and commit again.
- The generator is not found, exits non-zero, times out or writes no output:
  the commit is refused with the generator's error. The file is neither
  skipped nor reviewed as if proven.

The list and each `argv` come from HEAD's `.code-forge.yml`, like the rest
of the config that judges the commit: a staged change that adds a path or
changes an `argv` takes effect after it is committed, and the added path is
reviewed as a normal file until then. A deleted generated file and files not
on the list are reviewed as before. The generator script itself is read from
the staged tree; an edit to it is reviewed like any other staged file.

### Proven-file skip (B1235)

A staged file whose exact bytes were already approved in a block is not sent
to the reviewer again. Proof is a row in this project's ledger
(`~/.code-forge/ledger/<slug>.jsonl` and its rotated parts; the slug comes
from HEAD's `.code-forge.yml`) that:

- is a `review.approved` or `review.answered` row,
- has the same `file` path and a `content_hash` equal to the sha256 of the
  staged bytes, and
- names the same review context in a signed `review_context` field: the
  file's copy in HEAD (so its diff), the lens texts, HEAD's reviewer config,
  the `context.rules` and `context.lessons` text that judges the commit
  (HEAD's copy), and the `--intent` and `--acceptance` text, and
- carries a MAC that verifies with the signer of the row's `run`, checked
  each time the hook runs.

A block's full file review writes this `review_context` when it approves
the file, computed against the block's base commit. So when that
file lands as a normal commit (for example a cherry-pick) on top of that
base, with the same config and rules, the reviewer is not called for it.
The frozen (light-block batch) approvals, the recheck round approvals and
the `review.answered` rows of an answers ticket carry it too, computed the
same way (B1248).

The same bytes judged under other rules, another reviewer config or another
intent prove nothing: the file is reviewed. A row with no `review_context`
(rows written before B1235) proves nothing either.

An approval whose run, file and round also has a `review.stale_finding` row
without an `outcome` key does not prove the bytes. The block must match when
the stale row names one. This also applies to a cache approval’s `from` row:
the file is reviewed again. Stale rows with an explicit `outcome` keep the
normal proof rules (B1335).

A `review.waived` row never counts: a waiver accepts a finding, it does not
prove the bytes clean. A later review of the same path and bytes that did not
approve (a result that is not a clean approval, a round with open findings,
or a cap) cancels an earlier approval, as the block close gate reads it.

The check fails closed. A missing or different `review_context`, a bad MAC,
a missing or unusable signer for the row's run, a row only in another
project's ledger or a ledger row that is not an object mean "not proven":
the file is sent to the reviewer as usual. A ledger file that cannot be read
(no read permission, or a broken line before the last one) refuses the
commit before any reviewer runs: the hook prints
`the ledger of project <slug> cannot be read (...)` and `commit refused`.
Repair or restore the ledger file, then commit again. The skip only takes
proven files off the review list; every other staged file is still
reviewed.
When every staged file is proven, no reviewer runs and the commit passes.

The staged review reads the project's ledger once for both the skip policy and
file proofs. It groups rows by file before checking hashes, review context and
signatures, keeping the proof scan proportional to the files plus ledger rows.
This view belongs to one invocation; the next command reads fresh ledger data.

Each skip is recorded. The receipt
`<git common dir>/code-forge-hook/passed/<hash>` keeps its first line
`reviewed` and adds one line per skipped file:

```
proven "src/a.txt" sha256=<sha256> run=<run> mac=<mac>
```

`review --staged --json` lists the same files in `proven_skipped` (`file`,
`sha256`, `run`, `mac`), and the plain output prints
`proven files skipped (<n>, signed ledger rows): <paths>`. A commit with
skipped files is not stored in the whole-commit approval cache, so a retry
checks the proof again and writes the same receipt lines.

The same bytes can still be wrong next to different files (lesson B999); the
CI full suite and later audits cover that, not this skip.

### Per-file pass cache (B1234)

`review --staged` keeps a pass for each approved staged file in
`<git common dir>/code-forge-hook/review-cache` (signed with the key kept in
that folder). The main checkout and every linked worktree share the git
common dir, so a file approved in one checkout is not sent to the reviewer
again in another. A commit whose staged files all hit passes with no model
call (`staged review approved (cache; no model calls)`, or `"source":"cache"`
with `--json`).

The key of a file is: its path, the sha256 of its staged bytes, its parent
blob in HEAD and both file modes (so the hunks against HEAD), the lens texts,
HEAD's `.code-forge.yml` (B1209), the `context.rules` and `context.lessons`
files that judge the commit, and the `--intent` or `--acceptance` text. A
change to any of them misses and the file is reviewed. Another parent commit
that leaves the file's parent bytes as they were still hits.

Only explicit per-file approvals are stored, even when another file has a
finding or times out, or the review hits its deadline during cleanup (B1369).
Files with findings (including unresolved answered findings), stops, timeouts,
errors, or skipped or unreviewed outcomes never seed this cache. A retry sends
only unapproved or changed files with the same context to the reviewer; no
receipt is written until the staged review passes. A deleted file or a submodule
is always reviewed. An
entry that does not read or whose signature does not verify is a miss, never
a pass. `review.cache: false` in HEAD's config turns this cache off along with
the whole-commit cache. The same bytes can still be wrong next to different
files (lesson B999); the CI full suite covers that, not this cache.

### Signed receipts (B1240)

When `review --staged` passes, it writes a signed receipt to
`<git common dir>/code-forge-hook/receipts/<hash of parent and tree>`. The
receipt names the parent commit and the staged tree, then one line per file
the commit changes: `file "<path>" sha256=<hash> via=<how>`. `<how>` is
`reviewed`, `cache` (the whole-commit or per-file pass cache), `proven
run=<run> mac=<mac>` (the B1235 ledger row that proved the bytes),
`generated` (equal to its generator output, B1236) or `config`
(`.code-forge.yml` and `.code-forge/`, never reviewed). A deleted file shows
`sha256=deleted`. The last line is `mac <hex>`, an HMAC-SHA256 over the
lines above it. The key is your own signer, `~/.code-forge/store/hook-receipt.key`
(mode 600, made on first use), which is never kept in `.git` or the checkout.

At `run start`, the audit trusts only a receipt whose MAC verifies for that
commit's parent and tree. A hand-made file is ignored: the plain `reviewed`
file in `code-forge-hook/passed/` (still written, for reading only), a
receipt with one byte changed, a missing key or a key other users can read
all count as no receipt. A commit without a valid receipt is still accepted
when every file it changes against its first parent is proven: a signed
`review.approved` or `review.answered` ledger row for the same path, sha256
and review context (B1235), or a generated file equal to its generator
output (B1236). This covers cherry-picks of reviewed block commits, which never
run the pre-commit hook. Every other commit, including a root or empty
commit, is listed in the binnacle by its full SHA as `hook.bypassed`.

### Push gate (B1237)

`pre-commit` never runs on `git cherry-pick`, `rebase`, `merge` or `revert`.
The push gate checks what leaves the machine instead:

```sh
code-forge hook install --pre-push [--force] [--max <seconds>]
```

This installs a `pre-push` hook in the same hooks folder, pinned to the same
binary. The pre-commit hook is not changed; install both to use both. A
foreign `pre-push` hook is refused unless you pass `--force`, which replaces
it. `--pre-push` cannot be combined with `--changelog-only`. `--max` is the
review wait per commit (default 300 seconds).

On `git push`, the hook runs `code-forge hook pre-push <remote> <url>` with
git's ref lines on stdin. It lists every outgoing commit (from the remote's
sha, or from every remote-tracking ref for a new branch or a remote sha this
clone does not have; a delete sends nothing) and checks each one, oldest first, against its first parent.

A push by URL does not move your local `origin/main`, so that ref can be
stale. For a new branch, or a remote sha this clone does not have, the hook
therefore also asks the remote you push to for its default branch, and leaves
out the commits that branch already holds (B1411). It asks at most once per
push, and only when there are commits to check. It uses your normal git login
and never asks for a password. If there is no usable answer within 5 seconds,
the push goes on and the hook checks the longer list. Only the default branch
counts: a commit that is only on another branch of the remote, and on none of
your remote-tracking refs, is still checked.

For each commit:

1. A signed receipt (B1240) that verifies for the commit's parent and tree:
   accepted, no reviewer call.
2. Every changed file proven (B1235) or equal to its generator output
   (B1236): accepted, no reviewer call.
3. Otherwise the commit is reviewed now with `review --staged` on a
   throwaway linked worktree whose HEAD is the parent and whose index is the
   commit's tree. A pass writes the commit's signed receipt, so the next push
   of that commit makes no call.

Approvals from a failed or timed-out staged review are kept per file (B1369),
including approvals from a refused push. The next push reviews only the
unapproved files or files whose bytes or review context changed. The failed
review writes no receipt; every required file must pass before a receipt is
written and the push is accepted.

A commit that passes none of these refuses the whole push:

```text
hook pre-push: commit <full sha> file(s) <files>: review did not pass; push refused
```

A finding, a reviewer timeout (`timeout`), a reviewer that is down, and a
root commit all refuse the push. A receipt whose MAC does not verify (a
hand-made or tampered receipt) counts as no receipt: the commit goes on to
step 2 and, if not every file is proven, step 3, so it is reviewed. A root commit has no parent to review against, so a first push of a new
history is refused too. Pushes from a guarded block worktree are skipped:
blocks have their own review gate. A `forge/*` branch name alone does not
skip the gate.
A range of fully proven commits makes no reviewer call; the gate's own check
of 20 such commits measured about 0.7 s (the test bound is 3 s). The hook
runs `hook pre-push`, an internal command; you do not call it yourself.

### Skip audit (B1239)

A skipped file (a proof row, a cache hit, a generated-equal file) was judged
next to other files or on another base, and the same bytes can be wrong in a
new mix. So `run start` audits skipped commits after the fact.

- **Selection.** Of the commits since the last audit that have a valid signed
  receipt (B1240) with at least one skipped file, 1 in 10 is selected,
  fixed by the commit sha (`sha256("code-forge-hook-audit-v1", sha)`). A
  commit whose files were all reviewed is never selected.
- **Audit.** The skipped files of a selected commit get a full review (no
  cache, no proof row, no generator skip) on a snapshot of that commit's
  parent and tree, kept in `<git common dir>/code-forge-hook/audit/`. It runs
  in the background, so `run start` does not wait for it; at most 4 run at
  once. The next `run start` records each finished audit as a signed
  `hook.audit` ledger row (`passed`, `escape` or `unavailable`). An audit
  whose reviewer is down, timed out or stopped is `unavailable`: it stays
  pending, is never counted as passed, and runs again at the next
  `run start` for the files it did not judge (files it approved are not
  reviewed again). The job deletes its own snapshot, so `run start` never
  waits on that.
- **Escape.** When the audit finds a problem, code-forge writes a signed
  `hook.audit.escape` ledger row (escape id, commit, file, finding,
  severity) and a binnacle found entry naming the commit, the file and the
  finding, plus a signed state `<git common dir>/code-forge-hook/proof-skip`
  that says `state off`. What turns off depends on the finding (B1381):
  - **Warning or nit:** skips are off for that file only. `review --staged`
    and the deferred hook send it to the reviewer (no per-file cache hit, no
    generated-file skip, no proven-file skip); every other file keeps its
    skips. The whole-index cache is skipped while the escaped file is
    staged.
  - **Critical, empty or unknown severity:** all skips are off (the
    whole-index and per-file caches of B1234, the generated-file skip of
    B1236 and the proven-file skip of B1235), as before.
  - **Fail closed:** an escape id the signed `off` state names but no ledger
    row holds, a ledger that cannot be read, and an `off` state that names
    no escape turn all skips off. A state file whose MAC does not verify, or
    one written by hand, counts as no state: the escape rows keep their
    effect even when the state file is deleted.

  A hand edit of a generated file is still refused. A signed `state off`
  written before B1381 is read the same way, so its warning escapes now
  turn off only their files.
  Criticals found by the audit are never waived by it.
- **Snapshot safety.** Context files copied into the audit snapshot never
  replace a file of the commit and never go through a symlink or a
  non-folder the commit checked out, so nothing is written outside the
  snapshot. A commit whose context path leads outside the repository makes
  the audit's review refuse (`leads outside the repository`): that audit
  stays pending, never passed.

**The notice line.** While any skip is off, `run start`, `code-forge status`
and `code-forge doctor` each print one line (status on stderr, doctor as a
`WARN` row named `proof skips`; `status --json` adds a `proof_skips` object
with `all`, `files`, `escapes` and `notice`). With no active escape there is
no line. When the repository has no proof-skip state file and the
project's ledger reads cleanly with no `hook.audit.escape` row, the three
commands make no git call for the switch and print nothing. An escape row
with a deleted state file still prints the line, and so does a ledger that
cannot be read, escape row or not: it turns every skip off (`the ledger
cannot be read (...)`):

```text
proof skips off for native/cmd/x_test.go (escape d6414c6ec588ccaf, warning); next: code-forge hook skips on (after you fixed the file)
proof skips off for all files: src/a.txt (escape 5b0c9e1d2f3a4b6c, critical); next: code-forge hook skips on (after you fixed the file)
```

**Turning skips back on.** After you checked and fixed the escaped files,
run at a terminal:

```sh
code-forge hook skips on
```

It lists the active escapes (id, severity, file, finding) and asks you to
confirm. On yes it writes a signed `state on` (with your hook signer,
`~/.code-forge/store/hook-receipt.key`, never in the repository) that names
every escape id in the ledger plus every id the current state names. It is
owner-only: it refuses without a terminal, has no `--yes`, and refuses while
any run of this repository has an active autopilot grant. **Agents never run
it**; an agent that meets the notice reports it to the owner. The escapes
you cleared stay cleared: a later audit escape writes its signed `state off`
with `cleared <id>` lines for them, so it turns skips off only for its own
scope (its file for a warning or nit, every file for a critical one).

### Deferred review in linked worktrees (B1238)

In a linked worktree (`git rev-parse --git-dir` differs from
`--git-common-dir`; no other signal is used) the pre-commit hook does not
wait for the model. It runs the changelog check and the same skips as
`review --staged` (whole-index cache, generated files, proven files,
per-file cache). When files remain that a model must review, it starts their
review in the background and the commit returns at once (about 0.4 s in the
test; the bound is 1.5 s):

```text
code-forge pre-commit: linked worktree: review of src/a.txt runs in the background (log <git common dir>/code-forge-hook/deferred/<hash>.log); the push gate waits for it
```

Deferred reviews share **two machine-wide slots** under `~/.code-forge/locks/`.
With both busy, a review queues and logs `waiting for a deferred-review slot (2 busy)`
once. Queue time consumes its `--max` bound; a timeout records a refused review
and the push gate refuses it. Kernel flock releases the slot on exit or crash.
Deferred reviews and background hook audits use nice at least 10 without macOS
background I/O throttling, so reviews that the push gate waits for can still
make progress under heavy machine load.

The background review is `review --staged` on a snapshot of the commit's
parent and index tree. Its log and state live in
`<git common dir>/code-forge-hook/deferred/`. A pass writes the commit's
signed receipt (B1240), so the push gate accepts the commit with no further
call. A commit whose files are all skipped, any setup doubt, or a background
review that cannot start falls back to the blocking review, as before.

Before reviewing, the child waits up to 30 seconds for the commit to appear.
For `git commit --amend`, it reviews the whole amended commit against its
real first parent, moves its state while holding the new lock, and signs
that parent/tree pair. An immediate push waits for the replaced HEAD's live
review to publish the amended key. A normal commit keeps the previous HEAD
as its parent.
If the commit does not appear within that wait (for example, an aborted
commit or a slow editor), it reviews the original snapshot; the push gate
still requires a receipt or review for the commit's actual parent and tree.
After that fallback review, the same child polls HEAD every second until ten
minutes from startup and reviews a late amend against its real first parent.

The push gate (B1237) waits for an unfinished background review of an
outgoing commit, up to the pre-push hook's `--max` for the whole push:

- a pass lets the commit go;
- a finding refuses the push and prints the review's output (file and
  finding);
- a timeout refuses the push (`timeout waiting for the background review`);
  the review keeps running, and a later push uses its result;
- a background review that died refuses the push (`background review
  died`); the next push reviews the commit itself.

The main checkout never defers: a commit there waits for its review as
before. Hooks installed before B1238 run `review --staged` directly; run
the first ordinary command after an update to refresh the installed hook and get
the deferred review. A manual `code-forge hook install` also refreshes it. The hook runs
`hook pre-commit` and `hook deferred-review`, internal commands; you do not
call them yourself.
