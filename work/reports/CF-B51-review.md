# CF-B51 review report

Verdict: PASS
Summary: A setup-only change to one test. It now runs in a database of its own, so `internal/rate`'s setup, which empties `rate_ledger`
and `rate_ledger_account` in the shared one, cannot reach its rows. Every assertion is unchanged. Nothing that ships is touched.

Findings:
- [Note] internal/db/remove_songkick_migration_test.go:18: `alertMigrationUser` lives in `alert_migration_test.go` and is named for that
  file. Reusing it is what the brief asked for and avoids a second copy.
- [Note] internal/fallback/chain_test.go (the `rate_ledger` assertion near line 203): I confirm the tester's finding by reading. It charges
  the shared `rate_ledger` and then expects its row, so the same setup can empty it in between. Existing and out of scope here.

Checked by reading: the two songkick counts would fail if 0032 deleted nothing, the two ticketmaster counts if it deleted too much. The
dropped cleanup is not needed, because `testdb.Isolated` drops the database. I did not run the scripts again; the implementer's and
tester's reports both quote `== all checks passed`.

Invariants checked: CFI-12 holds (the new database is created beside `TEST_DATABASE_URL`'s and dropped after, as in the other Isolated tests).
For the orchestrator: `work/BLOCKED.md` still lists this flake as an open question under "from CF-B49"; mark that item resolved by CF-B51.
Consider adding the `internal/fallback/chain_test.go` exposure there.
