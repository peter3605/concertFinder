# CF-B47d review report

Verdict: CHANGES
Summary: The app gets "Other cities" on the Location screen and an All / home / city picker on the feed. Requests carry `cities=all` / `city=` only when the account has cities, and Spotify accounts send exactly today's requests. The disk feed is filed by selection, sign-out drops everything, and the words and privacy sentence match the site word for word. The change is close. Verdict is CHANGES only because of the tester's known blocker (polling stops, FeedModel.swift:715), which this review does not repeat. Beyond that there are two small Should fix items.

Findings:
- [Should fix] ios/ConcertFinder/Features/Location/LocationView.swift:103 and :123: The home search field's `cityQuery` declaration was moved under the "// MARK: Other cities (CF-B47)" block. The extra city's field, `newCityQuery`, now sits where the home field used to be. It works (the view binds home to `cityQuery` and the extra city to `newCityQuery`), but anyone reading the model gets the two backwards. Fix: put `var cityQuery = ""` back at line 103, beside `radius`. Declare the extra city's query inside the CF-B47 block as `var newCityQuery = ""`, with a one-line comment ("the Other cities add field; `cityQuery` is the home one"). Names are unchanged, so no test changes.
- [Should fix] ios/ConcertFinder/Features/Feed/FeedModel.swift:111-114 (`cityStates`, `lastStamp`) and Models.swift `ConcertsResponse.stamp`: The comments say these are "for the poll comparison", but nothing compares them. `pollOnce` applies every response, as the implementer reported. The next person will look for a gate that isn't there. Fix: keep the fields, because the tests read them, but rewrite both comments to say what is true: "Recorded for tests and parity with the site's `stamp`; the app applies every poll, so nothing is skipped on it." Alternatively, drop `lastStamp` and `stamp` and keep the `cityStates` assertion in aPollRedrawsWhenOnlyOneCitysTimeChanges.
- [Note] FeedModel.swift:339 `clearForSelectionChange`: This clears events and facets but leaves `computedAt`, `complete` and `isShowingCachedData` from the previous selection on screen until the new read answers (one round trip). It is harmless, and `apply` overwrites them.
- [Note] FeedModel.swift:704: `pollOnce` went from private to internal only for a test. It is harmless.
- [Note] The tester did not edit app code. Every changed file under ios/ConcertFinder/ was last written before the implementation report (18:50-18:53 vs 18:57). After that only ios/ConcertFinderTests/CitiesTests.swift changed (19:02), and the tester's additions are a separate extension at its end. The unfixed line 715 matches the code the implementer described. The StubURLProtocol additions are additive, and CitiesTests resets `sequences` in its own `routes()` helper and in `defer`s.
- [Note] On the tester's "no instant disk feed at launch for accounts with cities": **not now**. The brief allowed "keyed by the selection", and the failure is safe: nothing is shown, never another city's shows. It affects only accounts without Spotify that have extra cities, and only when they launch offline or last looked at one city. Each fix has a cost. Persisting the last selection adds new on-device state that sign-out must clear. Restoring the "All" entry on a failed cities read reverses the tester's own aFailedCitiesReadNeverShowsTheStoredAllFeed. It fits better as a follow-up story than in this fix round.

Invariants checked: CFI-1, CFI-2 (labels come from the geocoder, the widget is untouched, `city_ids` exists only in the on-device cache, which sign-out clears), CFI-3 (no server change; the new fields are optional and an older build ignores them), CFI-5 (no admin surface; city ids go into the path through `pathSegment`), CFI-6 (nothing logged), CFI-11 (no new setting). All hold.
For the orchestrator: Give the fix round the tester's line 715 blocker and the two Should fix items. docs/checklists/after-merge.md lines 83-85 check the cities on the site only. The app's picker and Other cities section were never looked at on a simulator, so add a line for the 1.3.0 build ("on a test account without Spotify, the feed's City menu lists All, home and each city; Location shows Other cities").


## Round 2 (after fix rounds 1 to 3)

Verdict: CHANGES
Summary: The polling fix is right: by reading, I found no path left that strands polling. CHANGES is for one bug outside the polling path, which I missed in round 1: a tapped alert for a show in an extra city says the show is missing when the tap launches the app. Found by reading, not run.

Earlier findings: `cityQuery` is fixed. `lastStamp`/`stamp` stay with corrected comments; I offered that alternative, though the brief's round 1 text says to drop them. No further action.

Polling, checked: `cities` and `citySelection` are written only in `applyCities`, `changeSelection` and `reset()`. The first two call `abandonSelection()` whenever `requestSelection` moves; `reset()` stops polling itself. `pollLoopEnded(id)` cannot clear a newer loop, and a cancelled or stale poll error touches nothing.

Findings:
- [Blocker] ios/ConcertFinder/Features/Feed/FeedModel.swift:566 `openEvent` (real bug, cities accounts only): it was not updated for cities.
  - Cold launch: `MainTabView`'s `.task` runs `openEvent` beside `FeedView`'s `start()`. `openEvent` calls `load()` at once, while `cities` is still empty, so it sends the plain home-only request. `start()` reads the cities only after `/me/location`. An alert from an extra city's scan is not in the home feed, so the tap ends in the "missing" banner. If the cities land first, `load()` drops its answer as stale and even a home show can get the banner, which did not happen before this change.
  - App already open: the same banner when the picker is on Home or another city.
  - Fix, in `openEvent`, keeping the immediate `push` of a held show first and a `superseded()` check after every new await: (1) before `load()`, `if cities.isEmpty { await loadCities() }` (it sends nothing for a Spotify account). (2) If the key is still absent after `load()` and `requestSelection` is `.home` or `.city`, call `changeSelection(to: .all)`, `load()`, and try `push` again, all before Saved and the banner.
  - Tests: a fresh `FeedModel` (`hasSpotify` false, no `start()`) whose plain feed lacks the key and whose `cities=all` feed has it opens the show with no banner; the same from a chosen Home; a Spotify account's tap makes no `/me/cities` request.
- [Should fix] FeedModel.swift `load()`, the 404 catch: `cityGone` runs inside the caller's task. On pull-to-refresh it empties the list, which removes the scroll view being pulled. If SwiftUI then cancels that task (likely; not checked on a simulator), both follow-up reads are cancelled and the feed says "No concerts yet" with no error and no poll. `pollOnce` already avoids this with its own task. Fix: `await Task { await self.cityGone(selection) }.value`, which the caller's cancellation does not reach and which still finishes before `load()` returns, so the existing tests hold. Add a test that cancels the task calling `load()` while the follow-up read is in flight.
- [Note] FeedModel.swift `load()`: a stale failure falls through to `isLoading = false` while the new choice's read is still out, so the empty state can flash. Returning from that catch would avoid it.
- [Note] FeedModel.swift `load()` and `pollOnce`: after `await SnapshotCache.shared.store` neither checks the selection or session again before starting or stopping the poll. The window is one small file write.
- [Note] The tester's minor item (a cities read already in flight can hide a city just added until the feed next appears) is real and corrects itself.
- [Note] The launch side effect (the plain disk feed is dropped once the cities load) is safe: no other selection's shows are ever shown.

Invariants checked: CFI-1, CFI-2, CFI-3, CFI-5, CFI-6, CFI-11, CFI-12: all hold. No existing test was changed; SessionLifecycleTests.swift gained stub fields only.
For the orchestrator:
- Round 3 was the last one Peter allowed, and for polling only. The blocker needs his yes for one more round, or his decision to ship with it recorded as a known bug. The server already sends these alerts, so builds without cities show the same banner; holding this task back does not avoid it.
- docs/checklists/after-merge.md, "CF-B47": the first item still says the app part is blocked and its privacy text unchanged. Correct it if this ships, and add an app check: the City menu, Other cities on Location, and one tap on an extra city's alert with the app fully closed.

## Round 3 (after fix round 4)

Verdict: PASS
Summary: Both round 2 findings are fixed as the brief describes, and the merge with CF-B42c, CF-B44d and CF-B48b is clean. I found no real defect left. By reading; I ran no checks (the tester's full run: 324 tests, `== ios checks passed`).

Earlier findings:
- Blocker (`openEvent`): fixed. A held show is pushed first; the cities are read before the feed; a read dropped by a moved selection is made again; Home or one city moves to All only after a read that answered. `superseded()` follows every new await that can lead to a push, a switch or the banner. `hasSpotify` is wired before the session is restored, so a launching tap asks about the right account.
- Should fix (404 on pull-to-refresh): fixed. `cityGone` runs in its own task, and sends nothing after a sign-out, before its first read (`citySelection == gone`) or after it (`sessionGeneration`).

Merge, checked: `Event` holds `sales` and `cityIds`, both optional, so feeds stored by older builds decode. The alert bells (`linkBells`) patch whatever events are loaded, whichever city is chosen. A feed emptied by a change of city holds no acts, so `EventStores.labelled` takes nothing from it. The notice and the picker have separate insets.

Findings (none needs action in this task):
- [Note] FeedModel.swift `openEvent`: if the read of Home answers and the read of All then fails, the feed is left empty with an error and "Try again", and the picker on All. Needs the network to drop between two reads.
- [Note] FeedModel.swift `openEvent`: if the tap's cities read fails and `start()`'s succeeds only after the tap's feed read, the banner still shows. Needs a failed request; tapping the alert again or opening All finds the show.
- [Note] All is tried before Saved, as the brief orders, so tapping the widget for a saved show outside the chosen city also moves the picker to All. The show opens; only the picker's place is lost.
- [Note] SettingsView.swift, "What we store": the cities sentence follows the "Also the shows you save..." sentence, not directly "...push notifications." as the brief says. It reads well there; the implementer did not list it as a deviation.
- [Note] The round 2 notes (`isLoading` after a stale failure, no second check after the disk write, a cities read in flight during an add) still stand and are still minor.

Invariants checked: CFI-1, CFI-2, CFI-3, CFI-5, CFI-6, CFI-7 (nothing new is sent), CFI-11, CFI-12: all hold. No existing test was changed; the stub's "/path?query" routes only add.
For the orchestrator:
- docs/checklists/after-merge.md:112-113 still says the app shows the home city only. Correct it with CF-B48c, and add an app check on an account without Spotify: the City menu, with the onboarding notice showing if possible; Other cities on Location; a pull-to-refresh on a city just removed on the site; a tap on an extra city's alert with the app fully closed. None of these was looked at on a simulator.
- For CF-B48c: the app's privacy text does not say that notes of what an alert has covered outlive a removed city; the site's does (`web/src/pages/privacy.tsx:76`). Peter should see that difference when he reads the text.
