# CF-B47d implementation report

Status: DONE
Summary: The app gets "Other cities" on the Location screen (list, remove, add by search with radius, the site's error words) and an All / home / city picker on the feed. Requests carry `cities=all` / `city=` only for an account that has cities. A Spotify account makes no `/me/cities` request.

Files changed:
- ios/ConcertFinder/Core/Models/Models.swift (changed): `City`, `CitiesResponse`, `FeedCity`, `CitySelection`; optional `ConcertsResponse.cities`, `Event.cityIds`; `ConcertsResponse.stamp` (as the site's poll stamp)
- ios/ConcertFinder/Core/Networking/APIClient.swift (changed): `cities()`, `addCity(query:radius:)`, `addCity(lat:lng:radius:label:)`, `deleteCity(id:)`; `concerts` and `refreshConcerts` take an optional selection; the add's plain-text 429 reads `Retry-After` from the header (only for the add)
- ios/ConcertFinder/Core/Storage/SnapshotCache.swift (changed): the disk feed is filed under its selection (`Entry.selection`, optional so old files decode) and restored only to the same one
- ios/ConcertFinder/Features/Feed/FeedModel.swift (changed): cities, selection, `loadCities`, `select`, `citiesDidChange`, 404 fallback to All (load, refresh and poll), stale-answer guards, sign-out reset; `pollOnce` is no longer private so a test can call it
- ios/ConcertFinder/Features/Feed/FeedView.swift (changed): city picker above every state
- ios/ConcertFinder/Features/Location/LocationView.swift (changed): "Other cities" section and model (list, add, remove, messages)
- ios/ConcertFinder/App/ConcertFinderApp.swift (changed): wires `hasSpotify` and the add/remove callback to the feed
- ios/ConcertFinder/Features/Settings/SettingsView.swift (changed): the site's privacy sentence, verbatim
- ios/ConcertFinderTests/CitiesTests.swift (new): the tests below
- ios/ConcertFinderTests/SessionLifecycleTests.swift (changed): test-only stub gained `query` on records, response headers, `"METHOD /path"` routes and one-shot `sequences`; no test body touched

Done when:
- models decode both fixtures: CitiesDecodingTests.decodesTheCitiesList, decodesTheCitiesFeed, aFeedWithoutCitiesHasNone
- requests carry `cities=all` / `city=` only with cities: requestsCarryCitiesOnlyForAnAccountWithThem, aServerThatSaysNotAvailableSendsNothingExtra, aRefreshCarriesTheSameSelection
- picker resets to All on removal / 404: removingTheChosenCityGoesBackToAll, removingTheLastCityDropsEveryParameter, aChosenCityThatAnswers404GoesBackToAllQuietly
- poll redraws when one city's `computed_at` changes: aPollRedrawsWhenOnlyOneCitysTimeChanges, theStampChangesWhenOnlyACitysTimeDoes
- add and delete refetch: addingACityRefetchesTheFeed, removingACityRefetchesTheFeed, aCityAlreadyGoneCountsAsRemoved
- each error code's words: eachRefusalHasItsWords, aRefusedAddShowsItsWordsAndChangesNothing
- no `/me/cities` request for a Spotify account: aSpotifyAccountMakesNoCitiesRequest
- nothing city-related survives sign-out: nothingCityRelatedSurvivesSignOut (including an answer in flight), aFeedOnDiskIsShownOnlyToTheSelectionItAnswered
- existing tests unchanged; full run passes: see Checks

Checks: scripts/test.sh: not run (no change outside ios/)
        scripts/ios-test.sh: 240 tests passed, last line "== ios checks passed". One earlier narrowed run failed on a compile error in my own tests (fixed); the narrowed run after it passed 23 tests.
Migrations: none
Golden files regenerated: none
Tests changed or removed: none (only the stub helper gained fields, listed above)
Deviations from the brief:
- The app's poll already applies every response, so there is no redraw to skip; the stamp is stored as `lastStamp` and the per-city states are what the test checks.
- Disk feed is keyed by selection (one file, one selection), so an account with cities has a restored feed only for the selection it last stored; this restore also waits for the cities read.
- The picker is a menu picker above the feed; looks were not checked on a simulator screen.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- Polling blocker: `startPollingIfNeeded` now gives each loop an id, and a loop that ends by itself (`pollOnce` returned false: stale answer after a selection change, 404 `cityGone`, any other false) calls `pollLoopEnded(id)`, which clears `pollTask` only if it is still that loop's. Checked the other exits: max polls, non-transient error, 404 and not-refreshing already call `stopPolling()`; cancellation goes through `stopPolling`/`suspendPolling`, which nil it. The stale-answer guard was the only path that left it set. A newer loop is never cleared by an older one.
- Review item 1: `cityQuery` is back beside `radius` (LocationView.swift); the extra city's field is `newCityQuery` in the CF-B47 block with a comment.
- Review item 2: kept `lastStamp`/`stamp` (tests read them, and tests stay unchanged); rewrote the comments in FeedModel.swift and Models.swift to say nothing compares them.
Files changed: ios/ConcertFinder/Features/Feed/FeedModel.swift, Features/Location/LocationView.swift, Core/Models/Models.swift.
Checks: scripts/ios-test.sh (full, final): 247 tests passed, last line "== ios checks passed". scripts/test.sh not needed.
Tests changed or removed: none; pollingSurvivesARemovalDuringAPoll now passes unchanged.

## Fix round 2

Status: DONE
Changed (ios/ConcertFinder/Features/Feed/FeedModel.swift only; no test touched):
- New `changeSelection(to:)`: sets the selection, calls `stopPolling()`, then clears the feed. `select`, `applyCities` and `cityGone` all go through it (the only other write to `citySelection` is `reset()`, which stops polling first and bumps the session generation). Whatever the order the refetch and the stale poll answer in, no old loop is left in `pollTask`.
- Paths traced: a stale poll that answers after the change ends with `pollLoopEnded(id)`, which clears only its own loop. A cancelled poll's error used to reach `stopPolling()` and kill the next loop; `pollOnce`'s catch now returns false without side effects when cancelled or stale. `load()`'s error catches skip a stale answer for the same reason (previously a stale failure set `error` and stopped the new poll). Suspend/resume: a cancelled in-flight poll no longer sets `isRefreshing` false, so resume restarts.
- Poll interval not made injectable (tests unchanged, so nothing would use it).
Checks: scripts/ios-test.sh (full, once): 253 tests passed, last line "== ios checks passed". scripts/test.sh not run (no change outside ios/).
Tests changed or removed: none. Deviations: none.

## Fix round 3

Status: DONE
Changed (ios/ConcertFinder/Features/Feed/FeedModel.swift only; no test touched):
- `applyCities` compares `requestSelection` before and after; when it moves (first city added, last removed while on All, chosen city gone, list turning unavailable) it stops polling and clears the feed, through the new `abandonSelection()`, which `changeSelection` (`select`, `cityGone`) also uses. Its unused return value is gone.
- Other ways `requestSelection` can change, checked: the cities list loading or turning unavailable both go through `applyCities`; a failed read changes nothing; `reset()` stops polling itself and bumps the session generation. No other write to `cities` or `citySelection`.
- Side effect: at launch, an account with cities now drops the plain disk entry once the cities load, so the entry filed under All can be restored instead.
Checks: scripts/ios-test.sh (full): 262 tests passed, last line "== ios checks passed". scripts/test.sh not run (no change outside ios/).
Tests changed or removed: none; addingTheFirstCityDuringAPollKeepsPolling and removingTheLastCityWhileOnAllDuringAPollKeepsPolling pass unchanged. Deviations: none.

## Fix round 4

Status: DONE
Conflicts resolved: `Event` keeps `sales` and `cityIds`; FeedView keeps the onboarding notice and the city picker, each with its own inset (picker applied second); "What we store" keeps the current text and adds the brief's sentence.
Changed:
- ios/ConcertFinder/Features/Feed/FeedModel.swift: `openEvent` reads the cities first when none are known, reads again if the selection moved under its read, and moves Home or one city to All when an answered read lacks the show; `load()` is now a wrapper over private `read()`, which says whether the answer was applied; the 404 runs `cityGone` in its own task; `cityGone` checks the session after the cities read. Doc comment updated.
- ios/ConcertFinderTests/CitiesTests.swift: 12 tests in a new extension, all on `refreshing: false` and conditions.
- ios/ConcertFinderTests/SessionLifecycleTests.swift: the stub also matches "/path?query" routes (additive).
Merged files read (`git diff`): App, Models, APIClient, SnapshotCache, FeedView, SettingsView, LocationView; nothing else needed changing.
Done when (round 4): cold launch aColdLaunchTapOpensAShowOnlyAllHolds; beside start aColdLaunchTapOpensBesideStartInEitherOrder, aReadDroppedByAMovedSelectionIsMadeAgain; Home/one city aTapFromHomeOrOneCityMovesThePickerToAll; offline anOfflineTapKeepsTheFeedAndTheChoice; newer tap and sign-out aNewerTapOrSignOutDuringTheCitiesReadEndsTheTap, ...DuringTheReadOfAllEndsTheTap, aSignOutDuringTheSecondReadEndsTheTap; Spotify aSpotifyTapAsksNothingAboutCities; no feed aShowInNoFeedStillEndsInTheBanner; 404 aCancelledPullStillEndsOnAllAfterA404, aSignOutDuringThe404sReadsSendsNothingMore. The first read of a tap is covered by the existing sign-out and two-taps tests; a newer tap during the second read was not tested on its own (same `superseded()` line as the sign-out).
Checks: scripts/ios-test.sh (full, final): 319 tests passed, last line "== ios checks passed", 503 s of the 600 s limit. scripts/test.sh not run (no change outside ios/).
Tests changed or removed: none. The new tests were not run against the old code; that each would fail there was judged by reading.
Deviations: none from the brief. Note: the site's sentence (privacy.tsx:76) goes on "; what your alerts have covered is kept as described below", which the brief's quote leaves out; the app has the brief's text.
Remaining edge: if the tap's own cities read fails and `start()`'s succeeds only after the tap's read has returned, the banner still shows (needs a failed request).
Not looked at on a simulator: the two top insets together.
