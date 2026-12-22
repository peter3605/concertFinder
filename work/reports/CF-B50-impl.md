# CF-B50 implementation report

Status: DONE
Summary: `DisconnectSpotify` takes the person's row lock; after it commits, a profile-based show list, the stored profile and a rotated
credential are all skipped under that rule, and a digest composed before the disconnect is not sent.

Files changed:
- internal/db/concert_snapshots.go (changed): `lockUserPlaces` also reports connected; both writers take a required `usedProfile`
- internal/db/users.go (changed): disconnect locks first; `UpdateRefreshToken` returns (bool, error) and never writes a zeroed credential
- internal/db/affinity.go (changed): `SaveAffinityProfile` locks, returns (bool, error); internal/db/user_cities.go: signature
- internal/affinity/service.go, internal/auth/access.go (changed): return `ErrSpotifyDisconnected` when the write is refused
- internal/jobs/workers.go (changed): `targetsFor` reports profile use; log lines; digest re-reads the account before sending
- CLAUDE.md, docs/specs/cities.md (changed): the rule
- internal/db/disconnect_race_test.go, internal/jobs/disconnect_scan_test.go (new)

Done when:
- Reproduced: with the writer guard removed, `TestSnapshotWriteWaitsForAnUncommittedDisconnect/upsert`: `write = {ok:true err:<nil>}, want it skipped`, `a disconnected account has a show list`
- Race both orders: that test and `TestDisconnectWaitsForAnUncommittedFirstSnapshot` (both writers)
- Profile and credential, disconnect first: `TestProfileAndCredentialWritesWaitForAnUncommittedDisconnect`, `TestDisconnectDuringATokenRefresh`
- Disconnect mid-scan, incomplete too, rebuild is `tm:` only: `TestDisconnectMidScanLeavesNothingAndTheNextScanUsesPicks`, `TestDisconnectWhileTheProfileIsComputed`
- Picks-only scans still save: `TestSnapshotWriteAfterADisconnect`, `TestScanThatUsedNoProfileArtistSavesThroughADisconnect`, the rebuild above
- Connected and reconnected: `TestScanOfAConnectedAccountSavesAsBefore`, `TestSnapshotWriteAfterADisconnect`
- Quota wait: `TestQuotaWaitForADisconnectedAccountWritesNothing`
- Digest: the mid-scan test and `TestDisconnectBeforeTheDigestIsSent`; refresh job: `TestRefreshEndsQuietlyWhenDisconnectedMidCompute`
- Docs: CLAUDE.md, cities.md, comments on `DisconnectSpotify` and `lockUserPlaces`

Checks: scripts/test.sh: 1217 tests passed, 0 failed, 1 skipped (from .loop/go-test.json), last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: signature updates only (snapshot seed helpers, snapshot_guard_test, affinity_quota_test, workers_test, the `PersistScanResults` calls in internal/http); no assertion changed
Deviations from the brief: none (`PersistScanResults`, the test seam, also takes `usedProfile`)
Questions for the orchestrator: none. Noted, out of scope: an access token being refreshed while the disconnect lands, with no rotation,
is still cached after `Forget`, so a later scan can call Spotify with it for up to its lifetime (nothing is stored).
