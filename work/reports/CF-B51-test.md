# CF-B51 test report

Status: PASS
Checks: scripts/test.sh: 1199 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Done when:
- The test runs in its own database, every assertion unchanged: checked by reading `internal/db/remove_songkick_migration_test.go`
  and its diff (only the package, pool, user helper, comment and cleanup changed). `testdb.Isolated` creates a new database per call
  and drops it. The four count assertions would fail if 0032 left a songkick row or deleted a ticketmaster one (by reading; the
  migration was not mutated). It passed, not skipped, in the full run.
- Full `scripts/test.sh`: proven by the run above. The one skipped test is TestJSONLDViability, unrelated.

Extra run: the test 25 times beside the `internal/rate` tests matching Reserve/Release/Account/Ledger (`scripts/test.sh --go`, -count=25,
both packages in one run): 25 of 25 passed, last line "== partial run passed (not a full pass)". The old version was not run, so the
original flake was not reproduced; the cause is confirmed by reading `internal/rate/testdb_test.go` (it empties both ledgers).

Tests added: none; the existing assertions cover the brief.

Failures: none

Beyond the brief:
- Low, existing, test only: `internal/fallback/chain_test.go` has the same exposure. The test ending near line 203 charges
  `rate_ledger` in the shared database and then expects its ticketmaster row, so an `internal/rate` setup in between would fail it.
  The window is short and I did not see it fail. `testdb.Isolated` would close it.
Notes: none
