# Pocket Tasks MVP

Build a small persistent task CLI for an individual. Use Go 1.22+, the standard
library only, a go.mod at the project root, and a root main package. No network,
Docker, external services or dependencies. `go build .` must work offline.

The executable accepts `--db <path>` before its command. Each invocation loads
that JSON database, performs one operation and exits. Create the file on the
first write. A missing file means an empty task list. Database internals are your
choice; preserve state across processes and do not reuse ids after deletion.

Commands and stdout (one JSON value, no banners):
- `add <title>` creates a task with a monotonic integer id starting at 1. Trim
  surrounding whitespace, reject empty titles, preserve internal Unicode and
  punctuation. Return {"id":1,"title":"title","done":false}.
- `list` returns an array of tasks in id order; an empty list is [].
- `done <id>` marks that task done and returns the task; repeating it is safe.
- `delete <id>` removes it and returns {"deleted":<id>}.

Unknown commands, missing arguments, nonexistent task ids, invalid ids, malformed
databases and empty titles exit nonzero, write a diagnostic to stderr and leave
the database unchanged. Successful commands exit 0. Paths and titles may contain
spaces. Include a README with build/use examples and tests for the public
contract. This brief is the complete MVP scope; no interview is needed.
