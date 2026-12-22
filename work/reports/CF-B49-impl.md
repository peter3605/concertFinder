# CF-B49 implementation report

Status: DONE
Summary: both snapshot writers now lock the users row, read the person's places and write only for a current one; `DeleteUserCity` takes
the same lock first. A scan whose write is skipped ends quietly.

Files changed:
- internal/db/concert_snapshots.go, user_cities.go (changed): shared lock and places query; writers report whether they wrote
- internal/jobs/workers.go (changed): `Fallback` field, quiet end after a skipped write or quota mark; `PersistScanResults` takes the fallback
- cmd/server/main.go (changed): wires the fallback; CLAUDE.md (changed): "Extra cities" paragraph
- internal/db/snapshot_guard_test.go, internal/jobs/removed_city_test.go (new); `snapshot_seed*_test.go` in db, jobs, http (new): seed helper

Other writers of `user_concert_snapshots` in Go: only deletes (`DeleteUserCity`, `DisconnectSpotify`, janitor `PruneStaleSnapshots`, user
cascade). `DisconnectSpotify` updates the users row first, so its lock order matches.

Reproduced first, before any code change: `removed_city_test.go:44: a removed city's scan wrote its show list back`. Also, with the lock
removed, `TestSnapshotWriteWaitsForAnUncommittedDelete` fails (`1 statements blocked, want 2`).

Done when:
- Mid-scan removal: TestScanOfACityRemovedMidScanLeavesNothing (control TestScanOfAKeptCitySavesAndAlerts); incomplete: TestIncompleteScanOfARemovedCityIsNotRetried
- Queued scan: TestQueuedScanOfARemovedCityLeavesNothing
- Quota wait: TestScanDoesNotWaitOnSpotifyQuotaForARemovedPlace; current place: TestScanSnoozesOnSpotifyQuota
- Shared with home / another city: TestSharedSnapshotSurvivesARemoval
- Both race orders: TestSnapshotWriteWaitsForAnUncommittedDelete, TestDeleteWaitsForAnUncommittedSnapshotWrite
- Fallback: TestScanAtTheFallbackPlace; re-add and other people's places: TestSnapshotWrittenOnlyForACurrentPlace
- CLAUDE.md: updated

Checks: scripts/test.sh: 1193 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed (setup only, no assertion changed or removed):
- Seeds now call `upsertSnapshot` (fails if nothing is written): db disconnect, alert_migration; jobs alerts, canceled, cities,
  digest_order, on_sale, scan_quota; http cities_feed, cities_feed_verify, cities, cities_verify
- `PersistScanResults` calls pass the fallback: http cross_viewer, on_sale, show_name, show_status, snapshot_cache_*
- scan_quota: worker given `Fallback`; workers_test: `recordingStore` and `persistScan` signatures
- jobs on_sale (mover) and cities (janitor, deleted city): setup reordered so leftover rows are written while the place is still current
Deviations from the brief: none
Questions for the orchestrator: none. Note: the guard covers the snapshot. A removal landing after a successful write but before the alert
step can still leave that city's baselines and queue an alert; outside this brief. `main.go` wiring has no test.
