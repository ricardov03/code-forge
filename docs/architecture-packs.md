# Architecture stack packs

A stack pack records package recommendations, short rules and checks. Selection is
read-only: install, enable and check commands are data for the reviewed foundations
block, never commands run by the loader.

The Go module embeds `native/packs/packs/<stack>/pack.yml` and sibling assets. Its
logical asset root is `packs/<stack>/`. Go embedding cannot read outside its package.
Only shipped stacks are returned by `packs.List()`; test packs live in `testdata`.

```yaml
stack: example
packages:
  - name: vendor/package
    manager: composer
    dev: false
    when: money
    install: composer require vendor/package
    enable: []
    rules: [rules/money.md]
    checks:
      - id: money-test
        command: vendor/bin/pest --group=money
        category: money
        machine: true
    facts: 'Package claim; cite the upstream documentation URL here.'
```

Required entry fields are unique `name`, `manager` (`composer`, `npm`, `go`, `none`),
`when`, nonempty `install` and `facts`. Check IDs are unique across a pack and need
nonempty commands and a category: auth, money, tenant, migrations, types, style,
arch, other. `machine: false` denotes a review obligation, not executable proof.
Rules and optional `templates` are relative existing asset paths without traversal.
`post_update` commands are printed advice, never composer script mutations.
An optional `docs_mcp: {name: ..., command: ..., args: [...]}` reserves the data
boundary for B1056; loading does not prove that a docs MCP is registered or answers.
Unknown YAML fields and multiple YAML documents are refused.

`when` accepts `always`, named flags, `!`, `&&`, `||` and parentheses. Precedence is
negation, AND, OR. Every expression is validated, including unselected branches.
Missing flags are false; unknown flag names in packs or answers are errors.
`packs.KnownFlags()` supplies the sorted vocabulary: money, multi_tenant, inertia,
vue, react, livewire, mobile, api, auth, search, files, realtime, i18n, audit,
primevue and locks. Interview answers must map onto this plain `packs.Flags` map;
that adapter is the B831/combine hookup, with no dependency on archdoc types.

Go consumers call `packs.Load(stack)`, `pack.Select(flags)`, and
`pack.ReadAsset(relativePath)`. Selection preserves YAML package/check order and
returns rule/template paths once in first-use order. `pack.ShowJSON(flags)` returns
stable indented JSON with a trailing newline; `packs.List()` sorts stack names.
This is the serialization boundary for the architecture lane's
`architect packs list | show <stack> [--answers <yaml>] [--json]` hookup; this lane
adds the library, not the architect verb. Install/apply and live MCP execution are
separate reviewed foundations work (B834/B1056).
