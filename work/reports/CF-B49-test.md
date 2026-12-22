# CF-B49 test report

Status: PASS
Checks: scripts/test.sh: 1199 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

I also broke the code in a scratch copy, one change at a time (no guard, no lock at all, no lock in the delete, plain
`FOR UPDATE`, fallback wrong both ways, sharing ignored, scan or snooze carrying on after a skip). Each made at least one test fail.

Done when:
- Reproduced first: the "before any code change" run is the implementer's claim; with the guard disabled in my copy,
  TestScanOfACityRemovedMidScanLeavesNothing fails with the same message
- Removed mid-scan (no snapshot, notification or baseline): proven by TestScanOfACityRemovedMidScanLeavesNothing (control:
  TestScanOfAKeptCitySavesAndAlerts) and TestIncompleteScanOfARemovedCityIsNotRetried
- Queued scan through `Work`: proven by TestQueuedScanOfARemovedCityLeavesNothing
- Quota wait: proven by TestScanDoesNotWaitOnSpotifyQuotaForARemovedPlace; current place by TestScanSnoozesOnSpotifyQuota
- Shared snapshot, and a later scan of it: proven by TestSharedSnapshotSurvivesARemoval
- Race, delete first: proven by TestSnapshotWriteWaitsForAnUncommittedDelete
- Race, write first: proven by TestDeleteWaitsForAnUncommittedFirstSnapshot (added). The implementer's
  TestDeleteWaitsForAnUncommittedSnapshotWrite passes without the lock: it overwrites an existing row, which blocks the delete anyway
- Fallback, then a saved home: proven by TestScanAtTheFallbackPlace and TestSnapshotWrittenOnlyForACurrentPlace
- Added again; other people's places: proven by TestSnapshotWrittenOnlyForACurrentPlace
- `CLAUDE.md`: checked by reading; it covers the lock, the fallback trap and what a skipped scan does
- Full `scripts/test.sh`: the run above, made after my tests were added

Tests added:
- internal/db/snapshot_guard_verify_test.go: a delete waits for a city's first, uncommitted snapshot (both writers); a write does not
  block inserts that refer to the person; a stranger's delete leaves the owner's snapshot (CFI-5)
- internal/jobs/removed_city_verify_test.go: a skipped scan hands its unspent permits back to both ledgers (CFI-4)

Failures: none

Beyond the brief:
- Low: a removal after the snapshot is written but before the alert step can still leave that city's baselines or queue one alert (the
  implementer notes it too). No show list is left. By reading, not reproduced.
Notes: `main.go`'s `Fallback` wiring has no test; checked by reading, it uses the same three settings as the feed's fallback. Changes to
existing tests are setup only. The only Go code that writes snapshot rows is the two guarded functions.
