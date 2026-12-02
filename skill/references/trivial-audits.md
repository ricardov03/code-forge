# Trivial audit guard (B1043)

The project flag `trivial.enabled` defaults to true. Read its live value on every open; false means use ordinary code until a human repairs audit findings and re-enables it. Init and config fix must preserve false. Linked checkouts also honor the main checkout's switch.

The hash of project slug, lane run and block id selects one in ten for a post-promotion full-lens audit of exact committed bytes. The audit signs the commit and file hashes. An unavailable audit is pending and must be retried through combine finish. Any escaped finding disables the project lane and appears in the binnacle; criticals are never waived. Keep the config change visible for the owner to commit. Never turn the flag back on to avoid the stop.
