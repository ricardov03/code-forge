# Authenticated Notes API MVP

Build a local notes API with durable JSON storage and a bearer-token boundary.
Use Go 1.22+, the standard library, go.mod and a root main package. To make the
API testable without sockets or infrastructure, implement a JSON-lines transport:
`app --db <path> --token <secret>` reads request objects from stdin and writes
one response object per line to stdout until EOF. It must work offline without
Docker, listeners or external services. Supply a README and public tests.

Request: {"method":"POST","path":"/notes","token":"secret","body":{"text":"hi"}}.
Response: {"status":201,"body":{"id":1,"text":"hi"}}. No other stdout logs.
- GET /health needs no token and returns status 200, body {"ok":true}.
- Every other request requires an exact token match; missing/wrong token returns
  401 before reading or mutating notes. Do not echo the secret in any response.
- GET /notes returns 200 with an id-ordered array (initially []).
- POST /notes trims a nonempty body.text, allocates a monotonic id starting at 1,
  and returns 201 with the new note {"id":n,"text":"..."}.
- GET /notes/<id> returns 200 with the note.
- PATCH /notes/<id> replaces text after trimming, returning 200 with the note.
- DELETE /notes/<id> returns 200 with {"deleted":<id>}.
- Missing/invalid/nonexistent resource ids and unknown paths return 404.
- Unsupported methods on existing resources return 405. Missing/empty text or
  malformed JSON returns 400. Error bodies contain a nonempty "error" string.

A malformed input line must not terminate processing of the next line. Store
writes in the chosen --db JSON file; restarts preserve notes and the next id
without reusing deleted ids. A missing db starts empty. All rejected requests
leave stored notes unchanged. Nonempty --token is mandatory; startup errors exit
nonzero with stderr diagnostics. The brief is complete; no interview is needed.
