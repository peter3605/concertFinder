# CF-B44b-ci: The send-lock test hangs on CI

Story: CF-B44 (CI fix round; the code is on the branch as 36e3b80)
Checks: scripts/test.sh

## Goal
CI is green again, and the condition that made it hang is written down and pinned for production.

## What happens
Deploy's Go test times out after 10 minutes in `TestTwoOnSaleSendsAtOnceSendOneMessage` (runs 50968504686 and 50971643344, the same each time).
`db.WithSendLock` holds one connection while its work takes a second from the same pool. The test starts four sends at once; the test
pool uses pgx's default, max(4, CPUs), which is 4 on the runner. Four waiting transactions take all four connections, and the one that has the
lock waits for a fifth for ever. A Mac has more CPUs, so it passes here.
Production is believed safe: `db.DefaultMaxConns` is 20 and River runs five workers, so at most five of these hold a connection.

## Context to read
`internal/db/digest.go` (`WithSendLock`) and its callers, `internal/db/pool.go`, `internal/testdb`, `cmd/server/main.go` and wherever River's
worker count is set, `internal/jobs/on_sale_more_test.go`, the CF-B47a tests of the same lock.

## What to build
- Reproduce it first, with a pool of 4 connections, and say so in the report.
- Give tests that run sends at once a pool of the size production uses (`db.DefaultMaxConns`), whatever the machine's CPU count. Do it in the
  test's own setup or in `testdb`, whichever is smaller. Every other test that runs several sends at once gets the same.
- A deadline on the context of those tests, so that a future hang fails in seconds with a clear message, not after ten minutes.
- A test that pins the production margin: as many different people's sends at once as River has workers, on a pool of `db.DefaultMaxConns`, all finish;
  and an assertion that `DefaultMaxConns` is at least twice the worker count. If the worker count is a bare number in `main.go`, move it to a named
  constant, same value.
- One warning at startup when `DB_MAX_CONNS` is set below twice the worker count, beside the other startup warnings. It never refuses to start.
- `WithSendLock`'s comment says the pool must hold two connections per concurrent send, and what happens otherwise.

## Out of scope
How the lock works, the worker count, the pool's default, every file of CF-B48b that is uncommitted in the tree (web, iOS, docs/store-copy.md,
docs/public-path.md, `internal/jobs/alerts_retention_test.go`). Do not touch or stash them.

## Done when
- [ ] The report shows the hang reproduced on a pool of 4 and gone with the fix.
- [ ] The tests above exist, and the four-sends test still asserts exactly one email.
- [ ] A full `scripts/test.sh` passes. CI on the push is the final proof (orchestrator).

## Tests this task may change or remove
Setup only of the tests that run sends at once. No assertion is weakened, none removed.

## Invariants
CFI-7 (one message), CFI-11 (a low `DB_MAX_CONNS` warns, never stops the server).
