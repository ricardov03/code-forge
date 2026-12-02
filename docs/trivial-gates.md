# Warm trivial gates (B1042)

A trivial coder receives a context pack assembled from the current rules, brief and acceptance. Its signed pack hash identifies reusable bytes: an unchanged verified file is kept in place; a missing or altered file is republished. This reuses context, while each coder remains a separate L0 session.

Keep one behavior test and B1034's regression clause in acceptance:

```yaml
- clause: tiny change works
  tests: [TestTiny]
- clause: 'regression: prior command output is preserved'
  tests: [TestLegacyOutput]
```

`gates run --run <run> --block <block>` forces named Go tests for trivial blocks. Every declared name must exist unambiguously; missing tests, missing regression clauses, `--full` and `--packages` refuse without a package fallback. Only those names run, alongside the configured structural gates. The B1034 plan checker enforces the per-interface planning requirement before dispatch. `TestB1042TrivialNamedGate` proves regression names run alongside the behavior test and a missing clause refuses; `TestB1034PlanRegressionFixtures` proves the existing-interface planning refusal.

Before starting tests, the gate publishes exact-content review tickets. The worker reviews the block's changed files in one quick L2 session and signs each file hash. The ordinary close joins review evidence and the green test gate: a red test or finding blocks the shortcut, and edited content needs fresh approval. No signature or critical finding is waived for speed.

`block land` refuses trivial blocks, including push/CI flags. Close and commit locally, then integrate through the wave combine. B1053 supplies speed measurements after combine.
