# CF-B47d test report

Status: FAIL
Checks: scripts/test.sh: not run (no change outside ios/)
        scripts/ios-test.sh (full, final): 245 tests, 1 failure (my new pollingSurvivesARemovalDuringAPoll), last line "== ios checks failed at: xcodebuild test"
        Also run: narrowed CitiesWireTests (same 1 failure); a control variant with the in-flight delay removed (1 test passed; restored after)

Done when:
- models decode both fixtures: proven by CitiesDecodingTests.decodesTheCitiesList, decodesTheCitiesFeed, aFeedWithoutCitiesHasNone
- `cities=all` / `city=` only with cities: proven by requestsCarryCitiesOnlyForAnAccountWithThem, aServerThatSaysNotAvailableSendsNothingExtra, aRefreshCarriesTheSameSelection, plus my aRefreshWithoutCitiesCarriesNothing
- picker resets to All on removal / 404: proven by removingTheChosenCityGoesBackToAll, removingTheLastCityDropsEveryParameter, aChosenCityThatAnswers404GoesBackToAllQuietly. But polling breaks on removal, see Failures
- poll redraws when one city's `computed_at` changes: proven by aPollRedrawsWhenOnlyOneCitysTimeChanges, theStampChangesWhenOnlyACitysTimeDoes. The app applies every poll anyway, so the stamp cannot hide an update
- add and delete refetch: proven by addingACityRefetchesTheFeed, removingACityRefetchesTheFeed, aCityAlreadyGoneCountsAsRemoved
- each error code's words: proven by eachRefusalHasItsWords, aRefusedAddShowsItsWordsAndChangesNothing. I checked them against other-cities.tsx and they match word for word. The privacy sentence matches privacy.tsx:75
- no `/me/cities` request for a Spotify account: proven by aSpotifyAccountMakesNoCitiesRequest, plus my aSpotifyAccountRestoresItsFeedAtOnceOffline
- nothing city-related survives sign-out: proven by nothingCityRelatedSurvivesSignOut, aFeedOnDiskIsShownOnlyToTheSelectionItAnswered, plus my aLate404AfterSignOutMakesNoCityRequest
- existing tests unchanged, full run passes: NOT MET. Existing tests are unchanged and all pass, but the full run fails on the bug below

Tests added (ios/ConcertFinderTests/CitiesTests.swift, extension at the end):
- aSpotifyAccountRestoresItsFeedAtOnceOffline: a disk feed shows before any network answer, offline, with no /me/cities request and the plain feed request
- anAccountWithoutCitiesRestoresBeforeTheCitiesRead: the restore does not wait on a slow cities read
- aFailedCitiesReadNeverShowsTheStoredAllFeed: a failed cities read with an All entry on disk shows nothing and sends the plain request
- aRefreshWithoutCitiesCarriesNothing; anAnswerForALeftChoiceIsNotStored (a stale answer for Home is not shown or filed on disk)
- aLate404AfterSignOutMakesNoCityRequest; pollingSurvivesARemovalDuringAPoll (fails)

Failures:
- pollingSurvivesARemovalDuringAPoll in CitiesTests.swift:566: expected a `cities=all` poll within one interval after the chosen city was removed, got no poll at all. Cause: FeedModel.pollOnce:715. When a poll is in flight while `citiesDidChange` (or `cityGone` from load or refresh) changes the selection, the stale-answer guard does `return false` without `stopPolling()`. The loop ends, but `pollTask` stays set, so `startPollingIfNeeded` refuses every later start, including the refetch's own. The feed reads `refreshing` and is never polled again until the user picks another city or signs out. Fix: call `stopPolling()` before that `return false`, or nil `pollTask` when the loop exits. The control run, the same test with no poll in flight, passes.

Beyond the brief:
- (minor) An account with cities gets no instant feed from disk at launch. The restore waits for GET /me/cities. When offline, or after that read fails, nothing is restored. The same happens whenever the last thing viewed was one city, because the selection is not persisted and the file holds one selection. The implementer reported this. It is safe (my tests show nothing from another selection ever shows), but the app is worse offline than before for these accounts.
- (minor) An old plain (home-only) entry on disk can be shown under "All" for one round trip after cities first appear. These are home shows only, never another city's.
- (nit) `pollOnce` went from private to internal only for a test. It is harmless, but it is a production change made for testing.
- (nit) LocationModel.clampRadius maps 0 to 1, but the site maps anything below the minimum to the default of 25. The Stepper cannot produce 0, so users never see it.

Notes: The StubURLProtocol changes do not change what existing tests prove. No existing route key contains a space, `sequences` is empty by default and set only in CitiesTests, headers merge over an empty map, and `Recorded.query` is only added. My failing test takes about 25s because the poll interval is fixed at 10s. Looks were not checked on a simulator.

## Round 2 (after fix round 1)

Status: FAIL
Checks: scripts/ios-test.sh (full, final): 251 tests, 249 passed, 2 failed (both mine, below), last line "== ios checks failed at: xcodebuild test"
        Also run: narrowed CitiesWireTests, 28 tests, the same 2 failures. scripts/test.sh not run (no change outside ios/)

Fix checked:
- No test changed. CitiesTests.swift was last written by me (19:02, round 1). SessionLifecycleTests.swift is unchanged since the implementation (18:52). pollingSurvivesARemovalDuringAPoll now passes unchanged.
- Review item 1 is done: `cityQuery` is back beside `radius`, and `newCityQuery` is in the CF-B47 block.
- Review item 2: the brief's Changes says to drop `lastStamp`/`stamp`. The implementer kept them and rewrote the comments instead, which the review allowed as an alternative. This is a minor deviation from the brief.

Tests added (CitiesTests.swift, a new extension at the end; the in-flight poll is delayed 3s and the action's own reads answer at once):
- pollingSurvivesARemovalWhoseRefetchAnswersFirst: FAILS
- pollingFollowsTwoChoicesMadeDuringOnePoll (home, then LA, during one poll; only LA is polled after): passes
- signOutDuringAPollStopsItAndTheNextSessionPolls (no read after reset, nothing applied, and a later start polls again): passes
- aPollThatAnswers404GoesToAllAndKeepsPolling: passes
- aRefreshDuringAPollKeepsPolling (same choice): passes
- aRefresh404DuringAPollGoesToAllAndKeepsPolling: FAILS

Failures:
- pollingSurvivesARemovalWhoseRefetchAnswersFirst (CitiesTests.swift:612) and aRefresh404DuringAPollGoesToAllAndKeepsPolling (:691): expected a `cities=all` poll in the interval after the stale poll lands, got none. `isRefreshing` is true and the selection is All, so the feed says it is refreshing but is never read again.
  Cause: the fix covers only one order. `citiesDidChange` and `cityGone` (from load or refresh) change the selection without `stopPolling()`. If the refetch answers before the in-flight poll, `startPollingIfNeeded` is a no-op because the old loop is still in `pollTask`. Then the old loop's stale answer returns false, and `pollLoopEnded(id)` clears `pollTask` with no loop running. Round 1's test passed only because there the refetch got the same slow route and answered after the poll.
  Fix (non-test code): stop the old loop whenever the selection changes, i.e. call `stopPolling()` in `applyCities` when the choice moves and in `cityGone`, as `select` already does. Another option: on a stale answer, start a fresh loop if `isRefreshing` instead of just ending.

Beyond the brief: same as round 1, none new.
Notes: Each new test takes about 25s because the 10s poll interval is fixed, so CitiesWireTests now takes about 185s. The "failed to connect 127.0.0.1:3000" lines in the log come from the host app and fail no test.

## Round 3 (after fix round 2)

Status: FAIL
Checks: scripts/ios-test.sh (full, final): 2 failures, both new tests of mine (below); its printed excerpt has no total. Last line "== ios checks failed at: xcodebuild test"
        Also run: narrowed CitiesWireTests: 36 tests, the same 2 failures, last line "== ios checks failed at: xcodebuild test". scripts/test.sh not run (no change outside ios/)

Fix checked:
- No test changed by the fix: CitiesTests.swift was last written at 19:13 (my round 2), SessionLifecycleTests.swift at 18:52; only FeedModel.swift (19:23) changed. Both round 2 failures (pollingSurvivesARemovalWhoseRefetchAnswersFirst, aRefresh404DuringAPollGoesToAllAndKeepsPolling) now pass unchanged, as do the other round 1 and 2 tests.
- `changeSelection` is used by `select`, `applyCities` and `cityGone`. `reset()` stops polling itself. A cancelled poll now ends quietly and its `pollLoopEnded(id)` clears only its own loop. The poll interval was not made injectable.

Tests added (CitiesTests.swift, a new extension at the end):
- aChoiceWhoseReadAnswersAfterTheOldPollIsPolled, anErrorFromTheOldPollIsIgnored (a 400 from the old poll), aCancelledLoadLeavesThePollRunning, signOutDuringAChangeOfChoiceLeavesNothing: all pass
- aRealErrorForTheCurrentChoiceIsShown (400 on the chosen city's read sets `error` and stops refreshing) and aPollFailureForTheCurrentChoiceIsNotHidden (503 keeps polling, 400 stops it): both pass, so the new "ignore cancelled or stale" catches do not hide a current failure
- addingTheFirstCityDuringAPollKeepsPolling: FAILS. removingTheLastCityWhileOnAllDuringAPollKeepsPolling: FAILS

Failures:
- addingTheFirstCityDuringAPollKeepsPolling (CitiesTests.swift:724) and removingTheLastCityWhileOnAllDuringAPollKeepsPolling (:744): expected a poll in the next interval (`cities=all`, or the plain request), got none. `isRefreshing` is true, so the feed says it is refreshing but is never read again.
  Cause: the request's selection is `requestSelection` (nil without cities, else `citySelection`), but `changeSelection` runs only when `citySelection` moves. Adding the first city, or removing the last one while on All, moves the request between plain and `cities=all` with `citySelection` staying `.all`. So `applyCities` does not stop the poll, the refetch's `startPollingIfNeeded` is a no-op behind the old loop, and the old poll then answers stale (`selection != requestSelection`), returns false and clears `pollTask` with no loop running. This is the round 2 bug in the one path the brief's "and any other" still left open.
  Fix (non-test code): in `applyCities`, stop polling whenever `requestSelection` changes, not only `citySelection` (e.g. compare `requestSelection` before and after, and call `stopPolling()` and clear when it moves). Another option: make `changeSelection` key on the request's selection.

Beyond the brief: same as round 1, none new.
Notes: Each poll test still takes about 25s (10s interval), so CitiesWireTests takes about 340s. The "failed to connect 127.0.0.1" lines come from the host app and fail no test.

## Round 4 (after fix round 3)

Status: PASS
Checks: scripts/ios-test.sh (full, final, with my new tests): 265 tests passed, last line "== ios checks passed". It took 508 s.
        scripts/ios-test.sh (full, before my tests): 262 tests passed, last line "== ios checks passed". It took 438 s.
        scripts/test.sh not run (no change outside ios/)

Fix checked:
- The implementer changed no city test: CitiesTests.swift was identical to the copy in the "CF-B47d blocked" stash before I added to it. Both round 3 failures (addingTheFirstCityDuringAPollKeepsPolling, removingTheLastCityWhileOnAllDuringAPollKeepsPolling) pass unchanged, as do all earlier tests. So every "Done when" item is now met; the tests for each are listed in round 1.
- By reading: `cities` and `citySelection` are written only in `applyCities`, `changeSelection` and `reset()`. The first two stop polling whenever `requestSelection` moves, `reset()` always does, and every caller then reads the feed again. A failed cities read changes nothing.

Tests added (CitiesTests.swift, a new extension at the end), all pass:
- aCitiesReadThatMovesTheRequestKeepsPolling: the feed's own cities read moves the request, with a poll in flight, plain to All and All to plain (list turned unavailable); then a chosen city's 404 on refresh followed by an unavailable list (city to All to plain, no poll in flight). Each time exactly one poll runs in the next interval, for the new request
- aPlainFeedOnDiskGoesOnceTheCitiesAreKnown and aFailedCitiesReadKeepsThePlainFeedOnDisk: the launch side effect, below

Launch side effect: safe, but not quite as the implementer describes it. The disk holds one entry, so when a plain feed was restored there is normally no All entry to restore instead. What happens is that the home-only feed shows until the cities load, then the screen is empty until the feed read answers. If that read fails, the user sees the "couldn't load" screen with "Try again", where the old home shows stayed before this round. It needs a plain entry on disk for an account with cities (a city added on the site, or an earlier failed cities read). It fits the brief's rule that a restored feed never shows the wrong selection, and it settles round 1's second "Beyond the brief" item.

Failures: none
Beyond the brief:
- (minor, by reading, not tested) A cities read already in flight when a city is added on the Location screen can answer with the old list and hide the new city from the feed until the feed next appears. Polling is not affected.
- Round 1's other minor items still stand, and `lastStamp`/`stamp` are still there (round 2).
Notes: The full run leaves about 90 s of the 600 s foreground limit. My tests add 44 s of the 70 s difference, nearly all in one test that waits on the real 10 s poll interval; the rest is build and UI-test variation. An injectable interval (allowed in fix round 2, not done) would win most of the polling tests' time back; do it before adding more of them. Looks were not checked on a simulator.

## Round 5 (after fix round 4)

Status: PASS
Checks: scripts/ios-test.sh (full, final, with my new tests): 324 tests passed, last line "== ios checks passed". It took 477 s of the 600 s limit.
        I did not make a separate full run before adding my tests; the implementer reports 319 passed. scripts/test.sh not run (no change outside ios/)

Could the new tests fail? Checked by running, on a scratch copy outside the repo (the repo's app code was not touched), the 12 tests of round 4 and my 5 below against altered `FeedModel`s:
- Old behaviour of both items (no cities read, no second read, no move to All, 404 in the caller's task, no session check): 10 of the 12 fail. The two that pass are right to: a Spotify tap and an offline tap are meant to behave as before.
- Second read, the "did the reload answer" condition and `cityGone`'s session check removed: 4 of the 12 fail, among them anOfflineTapKeepsTheFeedAndTheChoice and aSignOutDuringThe404sReadsSendsNothingMore.
- The three new `superseded()` checks removed: 3 of the 12 fail, plus my newer-tap test.

Done when (round 4 items):
- Item 1, the tapped alert: proven. Cold launch: aColdLaunchTapOpensAShowOnlyAllHolds; beside `start()`: ...BesideStartInEitherOrder, aReadDroppedByAMovedSelectionIsMadeAgain; Home and one city: aTapFromHomeOrOneCityMovesThePickerToAll; offline: anOfflineTapKeepsTheFeedAndTheChoice; no feed: aShowInNoFeedStillEndsInTheBanner; Spotify: aSpotifyTapAsksNothingAboutCities; newer tap and sign-out at each new await: the three "...EndsTheTap" tests plus my aNewerTapDuringTheSecondReadEndsTheFirst
- Item 2, the 404 under pull-to-refresh: proven by aCancelledPullStillEndsOnAllAfterA404, aSignOutDuringThe404sReadsSendsNothingMore. They cancel the caller themselves; that SwiftUI does so on a real pull was not checked
- By reading: `hasSpotify` is set before the session is restored, so a launching tap asks about the right account
- No new test waits on the 10 s poll: every feed answers `refreshing: false`
Done when (earlier items): still met. The tests listed in rounds 1 to 4 are all in the file and pass after the merge
Merge, by reading: no conflict markers; `Event` has `sales` and `cityIds`; the onboarding notice and the picker each have their own inset; the privacy text is the current one plus the brief's sentence. The stub's new "/path?query" routes are only used by the city tests

Tests added (CitiesTests.swift, a new extension at the end), all pass:
- aNewerTapDuringTheSecondReadEndsTheFirst (the implementer's stated gap); aHeldShowOpensBeforeTheCitiesAreRead. Both seen to fail on altered code
- aTapWhoseChosenCityIsGoneOpensTheShowFromAll (both items at once), aTapOnAnAccountWithoutCitiesReadsThePlainFeedOnce, aSignOutDuringThe404sLastReadLeavesNothing. These passed on every altered version I ran: they guard behaviour that was already right

Failures of the two items: none
Real bugs outside them: none found
Beyond the brief (all minor, by reading):
- If a tap's read of Home answers and the read of All then fails, the feed is left empty with an error until retried. The brief's "do not switch" rule covers only the first read failing
- The implementer's remaining edge is real: if the tap's cities read fails and `start()`'s succeeds only after the tap's feed read, the banner still shows
- The app's privacy sentence stops before the site's "; what your alerts have covered is kept as described below", as the brief quotes it. Worth a look when CF-B48 is updated
- The minor items of rounds 1 and 4 still stand
Notes: The last three full runs took 508 s (round 4), 503 s (implementer) and 477 s (this one), so 90 to 120 s is spare; nearly all of it is the older poll tests. Looks (picker and notice together) were not checked on a simulator.
