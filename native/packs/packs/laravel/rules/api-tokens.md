# API and mobile tokens
Set sanctum.expiration to a positive integer, at most 129600 minutes (90 days).
Schedule expired-token pruning; test expired tokens are denied.
Document API contracts and idempotency keys for retriable mutations.
Token expiry is machine checked; endpoint semantics need integration tests.
