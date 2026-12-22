# CF-B49 review report

Verdict: PASS
Summary: both snapshot writers and `DeleteUserCity` lock the person's `users` row first, so a removed city's list cannot be written back.
The place check, the write and the lock share one transaction, and places are read in a later statement, so the check sees what the delete
committed. The change is small and matches the brief and `docs/specs/cities.md`. Reviewed by reading; I did not re-run the scripts.

Findings:
- [Should fix] internal/db/concert_snapshots.go:89: the `lockUserPlaces` comment says "whoever changes or relies on a person's places holds
  their users row until commit". That is not true: `AddUserCity` takes only an advisory lock, and `UpsertUserLocation` takes neither, so a
  home change is not ordered against a snapshot write. The next person could rely on an ordering that does not exist. Fix: say that only
  the snapshot writers and `DeleteUserCity` take it, and that adding a city or changing home does not. Comment only, no code change.
- [Note] internal/db/snapshot_guard_test.go, `TestDeleteWaitsForAnUncommittedSnapshotWrite`: it passes without the lock (the tester found
  this), because the existing snapshot row blocks the delete anyway. `TestDeleteWaitsForAnUncommittedFirstSnapshot` is the real proof.
- [Note] internal/db/snapshot_guard_verify_test.go, `TestDeleteWaitsForAnUncommittedFirstSnapshot`: it always spends 300 ms on a timer
  before waiting on the condition. The timer only gives a quicker failure; the result does not depend on it.
- [Note] internal/jobs/workers.go, `Work`: a removal after the snapshot commits but before the alert step can still leave baselines or queue
  one alert, as both reports say. No show list is left, and the show was found while the city was current.
- [Note] cmd/server/main.go:533: no test covers the `Fallback` wiring. By reading, it uses the same three settings as the feed's, the
  digest's and the nightly fanout's fallback, so their keys agree.

Checked and sound:
- Every scan enqueue (feed, refresh, login pre-warm, nightly fanout) uses the stored home, a stored city or the fallback. Coordinates are
  double precision in both tables and go through `LocationKey`, so a current place is not skipped through a formatting difference.
- `FOR NO KEY UPDATE` does not block inserts that refer to the person. `DisconnectSpotify` also takes the `users` row first. The guard uses
  one connection, and no network call is made under the lock.
- The race tests count blocked statements in an isolated database, so other packages cannot disturb them.
- Changes to existing tests are setup only. The seed helper fails if nothing was written, so no seed can silently become empty.

Invariants checked: CFI-3 (no API change), CFI-4, CFI-5, CFI-6, CFI-7, CFI-10 (no migration), CFI-11: all hold
For the orchestrator: the one Should fix is a comment and does not hold up the commit; correct it first if you can.
