# CF-B50 test report

Status: PASS
Checks: scripts/test.sh: 1220 tests passed, 0 failed, 1 skipped, last line "== all checks passed" (1217 before my tests)
        scripts/ios-test.sh: not needed

Done when:
- Reproduced first: proven; with the writer guard off in a scratch copy, `TestSnapshotWriteWaitsForAnUncommittedDisconnect` fails:
  `write = {ok:true err:<nil>}, want it skipped`, `a disconnected account has a show list`
- Show list, both orders, by held locks: `TestSnapshotWriteWaitsForAnUncommittedDisconnect`, `TestDisconnectWaitsForAnUncommittedFirstSnapshot`
- Profile and credential, disconnect first: `TestProfileAndCredentialWritesWaitForAnUncommittedDisconnect`, `TestDisconnectDuringATokenRefresh`
- Through Work, also incomplete, then a `tm:`-only rebuild: `TestDisconnectMidScanLeavesNothingAndTheNextScanUsesPicks`
- Picks-only scans save: the rebuild above, `TestSnapshotWriteAfterADisconnect`, `TestScanThatUsedNoProfileArtistSavesThroughADisconnect`
- Connected, and signed in again: `TestScanOfAConnectedAccountSavesAsBefore`, `TestSnapshotWriteAfterADisconnect`
- Quota wait: `TestQuotaWaitForADisconnectedAccountWritesNothing`
- Digest: `TestDisconnectMidScan...` (nothing sent, then no ID, artist or reason line), `TestDisconnectBeforeTheDigestIsSent`
- Docs: checked by reading CLAUDE.md, docs/specs/cities.md and the comments on `DisconnectSpotify` and `lockUserPlaces`
- Full run: above

Would the tests fail? In a throwaway copy in the scratchpad (the repo's code was not touched) I broke one thing at a time and ran the
disconnect tests with the copy's `scripts/test.sh --go`. Each of these failed at least one: the writer guard, the profile guard, the
credential guard, the digest re-read, the quota wait's flag, `usedProfile` always true, `Compute` and `AccessTokenFor` ignoring a refusal,
and the disconnect taking no lock with the credential cleared last.

Tests added:
- internal/db/disconnect_race_verify_test.go: the disconnect waits for an uncommitted first profile save and removes it; one person's
  disconnect neither blocks nor removes another's writes (CFI-5)
- internal/jobs/disconnect_scan_verify_test.go: a genre-only account disconnected mid-scan keeps nothing and rebuilds with `tm:` IDs only

Failures: none

Beyond the brief:
- Low: with no rotation, an access token fetched while the disconnect lands is still cached (the implementer's note; confirmed by reading
  `AccessTokenFor`). Spotify can be called with it until it expires, but `Compute` cannot store the result.
- Low, by reading, not new: with no picks of either kind, a disconnect while the profile is computed makes `Work` return
  `ErrSpotifyDisconnected`, so river retries up to 3 attempts. Nothing is written.
Notes: removing only the `lockUserPlaces` call from `DisconnectSpotify` fails no race test, because its next statement, the UPDATE of the
same row, takes an equivalent lock. The tests do catch the credential being cleared last without the lock.
