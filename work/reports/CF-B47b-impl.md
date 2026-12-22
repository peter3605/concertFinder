# CF-B47b implementation report

Status: DONE
Summary: `cities=all` and `city=<home|id>` on GET /me/concerts and POST /me/concerts/refresh; each city is read, judged stale and enqueued on its own snapshot, then unioned. One shared `concerts.UnionSnapshots` serves feed and digest. `db.GetUserCity`, `jobs.CityLocation`, control-character 400s and a single `riverMaxWorkers` constant from the CF-B47a review.

Files changed:
- internal/http/concerts.go (changed): city selection, per-city read/stale/enqueue, union load (cached under a composite key), top-level summary, `cities` list, `city_ids`, multi-city refresh
- internal/concerts/union.go, union_test.go (new): `UnionSnapshots` (first-seen keys, first-wins refs) and `OrderUnion`, shared with the digest
- internal/concerts/types.go (changed): `Event.CityIDs` (`city_ids`, omitempty)
- internal/jobs/workers.go (changed): digest uses the shared union; `CityLocation` helper used at the 4 places that spelled it out
- internal/db/user_cities.go (changed): `GetUserCity` (user-scoped)
- internal/http/cities.go (changed): 400 for control characters in label and geocoder name; uses `CityLocation`
- cmd/server/main.go (changed): `riverMaxWorkers` used by the QueueConfig and the DB_MAX_CONNS warning
- internal/http/cities_feed_test.go (new), cities_test.go (changed: three table cases), golden_contract_test.go (changed: `cities-feed`)
- ios/ConcertFinderTests/Fixtures/cities-feed.json (new)

Done when:
- Without the parameters nothing changes: whole suite incl. every golden unchanged; TestFeedWithoutCityParametersIsHomeOnlyAndHasNoCityFields
- cities=all union, one event with both city_ids, facets = click, per-city stale/enqueue, top level: TestFeedAllCitiesUnionDedupsAndTagsCities, TestFeedCitiesJudgeStaleAndRetryAfterPerCity; Spotify gets home only: TestSpotifyAccountGetsHomeOnlyForAllCities
- city=: TestFeedSingleCityHomeCityAndNotFound (home, id, other user's, unknown, malformed: 404 on feed and refresh)
- Refresh 202 / 429 with soonest lift and reason: TestRefreshAcrossCities
- Artist refs per viewer across a union: TestUnionKeepsEachViewersOwnArtistRefs (and home's ref wins within one viewer)
- Digest uses the shared union, its tests unchanged: existing digest tests pass; TestUnionSnapshotsKeepsFirstSeenKeysAndFirstRefs
- Label with control character is 400: TestCityLabelRulesAndValidation (NUL, newline, geocoded name)
- Full runs below

Checks: scripts/test.sh: last line "== all checks passed"
        scripts/ios-test.sh: "217 tests passed", last line "== ios checks passed"
Migrations: none
Golden files regenerated: cities-feed.json only (new); no other fixture changed
Tests changed or removed: none removed; three cases added to TestCityLabelRulesAndValidation (and a NUL geocoder body in its fake)
Deviations from the brief: none. Choices where the spec is silent: top-level `computed_at` is the oldest snapshot read and `genre_horizon` the earliest (the feed is as complete as its weakest part); `retry_after` with parameters is the latest among incomplete cities, without them the home value as before; `city=<id>` for an account that may not use cities is 404; if both parameters are sent, `city` wins; an unrecognised `cities=` value is ignored; failure to list cities is a 500.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- 1. Union cache key (internal/http/concerts.go, loadUnion): with more than one part the key is each part's `locKey@computed_at`; one part keeps the plain location key (parameterless path unchanged). Test TestFeedCitiesCacheSeesRewriteBelowNewest (home rewritten below the newest city's time reaches cities=all); failed without the fix ("after rewrite" served HomeOld).
- 2. selectCities fails closed: no full user in context means no cities (home only; a city id is 404). Test TestSelectCitiesWithoutFullUserIsHomeOnly; panicked without the fix.
- 3. Golden cities-feed: Chicago has an older `computed_at` (8h before home), keeps `refreshing: true`; top level `computed_at` is that older time. Regenerated with -update; only ios/ConcertFinderTests/Fixtures/cities-feed.json changed. aCitiesFeedDecodesWithTodaysModels untouched and passes.
- 4. A geocoder name with control characters is now 502 "geocode failed" (internal/http/cities.go). Changed test: TestCityLabelRulesAndValidation case "control character in a geocoded name" 400 -> 502 (the brief changes that behaviour). A typed label with a control character stays 400.

Checks: scripts/test.sh: last line "== all checks passed" (one full run, passed; the count line scrolled off my tail)
        scripts/ios-test.sh: "218 tests passed", last line "== ios checks passed"
Docs/specs not edited.
