# Portable design review

Keep every page of the full project scope as HTML in `design/`. Build a gallery
that opens locally, collect feedback, then sign exact screen versions in the
owner's terminal before implementation. All commands run in Go.

```sh
code-forge design init --plan plans/full.md
# Create screen HTML and metadata for every page in the full plan.
code-forge design build
code-forge design open
code-forge design check --json
code-forge design status --json
# Commit screen versions before import: immutability uses Git history.
code-forge design review import downloaded-review.json
# Owner at a terminal, with no active autopilot grant:
code-forge design approve --from design/reviews/<saved-session>.json
code-forge design build
```

`design init` creates missing files and preserves existing files. With
`--plan <full-plan>`, it replaces only `design.json.scope` with the full plan
table's unique `page` ids in plan order, preserving screens and approval locks.
Without `--plan`, fill scope manually. `design.json` names the project, scope,
groups and preview widths. Screens live in `screens/<screen>/vN.html`, with a
`screen.json` describing each version's tradeoff and answered comment ids.
Directions live in `directions/<id>/index.html` with `direction.json`. Screen ids
are kebab-case; references are `login@v1` and `direction:calm`. After review,
create a new version rather than editing the old one.

Screens may link `tokens/` and `assets/` relatively inside `design/`; the folder
must remain portable together. `design.SharedLinksAllowed` in
`native/design/links.go` is the single policy switch. `check` validates transitive
HTML/CSS resources, remote URLs, escapes, symlinks, manifest sync, missing scope
screens, reviewed-version immutability and approved hashes. Missing dark rules
are warnings. A built gallery carries `design.InputHash` through the shared
`design.BuildHashMarker`; changing any input makes it stale until rebuilt.

`build` shares discovery with `check` and `status`, including versions found on
disk. The generated `index.html` contains the gallery data and previews; it needs
no server, account or network. `open [<screen>]` rebuilds and launches the default
browser. The gallery offers widths, version comparison, dark mode, keyboard
shortcuts and a local draft. Copy or download a review, then import its JSON
file, or pipe it into `code-forge design review import -`.

Imports validate the version 1 review contract, reject unknown or duplicate keys,
and append one session per import. Status uses that same loader. The gallery
marks approve intents; it never writes the approval lock. `design approve
login@v1 settings@v2` or `design approve --from <review>` needs the owner at a
terminal, offers no `--yes`, and refuses an active autopilot grant. It seals exact
screen files and their local dependencies into `design/outcome.json` and signs
the existing `outcome.recorded` path. Editing a locked dependency stales approval.
Rebuild after approval or import to update the gallery.

Blocks owning `design/`, a subtree, or `design/**` automatically run `design.check`
in `gates run` and at close, including when configured test gates are disabled.
Use an acceptance clause with `kind: human_check` and `approval: design`. After
code close leaves `awaiting_human_check`, the owner runs:

```sh
code-forge block human-pass DESIGN --run <r> --note "Reviewed all pages" --proof design/outcome.json
```

The proof must be this block's actual outcome, `design check` must pass, and the
lock must cover the block's screens with current owner approvals. Broad design
ownership requires every scope screen approved. The dry run performs the same
proof checks without confirmation or writes. The normal owner terminal and
no-autopilot guards still apply. Code waits through `--after DESIGN` or pipeline
`--after-outcome design`.

F010 consumes `design status --json`'s `allApproved` boolean for the full
`design.json.scope`. Empty scope, missing approvals, stale hashes or check
problems keep it false. `mvp cut` synchronizes scope from the full plan and
refuses `mvp_design_not_approved` until it is true, including for deferred pages.
Private skill adapters are B1068.

Owner decisions (2026-12-03): screens may link shared `design/tokens/` and
`design/assets/` files, and the approval lock hashes every linked file, so a token
or asset change shows a stale approval for each screen that uses it. The gallery
was checked offline in Safari, including dark mode, and is approved as a
wireframe review tool: it is complete for reviewing and approving screens, but
its final visual presentation (UI/UX) is planned work after 1.0.0 (B1187).

See the [command reference](reference/commands.md), [outcomes](outcomes.md),
[pipelines](pipelines.md), [coder workflow](../skill/references/code.md),
[design commands](../skill/references/design.md) and
[gallery workflow](../skill/references/design-gallery.md).

Browser automation can wait for `html[data-review-state="restored"]` before
checking a gallery after navigation or reload. The page sets this marker after
restoring its local draft and rendering the initial view, including when browser
storage is unavailable.
