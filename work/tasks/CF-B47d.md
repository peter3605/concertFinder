# CF-B47d: More than one city: iOS

Story: https://www.notion.so/438074d920fe81cab3e9ef95ff3a7fa3 (part 4 of 4)
Depends on: CF-B47b (done)
Checks: scripts/ios-test.sh

## Goal
In the app, an account without Spotify can add two more cities and see them all in one feed, or one at a time, as on the site.

## Context to read
- `docs/specs/cities.md` ("API", "Feed", "Clients"); fixtures `ios/ConcertFinderTests/Fixtures/cities-list.json`, `cities-feed.json`.
- The site's version, for behaviour to match: `web/src/components/other-cities.tsx`, `web/src/hooks/use-concerts.ts`,
  `web/src/pages/concerts.tsx`, and `work/reports/CF-B47c-review.md` (the 404 and poll-stamp rules).
- `ios/ConcertFinder/Core/Networking/APIClient.swift`, `Core/Models/Models.swift`, `Features/Location/LocationView.swift`,
  `Features/Feed/{FeedModel,FeedView}.swift`, the settings privacy text, and `CLAUDE.md` on `/api/me/*` being additive.
- The session gate and the disk feed snapshot (CF-B46, CF-B43): a new request or stored value must not outlive sign-out.

## What to build
- API: `cities()`, `addCity(query:radius:)` / `addCity(lat:lng:radius:label:)`, `deleteCity(id:)`; `concerts` and refresh take an
  optional city selection. Models decode the new fields as optional.
- Location screen: "Other cities", as on the site: list, remove, add by search with radius while fewer than two; the same error words.
  Hidden when `available` is false; a Spotify account makes no `/me/cities` request.
- Feed: with cities, a picker "All", home, each city; the requests, poll stamp and 404 fallback as on the site. Without cities,
  requests exactly as today. The disk feed snapshot is keyed by the selection, or stores only the default one, so a restored
  feed never shows the wrong city's shows; it is cleared on sign-out as today.
- Privacy text in the app: the same sentence as the site.

## Out of scope
The widget, the version number.

## Done when
- [ ] Tests: models decode both fixtures; requests carry `cities=all` / `city=` only with cities; the picker resets to All when the
  chosen city is removed or answers 404; the poll redraws when one city's `computed_at` changes; add and delete refetch; each
  error code's words; no `/me/cities` request for a Spotify account; nothing city-related survives sign-out.
- [ ] Existing tests unchanged; a full `scripts/ios-test.sh` passes.

## After merge (Peter)
Covered by the CF-B47 lines in `docs/checklists/after-merge.md` (the app ships with 1.3.0).

## Tests this task may change or remove
None.

## Changes
- Fix round 1 (`work/reports/CF-B47d-test.md`, `work/reports/CF-B47d-review.md`): the polling blocker (polling must restart after
  any selection change while a poll is in flight: clear `pollTask` whenever the loop exits); the review's two Should fix items
  (put `cityQuery` back; drop `lastStamp` and `stamp`, keeping the `cityStates` assertion). The tester's test must pass
  unchanged. The launch restore for accounts with cities stays as it is.
- Fix round 2, the last (`work/reports/CF-B47d-test.md` round 2): every change of selection (`select`, `applyCities`, `cityGone`, and
  any other) goes through one function that stops polling and then starts the new read, so no path can leave an old loop holding
  `pollTask`. The tester's six tests pass unchanged. You may make the poll interval injectable (default unchanged) so these tests
  stop waiting 10 s; they stay as written otherwise. Check every caller of `pollTask` and every exit of the loop again.
- Fix round 3, the last (Peter allowed it 2026-12-21, for the polling path only; `work/reports/CF-B47d-test.md`, Round 3). The work was
  stashed and is applied again, uncommitted, on top of CF-B48. In `FeedModel.applyCities`, stop polling and clear whenever the
  selection the *request* carries changes (`requestSelection` before and after), not only when `citySelection` moves. Then check
  every other way `requestSelection` can change without going through `changeSelection` (the cities list loading, failing or
  turning unavailable). `addingTheFirstCityDuringAPollKeepsPolling` and `removingTheLastCityWhileOnAllDuringAPollKeepsPolling` pass
  unchanged, and so does every other test. Nothing else changes in this round.
