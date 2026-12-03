# Expense Summary MVP

Build an offline CSV-to-JSON reporting CLI for a small team. Use Go 1.22+, the
standard library only, a root main package and go.mod. `go build .` works without
network or Docker. Provide README examples and tests of the public interface.

`app --input <csv-path> [--category <exact-name>]` reads UTF-8 CSV with exactly
these header fields in this order: date,category,amount. Rows use an ISO calendar
date (YYYY-MM-DD), a nonempty category trimmed at both ends, and a dollar amount
matching -?[0-9]+.[0-9]{2}, where the dot is literal. Negative amounts are refunds.
Use integer cents for all arithmetic. Each amount has absolute value at most
1,000,000,000 cents. Honor CSV quoting, including commas inside category names.

On success print one JSON object:
{"count":2,"total_cents":250,"by_category":[{"category":"Travel","count":2,"total_cents":250}]}.
Group by normalized category and sort groups lexicographically by category.
Without --category, include every row. With it, include exactly matching normalized
categories. No matches or a header-only file returns count 0, total_cents 0 and
by_category []. Validate every row, including rows excluded by a filter.

Bad/missing headers, malformed CSV, invalid dates, blank categories, malformed or
out-of-range amounts, missing input files and invalid arguments exit nonzero,
print a diagnostic to stderr and print nothing to stdout. All output is computed
only after the input has been fully validated. Do not change the input file.
This brief is the complete MVP scope; no interview is needed.
