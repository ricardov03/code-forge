# Regression clauses in plans (B1034)

A plan that touches an existing command, flag or endpoint must name the old
behaviour it preserves and a regression test that runs it. For example:

```text
regression: --json preserves the prior output (TestStatusLegacy, F1)
test_command: go test ./cmd -run '^(TestNewField|TestStatusLegacy)$'
```

`plan check` links VERIFIED command/flag/endpoint facts to a block through a
fact token in acceptance or an owned source path in the fact's evidence
command. If an owned file, directory or static glob prefix already exists,
each linked interface needs its own `regression:` clause and named `Test…`
selected by the Go command's `-run` expression. One clause may cover multiple
interfaces when it explicitly names each. New files with no existing owned
prefix do not require an old-behaviour clause.

The check validates a planning contract, not the body of a test. The block's
normal test gate must execute the named tests and prove the prior behaviour.
Keep facts complete: an interface omitted from both facts and acceptance
cannot be inferred from arbitrary application source by the plan checker.
The passing and refused full plan fixtures in `TestB1034PlanRegressionFixtures`
exercise ownership, verified facts, lane recording, and the test command.
