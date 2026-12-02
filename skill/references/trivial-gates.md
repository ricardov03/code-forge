# Warm pack and parallel trivial review (B1042)

Give the trivial L0 coder its context pack. The pack is reused only when the verified pack hash and current file bytes agree; any rules, brief or acceptance change invalidates reuse.

Declare exactly one behavior test and a `regression:` acceptance clause with named Go tests (the B1034 interface). The gate runs only these names and refuses missing or ambiguous names instead of running a package. It publishes review tickets before tests start so the worker can run one quick signed batch review concurrently. Close still joins the gate and each exact-content approval. A red test or any finding stops the shortcut; escalate the next attempt to code.

Land trivial work through the wave combine. Do not run a block's own land, push or CI. B1053 measures the speed change after integration; do not invent a lane-local number.
