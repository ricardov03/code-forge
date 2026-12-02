# Test database
Money and lock paths use the same database engine as production, never SQLite.
Set CODE_FORGE_PRODUCTION_DB_ENGINE to the actual PDO driver (mysql or pgsql).
Provision an isolated test database; do not point tests at production data.
Test lock contention and rollback on that engine in foundations/domain tests.
