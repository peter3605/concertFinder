# CF-B43b test report

Status: PASS
Checks: scripts/test.sh, two full runs by me (before and after the probes): 922 passed, 0 failed, 1 skipped, last line "== all checks passed" both times
        scripts/ios-test.sh: not needed

Done when:
- Each status, mixed event, rescheduled_from, unknown status: checked by reading event-card.tsx, show-status.ts, concerts-list.tsx, discover.tsx
  (one card serves all three pages); typecheck and build pass. I also ran the label function in node in three time zones: "Rescheduled from
  Mar 4" in each, nothing for an unknown or missing status. The label is a word in a badge. The look is for after-merge.md.
- Canceled event has no ticket button: checked by reading event-card.tsx; the save control does not depend on status
- Crossing upserts: proven by TestUpsertConcertsCrossingBatchesDoNotDeadlock. It fails on the old locking, see below
- Move onto a replaced row, and one resolving to the old key: proven by TestMoveSavesResolvesItsTargetInsideTheTransaction. By reading, both
  halves fail on the old code (save left on "mid"; "a" replaced by "b"). That the lookup is inside the transaction: read
- Three leftovers gone: read; the build passes

Tests added: none; the server items were covered and the site has no runner
Failures: none in a full run
Question 1, TestScanCachedConcerts: neither CF-B43a nor this task writes cache rows to the shared database. All their cache writers use
testdb.Isolated; their tests on the shared database (db/show_status_test.go, show_status_rollout_test.go) write none. Older tests do:
- internal/fallback/chain_test.go (CF-B40, a85bf9f), both tests: `page:` rows. Run beside the scan test it failed 3 of 60, then 18 of 150
  (TestChainFindsASmallArtist...) and 1 of 150 (TestSearchFindsASmallArtist...): "want the one page: row, got 2"
- internal/jobs/seed_discover_db_test.go, TestSeedDiscoverRowIsVisibleToTheDiscoverPrefixScan (CF-B10, 323e892): a `tm:` row. 0 of 60, then
  2 of 250 and 1 in three more runs of 250: "want the two tm: rows ... got 3". It can also fail itself (line 72, in those three runs),
  probably because both tests use event ID "e1"
- internal/concerts/fallback_state_test.go, TestFallbackSummaryLoggedWhenNoArtistIsEligible (CF-B40): caches a `tm:` row by reading; no
  failure in 310 tries
Not established: which one hit the implementer. Their failure text is gone, and I never saw it in an unforced run (2 full runs, 5 of
`--go ./...`, 6 of db+fallback+concerts). chain_test.go is the likeliest: it failed most, and in the implementer's last log its package
ran at the same time as the scan test, while the seed test ran 12 seconds later.
Question 2, the deadlock test: yes, it would fail on the old locking. A temporary test (removed) ran the old order, listed keys locked and
written, then fallback-only, with the same batches: 59 errors in 60 rounds, the first in round 1, "deadlock detected (40P01)". The new
UpsertConcerts in the same probe: 0 in 60.
Beyond the brief:
- Low, for the orchestrator: an event with one canceled and one postponed act gets status "postponed" from the server (most alive wins), so
  the card shows only "Postponed" and nothing marks the canceled act. This is what the brief says ("on the event when the event has one"),
  but the spec puts a mixed event's label on the act. The app part (CF-B43c) will meet the same choice.
- Low, older: move the three tests above to testdb.Isolated, or the scan test itself, which alone would stop its failures. Suggest a small task.
Notes: my only failed runs were the forced side-by-side repeats above.

## Round 2 (fix round 1)

Status: PASS
Checks: scripts/test.sh, final full run by me (13:35:12): 922 passed, 0 failed, 1 skipped, last line "== all checks passed". The code had the
        same hash before and after, and no other scripts/test.sh was running at either point
        scripts/ios-test.sh: not needed
An earlier full run (13:34) does not count, though it ended "== all checks passed" with 391 tests: I was started at the same time as the
implementer, who was still editing and then started a full run. The two share .loop/go-test.json and the test database.

Changes:
- An act whose status differs from the event's shows its own label, one that matches shows none: checked by reading event-card.tsx. A canceled
  act on a postponed or normal night is marked, and an unknown status shows nothing. A single-act card shows one label. Not run in a browser.
- TestScanCachedConcerts uses testdb.Isolated, so other packages' rows cannot reach it; assertions unchanged (diff read). It passes in the
  full run. I did not repeat the forced side-by-side runs.
Done when: the first item is now met as the amended spec says; the others stand from round 1. The two new db tests passed again.
Tests added: none
Failures: none
Beyond the brief:
- Low: when acts share the status "rescheduled" but moved from different days, the server gives the event no day. The card then says only
  "Rescheduled" and no act shows its own day, because their status matches the event's. Same choice for the app in CF-B43c.
- Trivial: comments in CLAUDE.md, target_test.go, cross_viewer_test.go, picks_scan_test.go, seed_discover_db_test.go and testdb.go still say
  TestScanCachedConcerts counts rows in the shared database.
Notes: the implementer's fix-round section was written at 13:35:07, after I had read the diff; I read it after my final run. Start the tester after the implementer ends.
