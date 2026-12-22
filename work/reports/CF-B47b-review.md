# CF-B47b review report

Verdict: PASS
Summary: `cities=all` and `city=` on the feed and refresh read, judge and enqueue each city on its own snapshot, then
union through one `concerts.UnionSnapshots` that the digest now shares. Without parameters the path is unchanged: same
cache key, same computed_at, complete and retry_after rules. The CF-B47a carry-overs (GetUserCity, CityLocation,
control-character 400s, riverMaxWorkers) are done. Apart from the two items already going into the fix round, one
should-fix: the golden describes a state the server cannot produce.

Findings:
- [Should fix] internal/http/golden_contract_test.go:503: in `goldenCitiesFeed` the Chicago city has no `computed_at`,
  which means it has no snapshot. Both events still list Chicago in `city_ids`. `tagCityIDs` only tags cities with
  `hasSnap`, so the server can never send this, and CF-B47d will build the iOS client against this fixture. Fix: give the
  Chicago entry `ComputedAt: &older` (for example `computed.Add(-8 * time.Hour)`), keep `Refreshing: true` (a stale
  snapshot being rebuilt), and set the top-level `ComputedAt` to that older time, since the spec says top-level
  computed_at is the oldest snapshot read. Regenerate `ios/ConcertFinderTests/Fixtures/cities-feed.json` and leave
  `aCitiesFeedDecodesWithTodaysModels` as it is.
- [Note] internal/jobs/workers.go:847: the location-key dedupe is still in the digest and is not part of the shared union.
  The feed does not dedupe, so an extra city saved with home's exact coordinates and radius is read twice in
  `cities=all`. The result is harmless (keys dedupe, the stable sort is a no-op, and both ids appear in `city_ids`), but
  the two readers differ on this step. Leave it, or move the dedupe into the shared function when someone next works there.
- [Note] internal/http/cities.go:171: a geocoder name containing a control character answers "label must not contain
  control characters" to someone who typed only a query. The brief asks for a 400 here, but the message blames the
  user's input. Something like "that place's name could not be used" would read better. No action required.
- [Note] internal/http/concerts.go (loadUnion): the 200-entry SnapshotCache can now hold several entries per user: home,
  the union, and each `city=`. A union entry repeats rows cached under single-city entries. With invite-gated numbers and
  picks-only accounts (at most about 330 rows per city) this is well inside 320 MB. Re-check the cap if cities ever
  open to Spotify profiles.
- [Note] Refresh with one city's enqueue failing and every other city refused answers 500 rather than 429 (the tester's
  Low). This matches today's single-city behaviour, the request can be retried, and the spec is silent on it. Fine as is.

Already being fixed (not repeated): union cache key per part (locKey, computed_at); selectCities failing open without
the full user.

Invariants checked: CFI-1, CFI-2 (no Spotify-derived field added; refs stay per viewer), CFI-3 (`cities` and
`city_ids` are omitempty and only sent when a parameter is given; today's iOS models decode the new fixture), CFI-4
(each city's scan goes through the existing quota-charged worker; retry_after is respected per city on read and
refresh), CFI-5 (`GetUserCity` and `ListUserCities` are scoped by user_id; another user's id gives 404; the union only
takes this viewer's snapshots), CFI-6 (the geocoder warning logs no name), CFI-7 and CFI-8 (unchanged), CFI-10 (no
migration), CFI-11 (no new setting). All hold.
For the orchestrator: `docs/specs/cities.md` gained a line ("Also: top-level computed_at ...") seven seconds after the
implementation report was written, and the report's file list does not include it. If you did not add it, the
implementer edited a file your role owns. The content matches the choices the implementer reported, and I reviewed
against it as written.

## Round 2 (after fix round 1)

Verdict: PASS
Summary: All four fix items are in and match the brief's "## Changes". The union cache key now names every part's
`locKey@computed_at`, and a single part keeps the plain key, so the parameterless path is untouched. `selectCities`
fails closed. The golden describes a state the server can produce. A geocoder name with a control character is a 502.
Nothing else changed: `cities_test.go` only gains the three cases this task added, and no other fixture moved.

Earlier findings:
- Fixed: [Should fix] golden Chicago without `computed_at`. Chicago now has `computed_at` 8h older than home and keeps
  `refreshing: true`. The top-level `computed_at` is that older time, as the spec's "Also:" line says. The regenerated
  `cities-feed.json` agrees, and `aCitiesFeedDecodesWithTodaysModels` is unchanged.
- Fixed: union cache key per part (concerts.go loadUnion). TestFeedCitiesCacheSeesRewriteBelowNewest and
  TestFeedCitiesCacheKeyFollowsEveryCity cover a rewrite below the newest time, a rewrite equal to it, a falling newest
  time and a generation bump. Each would fail under the old newest-only key. SnapshotCache was already keyed by
  `computed_at`, so a changing union key leaves stale entries to LRU eviction exactly as single-city rebuilds always have.
- Fixed: `selectCities` without the full user is home only, and a city id gives 404 (TestSelectCitiesWithoutFullUserIsHomeOnly).
- Fixed: [Note] geocoder-name message. It is now 502 "geocode failed", and nothing is stored (TestCityGeocodedControlNameStoresNothing).
- Stand as Notes, no action: the digest-only location-key dedupe, the SnapshotCache footprint per user, and refresh
  answering 500 when one enqueue fails and the rest are refused.
- For the orchestrator (round 1): resolved. You wrote the spec's "Also:" line.

Findings:
- [Note] internal/http/concerts.go (loadUnion, cache comment): the first paragraph still says a union is keyed "at the
  newest computed_at: any of them being rebuilt moves that", and the next paragraph corrects it. Cut the first paragraph's
  last sentence when someone next touches this. No action needed for this task.

Invariants checked: CFI-1, CFI-2, CFI-3 (fields omitempty and only sent with a parameter; today's iOS models decode the
new fixture), CFI-4, CFI-5 (GetUserCity and ListUserCities scoped by user_id; a missing full user now fails closed),
CFI-6 (the geocoder warning logs no name), CFI-7, CFI-8, CFI-10 (no migration), CFI-11 (no new setting). All hold.
For the orchestrator: none.
