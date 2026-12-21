# CF-B43c implementation report

Status: DONE
Summary: Act and Event decode optional `status` and `rescheduled_from` into a `ShowStatus` enum (unknown values show nothing). One `ShowStatusBadge` is used on the feed card, the Saved card and the detail screen. A canceled event's detail screen says "Event page", has plain links and no Add to Calendar.

Files changed:
- ios/ConcertFinder/Core/Models/Models.swift (changed): fields, `ShowStatus`, label rules, venue-day formatting, canceled helpers
- ios/ConcertFinder/Features/Feed/EventCard.swift (changed): `ShowStatusBadge`; event label inside the combined VoiceOver heading; act label via `ActRow.statusLabel`
- ios/ConcertFinder/Features/EventDetail/EventDetailView.swift (changed): label, "Event page", plain links, calendar hidden when canceled
- ios/ConcertFinder/Features/Saved/SavedView.swift (changed): labels on the Saved card
- ios/ConcertFinderTests/ModelDecodingTests.swift (changed): new show-status tests

Done when:
- Fixture decode (each status, rescheduled_from, none): decodesEachShowStatusAndNone
- Unknown status: anUnknownStatusDecodesAndShowsNothing
- Label placement (normal, all canceled, one act on normal, one act on postponed, moved save): labelsGoWhereTheyBelong
- Venue day in west and east zones: theVenueDayDoesNotShiftWithTheTimeZone
- Canceled offers no tickets or calendar: aCanceledEventOffersNoTicketsAndNoCalendar (tests the model properties the view reads; the view itself is not rendered)
- Notice push: aNoticePushOpensTheSameLinkAsAnAlert (payload already carries `event_key`, so no app change; opening is covered by the existing aDeepLinkPushesTheEventItNames)
- Old cached feed: aCachedFeedFromThePreviousVersionStillLoads
- Full run: yes

Checks: scripts/ios-test.sh: "119 tests passed", last line "== ios checks passed". A narrowed run earlier also failed once to compile (my test block landed in the wrong type); fixed before the full run.
        scripts/test.sh: not needed (no fixture changed)
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: none
Questions for the orchestrator: none

## Fix round 1

Status: DONE
Changes (all in ios/ConcertFinder; tests in ios/ConcertFinderTests/SessionLifecycleTests.swift, tester's five kept):
- Moved save / label from the other copy: `EventStores.labelled` (EventStore.swift) fills only a missing status or `rescheduled_from`
  (event and act) from the pushed, Saved and feed copies; `EventDetailView.event` applies it. Flags and the write still use the one owner store.
- Push tap: `FeedModel.openEvent(withKey:saved:)` reloads the feed first, then opens what is loaded (a failed reload leaves the loaded copy).
  Not in the feed: reloads Saved and opens from there; only if neither has it, the banner. `FeedView.emptyState` now renders the banner.
- Cold launch: `AppDelegate` kept the tap in `earlyEventKey` if `container` was nil, it was dropped before; now delivered when the container is set.
  `MainTabView` uses `.task(id: pendingEventKey)` with new `AppContainer.openPendingEvent()` instead of `onChange`, which does not fire for a key set before
  the view appears (read from SwiftUI semantics; the view half has no test, since it needs the real container's API). The delegate half is shown lost by its test.
- Several shows in one push: no change (first by date, server side).

New tests: aNoticeForASavedShowOutsideTheFeedOpensItFromSaved, aNoticeTapWhoseReloadFailsOpensWhatIsLoaded, theMissingShowBannerShowsOnAnEmptyFeed
(draws FeedView), aTapBeforeTheContainerExistsIsDeliveredWhenItDoes. Tester's aMovedSave... and aNoticeTapOnAnAlreadyLoaded... now pass.
Fails without fix (reverted each, one run, 5 failures): aMovedSave..., aNoticeForASavedShow..., theMissingShowBanner..., aTapBeforeTheContainer....
aNoticeTapOnAnAlreadyLoaded... failed before the fix in the tester's run (I did not re-revert it). aNoticeTapWhoseReloadFails... passes without the fix too: it guards the reload against
dropping the loaded copy on failure.
Checks: narrowed SessionLifecycleTests runs: one compile failure (expression too complex, fixed), then 35 passed. Final full scripts/ios-test.sh: "128 tests passed", last line "== ios checks passed"
Tests changed or removed: none. Deviations: none. Questions: none

## Fix round 2

Status: DONE
Changes (ios/ConcertFinder unless noted):
- `EventStore.readAt` (protocol; `FeedModel`, `SavedModel`): the time the request was sent, set only on success by `load()` and `pollOnce()`, nil after `reset()`; the disk feed uses `min(cachedAt, now)`. A bookmark/bell tap never sets it.
- `EventStores.labelled(_:among:)` rewritten (`ListCopy`): act status from the newest list holding that act, nil = normal; `rescheduled_from` from Saved whatever its age, reading "rescheduled" only if the status is otherwise normal; event status and moved-from day worked out again from the acts of every list (server's `eventStatus`); flags, acts, links and the write stay with the owner; the pushed copy only if no list holds the event. `EventDetailView.event` builds the copies.
- `FeedModel.openEvent`: a loaded show opens at once, then reloads; if the reload drops it, Saved is read too, no banner. A generation counter (raised by `reset()` and each tap) is checked after every await. A second tap takes back the first tap's still-reloading push, so only the second stays.
- `SavedModel.load()` ignores `CancellationError`. `AppContainer` `onSignOut` clears `pendingEventKey` before the awaited deregister. Saved card: act name and label are one VoiceOver stop (`ActRow` already was). `BundleMarker` braces restored.
- CLAUDE.md "An optimistic control..." bullet: labels from several lists, `readAt`, a third list must supply it. `labelled` comment rewritten.
- Tests (SessionLifecycleTests.swift): StubURLProtocol.Route gained `delay`. New: aCanceledActBesideALiveOneKeepsTheTicketsFromEitherTab, everyActCanceledMakesTheEventCanceledAcrossTheLists, aBookmarkTapDoesNotChangeWhichCopyIsNewer, theMovedDayComesFromSavedEvenWhenTheFeedIsNewer, aShowNoListHoldsKeepsThePushedLabel, aTapOnALoadedShowOpensBeforeTheReloadLands, aReloadThatDropsTheShowReadsSavedAndShowsNoBanner, twoTapsInARowOpenOnlyTheSecond, aFirstTapForAMissingShowRaisesNoBannerUnderTheSecond, anInterruptedSavedLoadLeavesNoError. The tester's six now pass.
Fails without the fix (mutated, narrowed runs): sign-out key (2 tests), cancellation catch, generation check, open-at-once, take-back of the first push, `readAt` never set (tester's four label tests, bookmark, moved day, reload-drops), and the old "fill status from any copy" rule (the tester's three plus the canceled-beside-live test). aBookmarkTapDoesNotChangeWhichCopyIsNewer and aShowNoListHoldsKeepsThePushedLabel guard a rule rather than a fix: they pass by construction. Files restored from copies afterwards.
Neighbours looked for: the owner is always the feed when it holds the show, so "opened from Saved" with the night in the feed is the owner-is-feed path and the old bug was the donor rule, which the test covers; ActRow was already combined for VoiceOver; the poll and disk paths set `readAt` too.
Not done (not in this task): web/src/components/event-card.tsx `rescheduled_from` comparison (the review's note for the orchestrator), after-merge.md line about a push tap with the app closed. VoiceOver grouping has no test.
Checks: scripts/ios-test.sh, full: "145 tests passed", last line "== ios checks passed". Earlier narrowed SessionLifecycleTests runs: two compile failures (my test helper isolation), then 52 passed; mutated runs failed as listed above.
scripts/test.sh: not needed (no fixture changed). Tests changed or removed: none. Deviations: none. Questions: none
