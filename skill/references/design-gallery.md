# Portable design gallery

`code-forge design build` reads `design/design.json`, every screen and direction
manifest, reviews and the outcome lock into deterministic `design/index.html`.
Open the whole design folder locally: `code-forge design open [<screen>]` rebuilds
when inputs change, then uses macOS `open` or Linux `xdg-open`.

Preview resources may link shared tokens and assets inside `design/`; paths and
symlinks escaping that folder are refused. Previews inline their local resources
and run sandboxed. An explicit theme message sets `data-theme` and `color-scheme`
in each preview, so dark mode does not depend on file iframe inheritance.

For standalone screens, include this snippet before `</body>`:

```html
<script>document.documentElement.dataset.theme = new URLSearchParams(location.hash.slice(1)).get('theme') || 'light';</script>
```

Safari owner check (one step): double-click `design/index.html` in Safari, toggle
Dark, and verify the preview switches to its dark token colours while all screens
and local images/fonts load with networking disabled.

The gallery marks review intents only; terminal owner approval signs the lock.

Browser checks run the built page from `file://` in Chrome or a Chrome headless
shell (`CHROME_BIN` may select it). Per the lane owner's test contract, a machine
without a Chrome binary skips with a clear message; Ubuntu CI supplies Chrome.
A skip is not release proof. Set `GALLERY_REQUIRE_CHROME=1` for a release proof
run to fail if Chrome is missing. B1063 uses chromedp real-time polling for
iframe theme messages, including real dark token colours and the Canvas
fallback, and requires Chrome to exit successfully, with one exception: a
teardown watchdog is logged and tolerated after a rendered result and graceful
cancellation, provided the output contains no separate crash diagnostic.
The watchdog regressions launch real Chrome directly, then simulate that
diagnostic at the observed-exit boundary after a successful shutdown. This
keeps the fixture portable across Linux and macOS while preserving failures for
missing results, failed cancellation and other nonzero exits.
The isolated mock keychain
avoids native keychain teardown hanging under a fresh macOS test HOME; real-time
polling avoids virtual time exhausting the theme timer before iframe replies.
Normal developer runs retain the required clear skip.

Review UI (B1064): filter the latest-version grid by status or group; signed
approvals alone count toward the scope bar. Open a card for version tabs,
tradeoffs and answered comments. Choose Phone 390, Tablet 768, Desktop 1440 or
Fit. Select two to four versions or directions to compare; Sync scroll is optional.

Shortcuts: `j`/`k` next/previous, `a` mark approve intent, `r` reject (reason
required), `c` comment (optional location), `1`/`2`/`3`/`0` widths, `d` dark,
`s` compare, `e` copy review, `?` help. Typing in fields keeps these keys literal.
Drafts use localStorage when available. Enter a reviewer name, then Copy review
or Download review. If clipboard access fails, copy the JSON from the dialog.
Storage failure never prevents review or export. Exports use the shared
`code-forge.design-review` version 1 contract, ready for terminal import/signing;
no browser action writes an approval lock. Deep links accept
`#screen=home&v=2&w=390&theme=dark`.

B1064 browser tests use chromedp v0.10.0 and file fixtures only. native/vendor
carries chromedp v0.10.0 (B1067), so Go commands need no `-mod=mod`.

Import a review (B1065): `code-forge design review import session.json`, or
`pbpaste | code-forge design review import -`. Import validates the version 1
contract in `schema/design-review.schema.json`, including unknown fields,
relative file paths, UTC creation time, required rejection reasons and globally
unique comment ids. Errors identify paths such as `items[2].verdict`.

Each valid import creates a new `design/reviews/<time>-<who>.json`, including a
collision suffix when needed; existing reviews are never overwritten. The
reviewer name is sanitized only for the filename. Review contents keep the
original name, comments and intents. Invalid input writes nothing, and a symlink
for `reviews/` is refused. Import prints comments, rejection reasons and approve
intents, followed by the exact `code-forge design approve --from '<saved-file>'`
command when there are intents. Run that command as the owner in a terminal to
sign them. Import itself never updates the approval lock.

## Block integration

See [portable design review](../../docs/design.md) for the complete workflow,
[code blocks](code.md) for automatic design gates and outcome proof checks, and
[design checks and owner approval](design.md) for the companion commands.
The shared-link policy is `design.SharedLinksAllowed`; gallery build delegates
link validation to `design.LinkedFiles` and path containment to `design.Resolve`.

Browser automation can wait for `html[data-review-state="restored"]` before
checking a gallery after navigation or reload. The page sets this marker after
restoring its local draft and rendering the initial view, including when browser
storage is unavailable.

The reload regression uses a loopback origin with the exact draft captured from
the offline workflow. Chrome may lose file-URL storage across documents even
after page initialization; offline actions and the storage-unavailable fallback
are still checked from `file://`.
