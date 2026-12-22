# CF-B51: Give the Songkick migration test its own database

Story: https://app.notion.com/p/43e074d920fe81a88320de44d179d523
Depends on: none
Checks: scripts/test.sh

## Goal
`TestRemoveSongkickMigrationDeletesOnlySongkickCounters` stops failing at random. It uses the shared test database, and `internal/rate`'s
test setup empties `rate_ledger` there while it runs.

## Context to read
- `internal/db/remove_songkick_migration_test.go`: the test.
- `internal/db/alert_migration_test.go`: the pattern (external package `db_test`, `testdb.Isolated(t, "../../migrations")`, its user helper).
- `internal/testdb/testdb.go`: `Isolated`. It imports `internal/db`, so the test must be in package `db_test`.

## What to build
Move the test to package `db_test` and give it `testdb.Isolated`. Drop the cleanup its own database makes pointless. Keep a one-line
reason in the comment (CF-B24, CF-B51).

## Out of scope
Every other test, `internal/rate`'s setup, all non-test code.

## Done when
- [ ] The test runs in its own database, with every assertion unchanged.
- [ ] A full `scripts/test.sh` ends with `== all checks passed`.

## After merge (Peter)
None.

## Tests this task may change or remove
Only this one, setup only.

## Invariants
CFI-12.
