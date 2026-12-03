# Portable design commands

## design init

Run `code-forge design init` from the project root. It creates `design/design.json`
with an empty `scope` and widths 390/768/1440; `tokens/tokens.css` with light and
dark rules; `tokens/system.html`; and `screens/template.html`. It creates the
assets, directions, screens and reviews directories. Repeating init creates only
missing files and never replaces existing bytes. Symlink directories are refused.

List full-scope screen ids in `design.json.scope` (an array of kebab-case strings).
Copy the template to `screens/<screen>/v1.html`; its token link is relative to that
location. Each screen has `screen.json`: title, optional group/widths, and
`versions: [{"file":"v1.html","tradeoff":"Why this version","answers":[]}]`.
Directions use `directions/<id>/index.html` plus `direction.json` with title,
tradeoff and optional model/brief. The three contracts live in
`schema/design.schema.json`, `design-screen.schema.json` and
`design-direction.schema.json`. Discovery orders screen versions numerically.

Screens may link shared tokens and assets inside `design/`. Keep reviewed versions
unchanged and put feedback in the next numbered version. Review files and the
approval outcome belong in `reviews/` and `outcome.json` respectively.
