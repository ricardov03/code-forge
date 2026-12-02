# Coder inputs

Claude coder sessions deny Read access to `~/.ssh/**`, `*.pem`, `*.key`, `.env*` (except the exact `.env.example` basename), `~/.aws/**`, `~/.config/gcloud/**`, `~/.docker/config.json`, `~/Library/Keychains/**` and `/Library/Keychains/**`. Rules accompany the fixed command deny list.

Add project paths with `coder.read_deny` (see [example](../examples/coder-inputs.yml)). This additive list accepts `*`, `**` and `?` globs and never replaces defaults. Negation rules are refused. Absolute filesystem paths in project additions are rendered with Claude’s `//` absolute-path syntax. Close flags explicit sensitive-path access attempts in tool calls and shell transcripts as `sensitive-path-read`; tool results and prose inside structured messages do not count.

Claude Read permissions do not prevent arbitrary shell programs from reading files. The transcript check detects explicit paths; it is not OS filesystem isolation.

Path syntax follows the [Claude permission reference](https://code.claude.com/docs/en/permissions#how-path-patterns-match).
