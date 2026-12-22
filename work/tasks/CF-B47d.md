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
- Fix round 4, the last (Peter allowed it 2026-12-22, for the two items below only). The stash is applied, uncommitted, on top of CF-B44d and
  CF-B48b. If this round does not pass, the task stays blocked, so check each path below by reading as well as by test.
  **First, three merge conflicts** (markers are in the files):
  - `Models.swift`, `Event`: keep both `sales` and `cityIds`.
  - `FeedView.swift`: keep both the onboarding notice and the city picker, whole, each with its own inset, both visible if both apply.
  - `SettingsView.swift`, "What we store": keep the current text, saves and alerts sentence included, and add after "...if you turned on push
    notifications.": "An account without Spotify may store up to three places (home and two more); removing one deletes the list of shows we
    found there." (The site's wording, `web/src/pages/privacy.tsx:76`.)
  Then read the files git merged by itself (`git diff`) for places where the newer code and this work meet.
  **Item 1, a tapped alert that opens "missing"** (`work/reports/CF-B47d-review.md`, Round 2, Blocker). In `FeedModel.openEvent`:
  - A held show is still pushed at once, before any request. Then, if `cities` is empty, `await loadCities()` before `load()`.
  - `start()` runs beside it. If `requestSelection` moved while `load()` was out, its answer was dropped: when the key is still absent, load
    once more for the current selection before believing the absence.
  - Key still absent, the reload succeeded, and the request's selection is Home or one city: `changeSelection(to: .all)`, `load()`, `push`,
    before Saved and the banner. If the reload failed (offline), do not switch: that would empty the feed on screen for nothing.
  - `superseded()` is checked after every new await, so a newer tap or sign-out never pushes, switches the picker or shows the banner.
  - An account without cities, and a Spotify account, behave as today (a Spotify account sends no `/me/cities`). Update the doc comment.
  **Item 2, the 404 during pull-to-refresh** (same review, Should fix). In `load()`'s 404 catch run `cityGone` in its own task and await it, so
  cancelling the caller does not cancel the follow-up reads. That task now also outlives a sign-out: `cityGone` must check the session after
  `loadCities()` and send nothing more if it ended.
  **Tests** (in `CitiesTests.swift`): cold launch, key only in the `cities=all` feed, opens with no banner; the same with `start()` running
  beside the tap, with the cities answer arriving before and after the tap's own; from Home and from one city with the app open, picker ends
  on All; offline from a chosen city keeps the feed and the choice; a newer tap and a sign-out during each new await; a Spotify tap makes no
  `/me/cities` request; a show in no feed still ends in the banner; the caller of `load()` cancelled during the 404's follow-up reads still
  ends on All with its shows; sign-out during those reads sends nothing more. **None may wait on the 10 s poll** (answer `refreshing: false`,
  wait on conditions): the full run was 508 s of a 600 s limit. Leave the existing tests and the poll interval alone. If the full run
  passes 600 s, report BLOCKED with the time; do not split or shorten it.
  Nothing else changes in this round. Do not run any git command that writes.
