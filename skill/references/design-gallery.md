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
run to fail if Chrome is missing. The local B1063 proof ran successfully with the
installed Chrome headless shell, including real dark token colours and the
Canvas fallback. Normal developer runs retain the required clear skip.
