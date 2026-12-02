# Architecture decisions

`code-forge architect check [--file <path>] [--json]` validates
`docs/architecture.md` and prints decisions in file order. JSON includes each
id, area, decision, choice, date, status, superseded_by, do_not_revisit and line.
Invalid input exits 1 with its line; usage errors exit 2.

Keep the file at most 80 lines. Each area uses a level-two heading and a table:

```markdown
## Backend
| id | decision | choice | date | status | why | revisit |
|---|---|---|---|---|---|---|
| A1 | backend | Laravel 12 | 2026-12-02 | accepted | existing stack | yes |
## Commands
- test: php artisan test
```

Ids are unique positive `A#` values. Status is `accepted` or `superseded by Ax`,
where Ax exists and the links have no cycle. Revisit is `yes` or `no` (JSON
`do_not_revisit: true`). Dates use YYYY-MM-DD; reasons stay on one line. Escape
a literal pipe as `\|`. Updates retain old rows so plans can cite their history.
