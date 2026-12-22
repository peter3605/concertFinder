# CF-B47b test report

Status: PASS
Checks: scripts/test.sh: "1032 tests passed, 0 failed, 1 skipped", last line "== all checks passed" (two full runs, both passed)
        scripts/ios-test.sh: "218 tests passed", last line "== ios checks passed"

Done when:
- No parameters, existing goldens and handler tests unchanged: every existing golden and test passes and no fixture but the new one changed (git status). Proven by TestFeedWithoutCityParametersIsHomeOnlyAndHasNoCityFields. The SnapshotCache path is proven by TestFeedCitiesSnapshotCacheKeepsSelectionsApart (new): the cached parameterless body equals the uncached body, on a miss and on a hit.
- cities=all (union, one event with both city_ids, facets, per-city stale and enqueue, top level; Spotify gets home only): proven by TestFeedAllCitiesUnionDedupsAndTagsCities, TestFeedCitiesJudgeStaleAndRetryAfterPerCity and TestSpotifyAccountGetsHomeOnlyForAllCities. New tests add TestFeedCitiesActsFromTwoCitiesFormOneEvent (two acts on one bill, found by different cities, make one event; venue and genre facets equal a click), TestSpotifyAccountCitiesNeverReadOrScanned (the city's snapshot is never read; the feed and refresh enqueue home only; city=<own id> is 404) and TestFeedCitiesTopLevelComputedAtAndHorizon.
- city= (home, a city, 404 for unknown or another user's): proven by TestFeedSingleCityHomeCityAndNotFound, for both the feed and refresh.
- Refresh 202 / 429 with the soonest lift and its reason: proven by TestRefreshAcrossCities.
- Artist refs per viewer across a union: proven by TestUnionKeepsEachViewersOwnArtistRefs and TestUnionSnapshotsKeepsFirstSeenKeysAndFirstRefs. With the cache, by the new cache test (two accounts with the same places never share an entry).
- The digest uses the shared union and its tests are unchanged: checked by reading workers.go. The order of steps is the same as before (decode errors return, OrderUnion, then ApplyArtistRefs), and the existing digest tests pass unmodified.
- A label with a control character is a 400: proven by TestCityLabelRulesAndValidation (NUL, newline, a geocoded name).
- Full runs: above.

Tests added:
- internal/http/cities_feed_verify_test.go: covers the SnapshotCache across every selection and two accounts, a two-act bill across cities with its facets, a Spotify account's city never being read or scanned, and the top-level computed_at and genre_horizon.
- ios/ConcertFinderTests/ModelDecodingTests.swift: aCitiesFeedDecodesWithTodaysModels. Today's ConcertsResponse decodes cities-feed.json (CFI-3).

Failures: none

Beyond the brief:
- Medium-low: the union cache is keyed only on the newest computed_at (concerts.go, loadUnion: `SnapshotCache.Get(userID, strings.Join(keys,"+"), newest, gen)`). If one city's snapshot is rewritten with a computed_at at or below another city's, the entry is not invalidated. This happens when a read lands between two cities' scans persisting, for example during the 10s refresh poll. cities=all then serves that city's old shows until some snapshot moves past the newest time. I confirmed it with a scratch test, since deleted: home rewritten at T-10m while B is at T-1m, and the cached union still showed home's old show. Suggested fix: key on every part's (locKey, computed_at).
- Low: selectCities ignores the ok from auth.FullUserFromContext. A request without the full user would get a zero db.User, and CitiesAvailable() is true for that user, so this fails open (a Spotify account's cities would be read). RequireUser always sets the full user today. Using u.SpotifyUserID, or checking ok, would close it.
- Low: refresh with several cities answers 500 when one city's enqueue fails and the rest are refused, where 429 with the refusal might be expected. The spec does not cover this case.
- Nit: UnionSnapshots now also removes repeated keys within a single snapshot on the parameterless path. That changes nothing unless a snapshot holds a key twice.

Notes: none

## Round 2 (after fix round 1)

Status: PASS
Checks: scripts/test.sh: "1036 tests passed, 0 failed, 1 skipped", last line "== all checks passed" (one full run)
        scripts/ios-test.sh: "218 tests passed", last line "== ios checks passed" (one full run)

Fix items:
- 1. Union cache key: read loadUnion. Two or more parts are keyed on every part's `locKey@computed_at` plus the generation; one part keeps the plain location key, so city=home, a one-snapshot cities=all and the parameterless feed share an entry only when they read the same single snapshot (same content). Proven by TestFeedCitiesCacheSeesRewriteBelowNewest (implementer's; my earlier probe as a kept test) and TestFeedCitiesCacheKeyFollowsEveryCity (new): home rewritten to exactly B's computed_at, then B rewritten below its old time; both would hit a stale entry under the old newest-only key. The same test checks a generation bump (status changed in a row) reaches the parameterless feed, city=<id> and cities=all, and that the parameterless feed, city=home, city=<id> and cities=all each give their own shows on a miss and a hit at every step.
- 2. selectCities fails closed: read the code (`haveFull && citiesAvailable(full)`). Proven by TestSelectCitiesWithoutFullUserIsHomeOnly (cities=all and city=home give home; a city id gives 404).
- 3. Golden: read cities-feed.json. Chicago has computed_at 01:14:22Z (8h before home), refreshing true, and both events still carry its id. Top-level computed_at is that older time and refreshing is true. aCitiesFeedDecodesWithTodaysModels unchanged and passes.
- 4. Geocoder name with a control character: 502 "geocode failed". Proven by the changed case in TestCityLabelRulesAndValidation and TestCityGeocodedControlNameStoresNothing (new: 502 and no city stored). A typed label with a control character stays 400 (same table).

Done when: all items as in round 1, still proven by the same tests, and every one passes in the full run above.

Tests added:
- internal/http/cities_feed_verify_test.go: TestFeedCitiesCacheKeyFollowsEveryCity, TestCityGeocodedControlNameStoresNothing (plus snapshotAt and cachedFeed helpers).

Failures: none
Beyond the brief: the round 1 Low (refresh 500 when one city's enqueue fails and the rest are refused) and the Nit stand, unchanged; the review left both as they are. Nothing new.
Notes: the implementer added its two fix-round tests to my verify file rather than its own; harmless.
