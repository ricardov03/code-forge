# Portable design commands

## design init

Run `code-forge design init` from the project root. It creates `design/design.json`
with an empty `scope` and widths 390/768/1440; `tokens/tokens.css` with light and
dark rules; `tokens/system.html`; and `screens/template.html`. It creates the
assets, directions, screens and reviews directories. Repeating init creates only
missing files and never replaces existing bytes. Symlink directories are refused.

Use `code-forge design init --plan <full-plan>` to fill `design.json.scope`
from every unique `page` id in the full plan table, in plan order, including
deferred pages. This updates only scope, preserving screen files and approvals.
Otherwise list full-scope screen ids manually (an array of kebab-case strings).
Copy the template to `screens/<screen>/v1.html` and change its token link from
`../tokens/tokens.css` to `../../tokens/tokens.css`. Each screen has `screen.json`: title, optional group/widths, and
`versions: [{"file":"v1.html","tradeoff":"Why this version","answers":[]}]`.
Directions use `directions/<id>/index.html` plus `direction.json` with title,
tradeoff and optional model/brief. The three contracts live in
`schema/design.schema.json`, `design-screen.schema.json` and
`design-direction.schema.json`. Discovery orders screen versions numerically.

Screens may link shared tokens and assets inside `design/`. Keep reviewed versions
unchanged and put feedback in the next numbered version. Review files and the
approval outcome belong in `reviews/` and `outcome.json` respectively.

## design check

`code-forge design check [--json]` checks all HTML/CSS and each artboard's local
dependency chain. Remote URLs, absolute paths, escapes outside `design/` and
symlinks out are errors, including in CSS imports and image srcsets. Inline data
URLs and fragment links are allowed. `SharedLinksAllowed` in `native/design/links.go`
is the single shared-file policy switch. Missing dark rules produce a warning.

Check also validates scope and manifest/file sync, immutable reviewed versions,
every approved file hash, and gallery freshness. It exits 1 on any problem and 0
when only warnings remain. The JSON has `ok`, `problems` and `warnings` arrays
(entries have `code`, `file`, `message`) plus the status fields below.

Review files use the gallery export contract. Reviewed HTML is compared with the
Git commit that first added its review; an uncommitted review uses HEAD. Commit
screen versions before importing reviews: an untracked version has no immutable
baseline and fails check. This check writes no baselines or review metadata.

Gallery builders call `design.InputHash` (all tree files except root index.html)
and embed `<!-- code-forge-design-input-sha256:<hash> -->` in the generated page.
A missing gallery is allowed until the first build; an existing one must match.

## design status

`code-forge design status [--json]` reports discovered `screens` (numeric version
order), `directions`, problems, warnings and `inputHash`. Each screen has its ref,
file, title, tradeoff, `approved`, `stale`, `lockHash` and `files` hashes. The lock
includes the HTML and every transitively linked local file, including shared
tokens and assets. Outcome paths are project-relative (`design/screens/...`).

`allApproved` is true only for a nonempty scope with a valid owner-approved
version for every screen and no check problems. An empty scope is false. Status
returns 0 for inspection even when it reports problems; automation should inspect
`allApproved` or use `check` for an exit-code gate.


## design approve

`code-forge design approve login@v1 settings@v2 [--note "Use these exact screens"]`
approves a batch with one terminal confirmation. Alternatively use
`code-forge design approve --from exported-review.json [--note "Owner decision"]`.
Only `approve` review intents are selected; rejected and neutral items are ignored.
References must name screen versions; direction intents cannot be signed as screen approvals.

Approval requires terminal stdin (`stdinIsTerminal`), has no `--yes` and is refused
while an autopilot grant is active. `design:approve` is a fixed deny scope. There
is no browser action that writes approval. The command lists quoted file paths
and SHA-256 values for the entire resulting outcome before asking once. It uses
the latest project run (which must be active in this workspace); a conflicting
`CODE_FORGE_RUN_ID` is refused.

The command rechecks the grant under the run lock, compares the preview with
current files, seals the outcome through `outcome seal`, and signs it through the
shared `outcome record --step design` path. The lock lists each selected screen
and every transitively linked token/asset. `approved_by` is `owner`; notes are
appended to `decisions`. Replacing a screen removes its earlier approved version.
An unselected stale screen approval is cleared and listed before confirmation,
so approving changed shared tokens never silently revives another screen.

Cancellation or a refused boundary leaves the outcome and ledger unchanged.
Changes during confirmation require a new inspection and confirmation. A signer
failure restores the prior outcome. Rebuild an existing gallery after approval,
since approval changes its build inputs.

## Block integration

See [portable design review](../../docs/design.md) for the complete workflow,
[code blocks](code.md) for automatic design gates and outcome proof checks, and
[gallery/import](design-gallery.md) for the companion commands.
The shared-link policy is `design.SharedLinksAllowed`; gallery build delegates
link validation to `design.LinkedFiles` and path containment to `design.Resolve`.
