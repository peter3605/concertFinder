# CF-B46 implementation report

Status: DONE
Summary: A `ConcertFinderWidget` extension (small, medium, Lock Screen rectangular) shows the next saved show from
`next-shows.json` in the App Group container. The app writes the file after Saved loads, saves and unsaves, and
deletes it first on sign-out, expiry and account deletion. Selection, day count, timeline, Spotify rule, tap link and
the file model are in `ios/Shared/`, compiled by both targets.

Files changed:
- ios/Shared/NextShows.swift (new): file model, container store (no-op without a container), venue-day math, choice, 8-entry timeline dates, per-family display and Spotify rule, tap URL
- ios/ConcertFinderWidget/{ConcertFinderWidget.swift,Info.plist,ConcertFinderWidget.entitlements,Assets.xcassets} (new): the extension; assets hold a copy of SpotifyLogo
- ios/ConcertFinder/Core/Widget/WidgetShare.swift (new): builds and writes/deletes the file, asks WidgetKit to reload
- ios/ConcertFinder/Core/Models/Models.swift (changed): `Event.localDate` (optional, additive)
- ios/ConcertFinder/Features/Saved/SavedView.swift (changed): SavedModel publishes after load/save/unsave
- ios/ConcertFinder/Features/Feed/FeedModel.swift (changed): `onSavesChanged` after an accepted save/unsave
- ios/ConcertFinder/Core/Auth/AuthController.swift (changed): clears the file first in signOut and handleSessionExpiry; `accountDeleted()`
- ios/ConcertFinder/Features/Settings/SettingsView.swift (changed): deletion calls `accountDeleted()`
- ios/ConcertFinder/App/ConcertFinderApp.swift (changed): wiring, and widget tap URL sets `pendingEventKey`
- ios/project.yml (changed): widget target embedded in the app, Shared in both, version settings moved to project level (one pair for both targets)
- ios/ConcertFinder/Resources/{ConcertFinder.entitlements,PrivacyInfo.xcprivacy} (changed): App Group; manifest comment updated (no double hyphen)
- scripts/release/release.conf (changed): extension in BUNDLES, App Group required on both, log-privacy dirs
- ios/ConcertFinderTests/{WidgetTests,WidgetSyncTests}.swift (new): tests

Done when:
- Choosing the next show (past, today, tomorrow, canceled, postponed, empty, all past, far west/east devices): WidgetLogicTests choose*/aCanceled*/aPostponed*/emptyList*/deviceFarWestAndFarEast*
- Day count across DST and month end, 8-entry timeline: dayCountAcrossDaylightSavingAndMonthEnd, timelineIsNowPlusSevenLocalMidnights, timelineEntriesChooseDifferentlyAsDaysPass
- File written after save, unsave, Saved load; deleted on sign-out, expiry, account deletion; no token or artist ID; missing container no-op: WidgetSyncTests (theFileIsWrittenAfterASavedLoad, theFileFollowsASaveAndAnUnsave, signOut*, anExpired*, accountDeletion*, signOutRemovesARealFile) and WidgetLogicTests (theFileHoldsNoTokenArtistIDOrReason, aMissingContainerIsANoOp)
- Spotify rule per family, tap URL via pendingEventKey: spotifyRuleInEachFamily, aTapURLOpensTheShowThroughPendingEventKey
- ios-test builds the extension; check-release-ready passes; verify-entitlements --source sees the group on both bundles: the appex is built as an embedded dependency (PlugIns/ConcertFinderWidget.appex present); check-release-ready output lists the App Group present for "." and the appex
- Full ios-test: below

Checks: scripts/ios-test.sh: 190 tests passed, last line "== ios checks passed"
        scripts/release/check-release-ready.sh: last line "    The signed half is archive.sh, run by someone with the signing identity." (preceded by "==> Every check that needs no signing passed.")
        One narrowed run failed on two arithmetic mistakes in my own new tests (fixed); no other failed run.
Migrations: none
Golden files regenerated: none (no /api change; `local_date` was already sent)
Tests changed or removed: none
Deviations from the brief: none. Notes: the widget tap URL is `concertfinder://show?event_key=...` (no scheme registration needed for widgetURL).
  A save made in the feed re-reads the Saved list (one extra GET) to refresh the file. The privacy and terms pages are unchanged: the file stays on the device.
Questions for the orchestrator: none. After merge: register the App Group and the widget App ID; only a signed device build shows the widget with real data (unsigned simulator has no container).

## Fix round 1

Status: DONE
Built:
- Tinted rendering (review blocker): `ShowDisplay.make`, `showsArtistNames`, `showsAttribution` and `WidgetContent.make` take `fullColor` (default true); false gives a Spotify account the venue layout, no names, no mark, in every family. `NextShowView` passes `widgetRenderingMode == .fullColor`.
- One attribution component: `SpotifyAttribution` moved to `ios/Shared/SpotifyAttribution.swift` (both targets); widget's `SpotifyMark` deleted; CLAUDE.md attribution paragraph updated (shared file, per-target asset copy, widget tinted rule).
- Widget `AccentColor.colorset` copied into the widget's catalog.
- Stale answers (tester finding 1, review): `SavedModel` numbers each read; an answer is applied only if newer than the newest applied; `reset()` counts everything sent as applied, and a save in flight across `reset()` does not publish. `refreshQuietly()` (no spinner, no error) is what the feed's `onSavesChanged` calls; the block now sits below `onNeedsPicks`' comment with its own.
- `handle(url:)` returns for any `concertfinder://` URL the widget link does not accept (tester finding 2).
- 200 ms sleep replaced by a wait on the request being recorded; `local_date` decode assertion against the picks-feed golden.

Tests (WidgetVerifyTests.swift): anOlderSavedAnswerArrivingLastIsDropped, aQuietReReadThatFailsLeavesNoErrorOrSpinner, aSaveInFlightAtSignOutDoesNotRewriteTheFile, aTintedWidgetNeverShowsNamesOrTheMarkForASpotifyAccount, localDateDecodesFromTheGoldenFeed; the two tester tests now pass. I removed each fix in turn (stale guard, reset counting, quiet flag, save epoch, fullColor) and confirmed the matching new tests and the in-flight sign-out test failed; fixes restored. The malformed-URL test was not mutated, it failed before the fix and passes now. Did not extend `spotifyRuleInEachFamily` itself; the tinted case is its own test.
Checks: scripts/ios-test.sh: 199 passed, last line "== ios checks passed"
        scripts/release/check-release-ready.sh: last line "    The signed half is archive.sh, run by someone with the signing identity." (after "==> Every check that needs no signing passed.", exit 0)
Tests changed or removed: none removed.
Questions: none. For the orchestrator: the review's after-merge lines (register the App Group on both App IDs before the next signed archive; look at the medium widget tinted and dark on a device) go in docs/checklists/after-merge.md, which I may not edit.

## Fix round 2

Status: DONE
Built: one session gate on the widget writer (`WidgetSharing`: `isOpen`, `generation`, `open()`; `clear()` closes, bumps, deletes, synchronously). `WidgetShare` starts closed and `publish(events:spotify:generation:)` drops a stale generation or anything while closed. `AuthController` opens it in `finishSignIn` (before `state = .signedIn`) and in `restore()` on both signed-in branches (live `/me`, cached profile); `updateProfile` does not. `SavedModel.read` and `toggleSave` send nothing while closed, record the generation before sending, and apply answers, errors included, only under the same generation; `issued`/`applied` still order answers within one generation. `resets`, the save epoch and `applied = issued` in `reset()` are gone. Spinner: `latestLoud` plus a `defer` that turns it off on every exit of the newest ordinary load (fixes the endless "Nothing saved" spinner). A failed `toggleSave` after sign-out changes nothing. Neighbouring case fixed: `toggleSubscribe`'s catch had the same flaw (reverted flag and set error on the next account's model) and now checks the generation. CLAUDE.md: one constraint added beside the attribution paragraph.
Tests added (WidgetVerifyTests.swift): theWriterStartsClosedAndDropsStalePublishes, aClosedGateSendsNoSavedRequest, aFeedSaveAnsweredDuringSignOutReadsNothingAndKeepsTheListEmpty (no Saved request after reset, `saved.events` empty, `readAt` nil, no file), aFailedSaveAfterSignOutLeavesTheNextAccountsModelAlone, aLoadFailingAfterSignOutSetsNoError, restoreWithAStoredSessionOpensTheGate, restoreFromTheCachedProfileOpensTheGate, restoreWithoutASessionLeavesTheGateClosed, signingInOpensTheGateAndALateProfileAnswerDoesNot, signOutExpiryAndDeletionCloseTheGate.
Mutation checks (fix removed, narrowed run of SessionLifecycleTests, then restored): without the closed-gate guard and generation checks, aClosedGateSendsNoSavedRequest, aFailedSaveAfterSignOut..., aFeedSaveAnsweredDuringSignOut..., aLoadFailingAfterSignOut... and aSavedLoadInFlightAtSessionExpiry... failed; without the `open()` calls the three restore/sign-in tests failed; without the spinner `defer` and the toggleSave catch guard, the spinner tests (round 2 tester's three included, aSuccessfulEmptyLoad...) and aFailedSaveAfterSignOut... failed. Not mutated: theWriterStartsClosedAndDropsStalePublishes and signOutExpiryAndDeletionCloseTheGate (they assert `clear()`'s own behaviour directly); the `toggleSubscribe` guard has no test of its own.
Tests changed (setup only, assertions untouched; needed because the real gate starts closed and a Saved read now sends nothing until opened): `RecordingWidget` (fake) starts open and mirrors the writer's drops; `WidgetShare(...)` constructions in WidgetSyncTests, WidgetVerifyTests and WidgetTests call `open()` and pass `generation:`; four `SavedModel(api:)` sites in SessionLifecycleTests set `saved.widget = RecordingWidget()`; signOutRemovesARealFile reopens before its expiry half (otherwise the half is vacuous); aSaveInFlightAtSignOutDoesNotRewriteTheFile now calls `widget.clear()` before `saved.reset()`, which is the real sign-out order (it used `reset()` alone, which no longer closes anything). The tester's round 2 tests are unchanged.
Checks: scripts/ios-test.sh: first full run failed on LaunchUITests.testLoginScreenStatesThePrivacyPosition (a 60 s wait on the signed-out login screen; the xcodebuild log shows the runner restarting; 212 unit tests passed in that run; no widget code on that path). Second full run, no change in between: 214 tests passed, last line "== ios checks passed".
        scripts/release/check-release-ready.sh: exit 0, last line "    The signed half is archive.sh, run by someone with the signing identity." (after "==> Every check that needs no signing passed.").
Questions for the orchestrator: none. Flag: the UI test failure above was not reproduced; if it recurs it is a flake of the UI runner, not of this change as far as I can tell.
