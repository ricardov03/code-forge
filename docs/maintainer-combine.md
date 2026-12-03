# Checking a combined changelog

After each lane merge, run:

```sh
GOMAXPROCS=4 python3 plans/tools/forge/p4/changelog-check.py "$PWD" --merge HEAD
```

This calls the Go maintainer command `cf-release changelog-merge-check HEAD`.
It checks the committed merge result against every parent's additions to
`[Unreleased]` since their common merge base. A missing entry exits 2 and prints
its parent SHA and full entry. A reworded entry with the same block attribution
at its start or end counts as preserved; an entry without an id must survive
verbatim (line wrapping may change). A clean union exits 0. Invalid refs,
non-merge commits and missing changelogs fail closed with a reason.

`codex/cl-lost.sh <worktree> [merge-ref]` is a short wrapper for the same check;
it now fails on loss instead of only printing lines. The ordinary
`changelog-check.py <worktree>` check remains available for branch shape and
placement checks. It does not replace the post-merge preservation check.

Rerere remains enabled under the maintainer's existing Git settings. The check
examines the final committed result, including any replayed resolution, so a
silent lost line is caught regardless of how that resolution was produced.
Restore every reported entry (or reword it under its block id) before continuing
the combine. This check is read-only and makes no Git configuration changes.
