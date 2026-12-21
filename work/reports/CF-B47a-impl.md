# CF-B47a implementation report

Status: DONE
Summary: Extra cities for accounts without Spotify: migration 0035 `user_cities`, GET/POST/DELETE `/api/me/cities`, nightly
fanout over home plus cities, a digest that unions every usable city's snapshot, a per-(user, channel) send lock for email
(digest and instant notify) and push, and a janitor that keeps current cities' snapshots.

Files changed:
- migrations/0035_user_cities.{up,down}.sql (new): the table; down drops it
- internal/db/user_cities.go (new): AddUserCity (cap under advisory lock), List*, DeleteUserCity (also deletes the snapshot unless home or another city shares the key), `MaxExtraCities`
- internal/db/users.go (changed): `User.CitiesAvailable` (the one rule, `citiesAvailable` in http wraps it)
- internal/db/digest.go (changed): `WithSendLock` (tx-scoped advisory lock held across filter, send, record)
- internal/http/cities.go (new): handler; cmd/server/main.go (changed): mounted beside /me/location
- internal/jobs/workers.go (changed): fanout, digest (union, date order, missing snapshot skipped), instant notify and janitor
- internal/jobs/push.go (changed): push under the lock
- internal/http/golden_contract_test.go, ios/ConcertFinderTests/Fixtures/cities-list.json (changed, new): golden
- internal/http/cities_test.go, internal/jobs/cities_test.go (new): tests
- CLAUDE.md (changed): constraint paragraph; docs/conventions.md (changed): next migration 0036

Done when:
- Routes, statuses: TestCitiesAddListDeleteAndLabels, TestCityLabelRulesAndValidation, TestCitiesAreRefusedForASpotifyAccountButStillListed (connected and disconnected), TestAddingACityAtTheDailyLocationCapIs429, TestAnotherUsersCityIs404AndSurvives, TestTwoConcurrentAddsForTheLastPlaceGiveOneCreatedAndOneConflict
- Delete removes snapshot; account deletion removes cities: TestDeletingACityDeletesItsSnapshotAndTheAccountDeletesItsCities
- Fanout: TestFanoutScansHomeAndCitiesForAnAccountWithoutSpotify
- Digest: TestDigestUnionsCitiesOnceAndSkipsACityWithoutASnapshot, TestDigestIgnoresASpotifyAccountsCities
- Send lock: TestTwoInstantNotifyJobsForOneKeySendItOnce, TestTwoPushJobsForOneKeySendItOnce (both verified to fail with the lock disabled, then restored)
- Janitor: TestJanitorKeepsACurrentCitysOldSnapshotAndPrunesTheRest
- Existing goldens unchanged: only cities-list.json is new after `-update`
- Full run: below

Checks: scripts/test.sh: 1006 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed (a fixture file was added; no Swift change, per the brief's scope)
Migrations: 0035 user_cities: adds the table (cascade from users, index on user_id); down drops it
Golden files regenerated: cities-list.json (new)
Tests changed or removed: none
Deviations from the brief:
- A geocoder display name is cut to 60 characters (the label limit) to keep it bounded; the spec sets no limit for it.
- The send lock is a transaction-scoped advisory lock on its own pooled connection, held across the send (one extra connection per running send job).
- Order of checks in POST: 403, body validation (400), full (409, before geocoding and the visit), geocode (404/502), visit (429), insert (409 again under the lock).
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- internal/db/user_cities.go, user_locations.go: `AddUserCity` now takes the location key and daily cap and claims the visit inside its transaction, after the cap count and before the insert (shared `recordLocationVisit` over pool or tx). New `db.ErrLocationCap`. A refused add (full, or location cap) rolls back and spends nothing.
- internal/http/cities.go: the handler no longer calls `RecordLocationVisit`; it maps `ErrLocationCap` to the same 429 with Retry-After. The tester's race test is unchanged.
- cmd/server/main.go: startup warning when `DB_MAX_CONNS` is set below 10 (5 workers x 2 connections: each waiting send holds one for the lock, the holder needs another).
- CLAUDE.md: city cost line now counts genre picks (~15 per city, 5 genres x 3 pages).
Checks: scripts/test.sh last line "== all checks passed". scripts/ios-test.sh: not needed.
Migrations: none. Golden files: none. Tests changed: none. Deviations: none.
