# Approved review cache

Approvals are stored under `.code-forge/review-cache/`, outside version control.
Only a signed passing review can seed an entry. Failed, unavailable, answer and
batch reviews do not seed it. Entries authenticate the original approval with
a private repository key; they share the signer's same-user trust boundary.

The identity covers the file content hash, exact diff hash, lens texts, reviewer
configuration, rules and peer context, and acceptance clauses and revision.
The file path is part of context. Configuration or context changes select a new
namespace, invalidating all old entries for that context. Old namespaces are
retained on disk; they are never used under a different identity.

`report` adds `review_cache.re_reviews` when repeated ticket reviews occur.
The counter is backed by signed `review.repeat` rows. It counts review requests
following an earlier completed review of that run, block and file, including
reopened blocks, later attempts and rebase requests. Cache reuse is described
separately when enabled; storing an entry alone does not approve another ticket.

## Reuse and opt-out

`review.cache` defaults to `true`. Set it to `false` to disable both lookup and
storage. `init` includes the key and `config fix` preserves either boolean value.
A matching ticket writes a new signed `review.approved` row with `source: cache`
and `from` containing the original approval row. A hit starts no review session.
`report` lists `review_cache.hits` alongside repeat requests.

The same worker path serves reopened blocks, later attempts, lane reruns and
re-reviews queued by `block rebase --accept-landed`. Every request recomputes
its identity after content and acceptance checks. Different hunks or acceptance
clauses always miss; a corrupt cache entry falls back to ordinary review.
