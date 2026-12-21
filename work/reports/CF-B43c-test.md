# CF-B43c test report

Status: FAIL
Checks: scripts/ios-test.sh, one full run by me, with my tests added: 122 unit tests, 2 failed; UI tests 11 run, 7 skipped (they need a session or
        address), 0 failed. Last line "== ios checks failed at: xcodebuild test"
        One narrowed run before it (SessionLifecycleTests) failed on the same 2 tests. I made no full run without my tests.
        scripts/test.sh: not needed (no fixture changed)

Done when:
- Fixture decode, unknown status, none: proven by decodesEachShowStatusAndNone, anUnknownStatusDecodesAndShowsNothing
- Which label goes where: the rule is proven by labelsGoWhereTheyBelong; on the detail screen a moved save FAILS, see 1
- Venue day west and east: proven by theVenueDayDoesNotShiftWithTheTimeZone
- Canceled offers no tickets, no calendar: proven by aCanceledShowOnlySavedHoldsOpensWithItsLabelAndNoTickets (new, reads the drawn screen)
- Opening a notice push: NOT MET, see 2. The implementer's test compares two parsed payloads and opens nothing
- Old cached feed: proven by aCachedFeedFromThePreviousVersionStillLoads
- Full run passes: NOT MET. VoiceOver heading: checked by reading EventCard.swift only
Tests added (ios/ConcertFinderTests/SessionLifecycleTests.swift): 5. Three draw the real EventDetailView and read its text back (Vision): a normal
show (control), a canceled one, a moved save. Two open a notice: one for a loaded show (also drawn), one for a show that moved.
Failures:
1. aMovedSaveTheFeedAlsoHoldsOpensFromSavedWithItsLabel: expected "Rescheduled ...", got no label. The Saved card shows it; tapping it loses it.
   Cause: EventDetailView takes the feed's copy when both lists hold the show, and the server sends `rescheduled_from` on the saved list only.
   A feed loaded before a cancellation would hide a "Canceled" that Saved knows, by the same path (read, not run).
2. aNoticeTapOnAnAlreadyLoadedShowShowsItsNewStatus: expected "Canceled" and no calendar, got no label, "Tickets" and "Add to Calendar".
   Cause: FeedModel.openEvent opens the loaded copy without fetching. The key does not change with the status, so a feed loaded before
   the cancellation is stale exactly when a notice is tapped. An alert is not affected: its show is new, so it is fetched.
The questions I was given:
- Several shows in one push: the payload names the first show by date (read in show_notices.go), so the tap opens that show only, and nothing
  there leads to the others. As the spec says. Sensible, but Saved would show them all.
- Show moved, or not in the feed: no crash or blank screen. The feed opens with "Show not in your feed ... it may have passed, or your filters
  may be hiding it" (aNoticeTapOnAShowThatMovedSaysSo checks the flag; the banner is read).
- Saved show opened from Saved: labelled when only Saved holds it; not when the feed holds it too (1).
Beyond the brief (all read, not run):
- Medium: a notice is about a saved show, but openEvent never looks in Saved. A saved show outside the feed (another city, filters) gets the
  banner, not the show. The spec's "opens what an alert opens today" allows it; after-merge.md promises "opens that show with its label".
- Medium, older: the banner is only in the list, so with an empty feed the tap shows the ordinary empty screen and says nothing.
- Medium, older: MainTabView reacts only to changes of pendingEventKey, so a key set before the tabs appear (a tap that launches the app)
  looks lost. AppDelegate also drops it if `container` is not set yet. Worth a check on a phone.
Notes: none

## Round 2 (after fix round 1)

Status: FAIL
Checks: scripts/ios-test.sh, one full run: 133 unit tests, 6 failed (all new); UI tests 11 run, 7 skipped (need a session or address), 0 failed.
        Last line "== ios checks failed at: xcodebuild test". Before it, two narrowed runs of SessionLifecycleTests: the first did not
        build (my test crashed the compiler; reworded), the second failed on the same 6. No full run without my tests.
        scripts/test.sh: not needed (no fixture changed)

Round 1's two failures are fixed: aMovedSave... and aNoticeTapOnAnAlreadyLoaded... pass.
Fix-round outcomes:
- Opened from Saved shows the label Saved knows: NOT MET, see 1 and 3. Bookmark still reads and writes one list: checked by reading EventDetailView.swift
- A tap never shows a stale copy as current: NOT MET, see 2. A failed reload opens what is loaded: aNoticeTapWhoseReloadFails...
- Not in the feed but in Saved: aNoticeForASavedShowOutsideTheFeed...; banner on an empty feed: theMissingShowBannerShows...
- Tap that launches the app: the delegate half by aTapBeforeTheContainerExists..., the view half by aKeySetBeforeTheTabsAppear... (new, draws
  MainTabView with the key already set). That one has no server, so it proves the key is tried, not that a loaded show opens. I did not
  run it against the old code, so "lost today" is shown for the delegate half only (implementer's report).
Other "Done when" items: as in round 1; the full run is NOT MET.
Tests added (SessionLifecycleTests.swift): 7; four draw the detail screen, three cover the held key.
Failures:
1. The copies disagree. EventStores.labelled keeps the owner's status if it has one, else takes any copy's; it never asks which is newer.
   - aShowSavedKnowsIsCanceledDoesNotOpenWithTheFeedsOlderPostponed: opened from Saved (canceled), feed older (postponed). Expected
     "Canceled"; got "Postponed", "Tickets", "Add to Calendar".
   - aShowBackToNormalInSavedDoesNotOpenAsCanceled: Saved normal, feed older (canceled). Got "Canceled", "Event page".
2. aPushTapOnAShowBackToNormalDoesNotShowSavedsOldLabel: the tap reloads the feed, which says normal; Saved's older copy puts "Canceled"
   back. By reading, `pushed` does the same: a screen left open keeps a label its reloaded list has dropped.
   1 and 2 share a cause: a missing status is read as "unknown" when it can mean "normal". The most recently read copy has to win.
3. aMovedSaveKeepsItsOldDayWhenTheFeedSaysRescheduledToo: expected "Rescheduled from ...", got "Rescheduled". The feed's copy has a status,
   so the day only Saved holds is not taken. This is any show Ticketmaster itself marks rescheduled.
4. signingOutDropsAHeldPushKey: pendingEventKey survives onSignOut (which signing out and an expired session both run), so the next
   account to reach the tabs opens the first one's show, or is told it is missing. Cause: the teardown in AppContainer.start() skips it.
5. aTapInterruptedBySignOutLeavesNoBanner: openEvent carries on after it is canceled and sets missingDeepLinkEvent after reset() cleared
   it, so the next account sees the banner.
Opened once: yes. The key is cleared after the first try and the tabs coming back do not open it again (aKeySetBeforeTheTabsAppear...).
Beyond the brief: none
Notes: tests that build an AppContainer try a closed local port (mine) or 127.0.0.1:3000, the debug default (the implementer's banner test,
        and the app hosting the tests), so a dev server on 3000 would be called. CFI-12 is not broken: nothing third-party.

## Round 3 (after fix round 2, the last)

Status: PASS
Checks: scripts/ios-test.sh, one full run with my tests added: "148 tests passed", last line "== ios checks passed" (UI tests: 11 run, 7 skipped
        for want of a session or address, 0 failed). Before it, one narrowed run of SessionLifecycleTests: "55 tests passed". No failed runs this round.
        scripts/test.sh: not needed (no fixture, Go or site change)
"Done when": all met. The first five and the cached feed as in rounds 1 and 2; opening a notice push and the full run are now met.
Fix round 2, item by item:
- Status per act from the newest list, none means normal: my three round 2 label tests, now passing; the disk feed by theDiskFeedDoesNotOutrank... (new)
- Pushed copy only if no list holds it: aShowNoListHoldsKeepsThePushedLabel (a call to the rule, no screen)
- Event status worked out again: aCanceledActBesideALiveOne... (both tabs, drawn), everyActCanceled...; compared with eventStatus in events.go
- Moved day from Saved, under a newer status: theMovedDayComesFromSaved..., aMovedSaveKeepsItsOldDay...
- Read time: aBookmarkTapDoesNotChange..., theDiskFeed... (a failed read does not raise it, reset clears it); poll path read only
- Tester's five: all six tests pass, sign-out key and banner included
- Blocker 2, two taps: twoTapsInARow..., aFirstTapForAMissingShow..., and through the real tabs twoTapsThroughTheTabs... (new)
- Loaded show opens at once, then updates: aTapOnALoadedShowOpensBefore..., aNoticeTapOnAnAlreadyLoaded...; dropped by the reload: aReloadThatDrops...
- Interrupted Saved load: anInterruptedSavedLoadLeavesNoError. CLAUDE.md bullet, `labelled` comment, `BundleMarker`: read
- Saved card VoiceOver, one stop for name and label: checked by reading SavedView.swift only
- Launch tap opens the show itself: aTapThatLaunchesTheApp... (new; round 2 proved only that the key was tried). It uses the disk feed and a
  failing reload; a launch on a real phone stays in after-merge.md
Tests added (SessionLifecycleTests.swift): 3, named "new" above. Two draw MainTabView against a silent server on this machine. No existing test weakened.
Not run: I did not break the code to see tests fail; the implementer's report lists such runs. My three tests are new and were not run on older code.
Failures: none
Beyond the brief (all read, not run; none breaks the brief, the spec or an invariant):
- Low: a loaded show that has moved day is dropped by the reload under its old key. If Saved lacks the old key too, the open screen keeps the
  pushed copy and its old date, with no message. This is what the agreed rule says.
- Low: the second tap takes back the first by path depth. If, during the first tap's reload, someone goes back and opens another show, a
  second tap closes that show instead.
- Low: until that reload ends the held key stays set, so a repeat tap on the same show does nothing, even after going back.
- Low: on a cold launch the tap can run before the disk feed is read; it then waits for the network although the show is on disk.
- Low: the comment on FeedModel.openEvent still says the feed is read first even when it holds the key; the code now opens first.
Notes: none
