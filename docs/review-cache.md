# Approved review cache

Approvals are stored under `.code-forge/review-cache/`, outside version control.
Only a signed passing review can seed an entry. Failed, unavailable and answer
reviews do not seed it. Entries authenticate the original approval with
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

An approval is neither stored nor reused if the project ledger contains a
`review.stale_finding` row for its run, file and round without an `outcome`
key. The block must also match when the stale row names one. Reuse checks the
original `from` approval’s run, including across runs. These legacy entries
fall back to ordinary review; explicit outcomes keep the normal cache rules
(B1335).

The same worker path serves reopened blocks, later attempts, lane reruns and
re-reviews queued by `block rebase --accept-landed`. Every request recomputes
its identity after content and acceptance checks. Different hunks or acceptance
clauses always miss; a corrupt cache entry falls back to ordinary review.

Frozen block-diff reviews use a separate batch identity. Every changed file,
unchanged owned file, exact diff, full lens, complete packet (including file
checks), configuration, context and acceptance revision must match. Only a
clean batch whose file checks and sampled audit passed seeds one batch entry;
it never seeds ordinary per-file entries. A hit signs current-run approvals
for all members with the original approval as provenance. Sampled B1047 audits
still run fresh full per-file sessions on a hit and can block its approvals.
Cache hits consume no batch review round. The same-run frozen peer result also
requires the current complete identity before reuse.

`TestC30FrozenCacheReuseAndGuards` exercises cross-run reuse, every identity
dimension, opt-out, tampering, ordinary per-file isolation and fresh audits.
