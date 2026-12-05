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
unstaged edits and released history are excluded. Partial commits use Git's
temporary index for the intended commit (B1151).

`code-forge hook install --changelog-only` installs only this check: no staged
review, no model and no cost. It cannot be combined with `--max`; a later plain
`hook install` turns the review back on (B1198).

The hook then runs `code-forge review --staged --max 300`.
It uses the project's configured reviewers, lenses and budgets through
the normal review flow. It reviews an isolated local snapshot of the index;
unstaged edits are excluded. Runtime `.code-forge.yml` and `.code-forge/`
state are excluded from review, like ordinary discovered review.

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

### Time limit (`--max`)

`--max` is the longest the hook waits for the review, in seconds; a review
that is not done by then refuses the commit (`timeout; commit refused`). The
default is 300 seconds in `hook install --help`, the command reference's
`--max` data and the installed hook (B1199; it was 60). Field data from real
hook runs: the median review takes 29 s and the 90th percentile 121 s per file,
so `--max 120` refuses about 1 commit in 10. Keep 300 or more; lower it only
for small, fast commits. `hook install --max 600` changes the wait to 600
seconds. A cached approval answers at once, whatever the limit.
An outer deadline also bounds the review process startup and cleanup
(review wait plus 10 seconds); local snapshot git operations each have a
30-second deadline.
The hook pins the installing binary's absolute path. When that file is gone (an
npm or nvm reinstall moved it), the hook uses `code-forge` on `PATH` and says so;
with none on `PATH` it refuses the commit with the old path and
`Run: code-forge hook install` instead of a bare exit 127. Run
`code-forge hook install` again to pin the new path (B1197).

An exact approved index/base/config/lens/intent match uses the authenticated
B1048 pass cache before starting a worker or model. The cached path has no
model spend. Changed staged bytes, base, configuration, lenses or acceptance
invalidate that pass. `review.cache: false` disables reuse. The normal review
cache also remains active inside the review flow. Failed reviews are never
cached. This cache is a same-user boundary, like the normal review cache.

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
