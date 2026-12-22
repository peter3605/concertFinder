# CF-B47c implementation report

Status: DONE
Summary: The site lets an account without Spotify add and remove up to two other cities and choose All, Home or one city on the feed. Refresh sends the same parameter. The privacy page has the draft sentence.

Files changed:
- web/src/components/other-cities.tsx (new): "Other cities" card with list, Remove, "Add a city" (search + radius). Own words for too_many_cities (409), cities_not_available (403), the daily location limit (429, when it lifts from Retry-After), not found (404), geocoder trouble (502). Renders nothing unless available.
- web/src/pages/concerts.tsx (changed): fetches GET /api/me/cities, holds the feed until it answers, builds the city parameter, choice buttons, refresh parameter, reset to "All" and refetch on add/remove.
- web/src/hooks/use-concerts.ts (changed): optional `cityParam` option, put in the query and in the effect deps.
- web/src/lib/types.ts (changed): City, CitiesResponse, CitySelection, Event.city_ids.
- web/src/pages/privacy.tsx (changed): one sentence on up to three places and deletion on removal (draft, for Peter).

Done when:
- Typecheck and build pass: full scripts/test.sh
- By reading: cityParam is '' unless cities.available and at least one city exists, so other accounts send the old request; effectiveSelection falls back to 'all' when the chosen id is not in the list, and onCitiesChanged resets it and bumps reloadVersion (refetch) on add and remove.
- Each error code has its own words: addErrorMessage in other-cities.tsx.

Checks: scripts/test.sh: last line "== all checks passed" (one run, no failed runs)
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: The feed now waits for GET /me/cities (a failure counts as "no cities") so its first request already carries the right parameter. This adds one round trip before the first feed read for every account. "Other cities" is a separate card under the location bar, not inside it. The brief's "ask with `cities=all` when at least one city exists" means an account with no cities sends the old request, as the brief says.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- Poll redraw: `stamp()` in use-concerts.ts is top-level `computed_at` plus each city's `id@computed_at`; used for the poll comparison and the stored last stamp. `ConcertsResponse.cities` added to types.ts. Without cities the comparison is the old one.
- 404 on a chosen city: `fetchFeed` returns `status`; new `onCityGone` option fires on a 404 for a `city=<id>` read (first fetch or poll), with no error and no retry. concerts.tsx `cityGone()` sets the choice to "All" and reloads the list (`loadCities()`); refresh answering 404 for a `city=` request does the same.
- Spotify accounts no longer request `/api/me/cities`: the effect marks cities known at once when `spotify` is true (and waits while auth is loading).
Deviation: onCityGone fires only for `city=<id>`, not `cities=all`, so a 404 on "All" cannot loop reload -> 404.
Checks: scripts/test.sh: last line "== all checks passed" (one run, no failed runs). ios-test: not needed.
Tests changed or removed: none. Migrations/golden: none.
