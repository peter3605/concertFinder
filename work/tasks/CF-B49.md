# CF-B49: Stop a removed city's scan writing its show list back

Story: https://www.notion.so/43e074d920fe818fa439d903fad03cf6
Depends on: CF-B47a (done)
Checks: scripts/test.sh

## Goal
Once a person removes an extra city, no stored show list for it exists or comes back. The privacy text ("removing one deletes the list of
shows we found there") is untrue today when a scan of that city is running or queued. Found by reading; not reproduced.

## Context to read
- `docs/specs/cities.md`, "Scans and jobs", the bullet "A snapshot is written only for a current place": the contract.
- `internal/db/user_cities.go` (`DeleteUserCity`), `internal/db/concert_snapshots.go` (`UpsertConcertSnapshot`, `MarkSnapshotQuotaWait`).
- `internal/jobs/workers.go`: `ScanConcertsWorker.Work`, `waitForSpotifyQuota`, `PersistScanResults`/`persistScanResults`,
  `concertStore`/`poolStore`/`persistScan`, `LocationKey`, `FallbackLocation`; how `SendDigestWorker` is given its `Fallback` in `cmd/server/main.go`.
- `CLAUDE.md`: "Extra cities (CF-B47 ...)", "Partial scans must stay visible", "Quota exhaustion is a wait".

## What to build
- **The guard, inside both snapshot writers.** One transaction: lock the person's `users` row, then read their places in a later statement,
  then write only if the snapshot's key is current. A check before the transaction does not count: it races. Both functions report whether
  they wrote. No `users` row means not written, no error.
- **The lock** is `SELECT ... FROM users WHERE id = $1 FOR NO KEY UPDATE`: plain `FOR UPDATE` would also block every insert with a foreign
  key to `users`. `DeleteUserCity` takes the same lock as its first statement, so either it runs first and the write is skipped, or the
  write runs first and the delete removes it. One shared helper. Its shared-place rule stays exactly as it is.
- **Current** means: the key of any `user_cities` row, or of the `user_locations` row, or, only when there is no `user_locations` row, of the
  server's fallback location, which is where such a person is scanned and read. Keys are compared in Go through `jobs.LocationKey`, passed in
  as `DeleteUserCity` already does; never rebuilt in SQL. Share the "read this person's places" query with `DeleteUserCity`.
- **The fallback** reaches `ScanConcertsWorker` as a `Fallback FallbackLocation` field, wired in `main.go` like the others, and goes through
  `PersistScanResults`. Missing it empties the feed of everyone with no saved location, silently.
- **After a skipped write** the scan ends: one info log line (user ID, not the coordinates or key), no alerts, no baselines or known rows, no
  retry even if the scan was incomplete, and no snooze in the quota-wait case. Return nil. Quota is still released as today. The shared
  `concerts` rows may still be written: they belong to nobody.
- Look for any other writer of `user_concert_snapshots` in Go; name what you found in the report.
- Docs: extend `CLAUDE.md`'s "Extra cities" paragraph by two or three sentences: the lock, the fallback trap, what a skipped scan does.

## Out of scope
Skipping a queued scan before it searches; what happens to the old home's stored list when the home changes; disconnecting Spotify during a
scan; the janitor; any change to clients, routes or the privacy text; any migration.

## Done when
- [ ] Reproduced first: the removed-before-save test fails without the guard (say so in the report, with the failure line).
- [ ] A scan whose city is removed after it started and before it saves leaves no snapshot, enqueues no notification, writes no baseline.
- [ ] A queued scan for a removed city, run through `ScanConcertsWorker.Work`, leaves none and returns nil.
- [ ] The Spotify quota wait for a place that is no longer current writes no row and does not snooze; for a current place it does as today.
- [ ] A snapshot shared with home, and one shared with another city, survive a removal, and a later scan of that place still saves.
- [ ] The race, both orders, made certain by holding the lock in a test transaction, not by sleeping and hoping: with a delete uncommitted, the
  write waits and then writes nothing; with a write uncommitted, the delete waits and then removes it.
- [ ] Someone with no saved location still gets a snapshot at the fallback place; once they save a home, a scan of the fallback writes none.
- [ ] A removed city that is added again saves normally.
- [ ] One person's places never make another person's key current.
- [ ] `CLAUDE.md` updated.
- [ ] A full `scripts/test.sh` ends with `== all checks passed`.

## After merge (Peter)
None.

## Tests this task may change or remove
Setup only: tests that write a snapshot for a person who has no such place may first save that place (or pass the fallback), and calls and
the `recordingStore` fake follow changed signatures. No assertion is changed, weakened or removed. If one has to be, report BLOCKED.

## Invariants
CFI-4 (no extra calls; quota still released), CFI-5 (places read by `user_id`), CFI-7 (no alert for a place the person removed), CFI-10 (no
migration), CFI-11 (nothing new to set).
