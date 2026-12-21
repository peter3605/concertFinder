# CF-B47c: More than one city: site

Story: https://www.notion.so/438074d920fe81cab3e9ef95ff3a7fa3 (part 3 of 4)
Depends on: CF-B47b (done)
Checks: scripts/test.sh (the site has no test runner: typecheck and build)

## Goal
On the site, an account without Spotify can add two more cities, see them all in one feed, or one at a time.

## Context to read
- `docs/specs/cities.md`: "API", "Feed", "Clients". Fixtures for the shapes: `ios/ConcertFinderTests/Fixtures/cities-list.json`,
  `cities-feed.json`.
- `web/src/pages/concerts.tsx`, `web/src/hooks/use-concerts.ts`, `web/src/components/{location-bar,location-prompt,filter-bar}.tsx`,
  `web/src/pages/settings.tsx`, `web/src/pages/privacy.tsx`, `web/src/lib/` (API helpers).
- Copy rules in `work/PLAN.md` ("Copy").

## What to build
- Where the home location is changed (`location-bar`), "Other cities": the list with a remove button each, and "Add a city" (search
  plus radius, as home) while fewer than two. Errors in words: `too_many_cities`, the daily location limit (429, with when it lifts),
  not found, geocoder trouble. Nothing shown when `available` is false.
- Feed: with cities available and at least one city, ask with `cities=all` and show a choice "All", the home label (or "Home"),
  each city; choosing one asks with `city=`. Refresh sends the same parameter. The polling, refreshing and incomplete notices
  work per the top-level fields as today. Facet pills come from the response, as today.
- Accounts without cities, and Spotify accounts: requests and screens exactly as today.
- Privacy page: one plain sentence that an account may store up to three places (home and two more), and that removing one
  deletes what was found for it. Draft text, for Peter.

## Done when
- [ ] Typecheck and build pass (full `scripts/test.sh`).
- [ ] By reading: no request carries `cities` or `city` unless the account has cities; the choice resets to "All" when the chosen
  city is removed; adding or removing a city refetches the feed.
- [ ] Each error code above has its own words.

## After merge (Peter)
Orchestrator adds: read the privacy sentence; on a non-Spotify test account add two cities and check the feed.

## Tests this task may change or remove
None.

## Changes
- Fix round 1 (`work/reports/CF-B47c-review.md`, both Should fix items and the first Note, built as it describes):
  1. The poll redraws when any city's snapshot changes: stamp top-level `computed_at` plus each city's `id@computed_at`.
  2. A request carrying a city parameter that answers 404: no retries; the choice goes back to "All" and the cities list reloads.
     Refresh does the same.
  3. A Spotify account (the site already knows) does not request `/api/me/cities`.
