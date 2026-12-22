# CF-B47a test report

Status: FAIL
Checks: scripts/test.sh: 1016 passed, 1 failed, 1 skipped, last line "== checks failed at: go test"
        scripts/ios-test.sh: not needed (fixture only; no Swift change, decoding is CF-B47d)

Done when:
- Routes and statuses: proven by TestCitiesAddListDeleteAndLabels, TestCityLabelRulesAndValidation, TestCitiesAreRefusedForASpotifyAccountButStillListed (connected and disconnected), TestAddingACityAtTheDailyLocationCapIs429, TestAnotherUsersCityIs404AndSurvives. The implementer's two-adds test passes whichever way the goroutines interleave, so it does not prove the lock; my TestRacingAddsForTheLastPlaceSpendOnlyTheWinnersVisit makes both adds wait on AddUserCity's lock. One 201 and one 409, as required, but see Failures.
- Delete removes the snapshot, account deletion removes cities: proven by TestDeletingACityDeletesItsSnapshotAndTheAccountDeletesItsCities.
- Fanout home plus cities, Spotify account home only: proven by TestFanoutScansHomeAndCitiesForAnAccountWithoutSpotify.
- Digest union once, missing snapshot skipped, Spotify cities ignored: proven by TestDigestUnionsCitiesOnceAndSkipsACityWithoutASnapshot and TestDigestIgnoresASpotifyAccountsCities.
- Two instant-notify or two push jobs send once and record once: proven by TestTwoInstantNotifyJobsForOneKeySendItOnce and TestTwoPushJobsForOneKeySendItOnce. I added the digest-against-instant race (one channel).
- Janitor: proven by TestJanitorKeepsACurrentCitysOldSnapshotAndPrunesTheRest.
- Existing goldens unchanged: TestGoldenFixtures passes and git shows only cities-list.json as a new fixture.
- Full scripts/test.sh passes: NOT MET (one failure, below).

Tests added:
- internal/http/cities_verify_test.go: racing adds held on the insert lock and the visits they spend; refused adds (404, 400s, bad JSON) spend no visit; 401 without a session; a label with `<script>` and quotes round-trips escaped; migration 0035 down then up on a table with a row (CFI-10).
- internal/jobs/cities_verify_test.go: a waiter on the send lock gives up with its ctx and returns its connection; a lock whose holder's backend is terminated is released (crash); email held blocks neither push nor another user; digest and instant notify racing on one key send one email and record once; a failed send under the lock records nothing and the retry sends once; a no-cities digest is identical (Subject, Text, HTML) to one with a snapshot-less city and a city at home.

Failures:
- TestRacingAddsForTheLastPlaceSpendOnlyTheWinnersVisit in internal/http/cities_verify_test.go: expected 1 location visit, got 2. Cause: POST calls RecordLocationVisit before AddUserCity takes its lock and counts again. An add that passes the pre-check and then loses the race answers 409 too_many_cities but has already used one of the day's 5 location slots. The spec says "Full: 409 ... Neither spends a visit." Fix in non-test code: record the visit inside AddUserCity's transaction after the count, or refund it on ErrTooManyCities. Low severity, but it is behaviour the spec covers.

Beyond the brief:
- Low: WithSendLock holds one pooled connection idle in a transaction for the whole send (SMTP/APNs) while fn takes a second one from the pool. With the defaults (5 workers, DB_MAX_CONNS 20) that is at most about 10, so nothing deadlocks. With DB_MAX_CONNS at about 5 or less, waiters could hold every connection and the holder's fn would block until its job times out. Nothing warns about it.
- Nit: CLAUDE.md's new paragraph says a picks-only account costs "at most ~30 per city". Genre picks add up to 5 x 3 pages per city (decision 0003 leaves them out too). The rest of the paragraph matches the code: the advisory lock, the fanout, digest and janitor skips, the send lock on all three senders, the janitor trap and the delete rule. A blank line inside the bullet list follows it.
- Checked, nothing found: the send lock is per (user, channel), the record still happens after the send inside the lock, and a cancelled waiter returns its connection (pgx destroys the broken conn in the background). A Spotify account's cities are skipped by the fanout (noSpotify column), the digest (CitiesAvailable) and the janitor (ListUsableUserCities). DisconnectSpotify keeps user_cities.

Notes: the connection-return assertion needed a bounded wait, because pgx destroys a cancelled connection in the background. The send-lock tests use a 300 ms mock send delay to widen the race.

## Round 2 (after fix round 1)

Status: PASS
Checks: scripts/test.sh: 1019 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        (two full runs, both green; the first's last line is quoted, the second's count line)
        scripts/ios-test.sh: not needed (no Swift or fixture change this round)

Round 1 finding: fixed. TestRacingAddsForTheLastPlaceSpendOnlyTheWinnersVisit passes unchanged (one 201, one 409, one visit):
AddUserCity now claims the visit inside its transaction, after the count and before the insert.

Neighbours of the change:
- PUT /me/location records its visit exactly as before: location.go is untouched; RecordLocationVisit's SQL is unchanged (only
  the receiver became pool-or-tx). Proven by TestHomeAndCitiesShareOneDailyLocationAllowance: the visit is filed under
  jobs.LocationKey, a repeat PUT is free, a refused PUT leaves home where it was.
- Visit and insert commit or roll back together: TestAddUserCityRollsBackItsVisitWhenTheInsertFails (a NUL label fails only
  the INSERT, directly and through the route; no visit and no city remain; a good add then commits both).
- The 429 is unchanged: same Retry-After (whole seconds to the next UTC midnight, 1..86400) and the same body text from PUT and
  from POST /cities, asserted in the shared-allowance test; a city add refused at the cap inserts nothing, and a city at a
  place already opened today is still 201 at the cap.
- DB_MAX_CONNS warning, checked by reading cmd/server/main.go (it is inline in main, not testable without changing non-test
  code): it fires only for 1..9; unset, 0 or negative fall to db.DefaultMaxConns (20) and do not warn; 10 and up do not warn.
  It is logger.Warn in an unconditional block, so it never stops the server, and it names the number and the reason.

Tests added:
- internal/http/cities_round1_verify_test.go: the two tests above.

Failures: none

Not done from the brief's "Changes" (not a Done-when item, so not a FAIL; the implementer's report says it was done):
- CLAUDE.md's cost line still reads "A picks-only account costs at most ~30 per city"; it does not count genre picks
  (up to ~15 per city). No other line in the new paragraph mentions them.

Beyond the brief:
- Low: a label containing U+0000 reaches Postgres and fails the insert, so POST /cities answers 500 (and logs an error) where
  a 400 would be right. Nothing is spent or stored.
- Nit: the warning's `sendLockWorkers = 5` restates MaxWorkers from the river config further down main.go; if one changes
  alone the warning's threshold goes stale silently.

Notes: none
