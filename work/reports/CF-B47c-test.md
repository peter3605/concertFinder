# CF-B47c test report

Status: PASS
Checks: scripts/test.sh: one full run, last line "== all checks passed" (typecheck, build, Go, deploy config)
        scripts/ios-test.sh: not needed (no iOS change)

Done when:
- Typecheck and build pass: proven by the full scripts/test.sh run above.
- No request carries `cities`/`city` unless the account has cities: checked by reading concerts.tsx. `cityParam` is '' unless `citiesInfo.available` and `cities.length > 0`. A failed GET /me/cities, a Spotify account (`available` false, from `CitiesAvailable() == SpotifyUserID == ""`) and an account with no cities all send the old feed and refresh URLs. buildQuery seeds URLSearchParams with '' in those cases, which adds nothing.
- Choice resets to "All" when the chosen city is removed: checked by reading. `onCitiesChanged` resets `selection`, and `effectiveSelection` also falls back to 'all' for any id no longer in the list.
- Adding or removing refetches: checked by reading. `onCitiesChanged` bumps `reloadVersion`, a dependency of the hook. Removing the last city also changes `cityParam` back to ''.
- Each error code has its own words: checked by reading other-cities.tsx `addErrorMessage`. 409 too_many_cities, 429 (time taken from Retry-After, which the server sets to the next UTC midnight), 404 not found, 502 geocoder. Each matches a status and body in internal/http/cities.go Post.
- The site has no test runner. Every item except the typecheck and build is proven by reading only. The look of the page goes to after-merge.

Other things asked:
- Parallel or serial: GET /me/cities and GET /me/location are two independent mount effects, so they are sent together. The feed waits for both, which means the larger of the two times, not their sum. No serial round trip is added. The implementer's report says "adds one round trip", which overstates it.
- Names match the server: `cities=all`, `city=<home|id>` (selectCities); POST /me/cities body `query`, `radius_miles`; DELETE /me/cities/{id}; response fields `available`, `max`, `cities[].{id,label,latitude,longitude,radius_miles}`; `city_ids` (concerts/types.go); refresh 429 `retry_after`/`reason`. All match. Refresh sends the same `cityParam` as the query string, which Refresh reads through selectCities.
- Poll and refresh: the hook's query includes `cityParam`, so polls and refetches keep the selection. Refreshing, complete and retry handling read the top-level fields, unchanged. The facet pills still come from `state.data.facets`.
- Picker for Spotify accounts: OtherCities returns null and `withCities` is false when `available` is false, even if cities are listed.
- Privacy: one sentence added to the location item: up to three places (home and two more), and removing one deletes what was found. This is a draft for Peter.

Tests added: none. The site has no runner, and the server routes were covered in CF-B47a and CF-B47b.

Failures: none

Beyond the brief:
- Low: Spotify accounts now send GET /me/cities on every page load, and the first feed read waits for it. `hasSpotify(auth.me)` could skip the request. The extra request is the only difference from today for those accounts.
- Low: the hook re-renders a poll only when `computed_at` changes or refreshing ends. With several cities, top-level `computed_at` is the oldest snapshot, so a city that finishes early may not show its shows until the others finish.
- Low: if GET /me/cities fails, an account that has cities silently gets a home-only feed and no cities card until reload.
- Low: a city removed in another tab while it is selected makes the feed answer 404, and the page shows the error box until reload.
Notes: none

## Round 2 (after fix round 1)

Status: PASS
Checks: scripts/test.sh: one full run, Go "1036 tests passed, 0 failed, 1 skipped", typecheck, build, deploy config; last line "== all checks passed". No failed runs. ios-test: not needed.

Fix items, checked by reading web/src against internal/http/concerts.go (the site has no test runner):
- Poll redraw: `stamp()` is top-level `computed_at` + each `cities[].id@computed_at`; used for the first load, the poll comparison and the stored stamp. Field names match `feedCityDTO` (`computed_at` omitempty, so an absent stamp reads ''). Without cities the suffix is empty and the comparison is the old one.
- 404 on a chosen city: `cityGone` fires only for status 404 on a `city=` read, first fetch or poll, with no error state and no retry; refresh does the same on 404. Both set the choice to "All" and call `loadCities()`.
- Spotify accounts: `spotify` is `hasSpotify` (non-empty `spotify_user_id`), the same test as the server's `citiesAvailable`, so these accounts mark cities known without GET /me/cities; the feed waits only while auth is loading.
- Deviation (404 handling only for `city=`): correct. On the server only `city=<uuid>` answers 404 (not this user's, malformed, or cities not available); `city=home` and `cities=all` never do. A 404 on `cities=all` cannot happen, and if it did it takes the bounded error path.

No loop, no endless poll:
- `cityGone` sets the selection to 'all' unconditionally, so the next request is `cities=all` (list still has cities) or plain (list empty, unavailable or failed); neither can call `cityGone` again. Only a user click can send `city=` again.
- `loadCities` runs once per 404 and is not in the hook's effect, so it cannot re-trigger itself; its result changes `cityParam` at most to one of the two safe values.
- The poll loop stays bounded: refreshing answers count against `MAX_REFRESH_POLLS` whether or not the stamp changed, errors against `MAX_CONSECUTIVE_ERRORS`, and the 404 branch sets `wantsPoll = false` and schedules nothing, so `resume` will not restart it.

Tests added: none (no runner for the site; server routes covered in CF-B47a/b).
Failures: none
Beyond the brief:
- Low: an account that connects Spotify while a city is chosen gets a 404 (`cityOK` false), then "All" and an unavailable list, so a plain feed. Correct, noted only because it relies on the same path.
- Earlier round's low findings: the poll lag and the 404 error box are fixed; the Spotify request is gone; a failed GET /me/cities still means a home-only feed until reload (safe direction).
Notes: none
