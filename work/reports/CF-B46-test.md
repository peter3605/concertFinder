# CF-B46 test report

Status: FAIL
Checks: scripts/test.sh: not needed (no Go, site or deploy-config change)
        scripts/ios-test.sh: 191 passed, 2 failed (both added by me, below), last line "== ios checks failed at: xcodebuild test"
        scripts/release/check-release-ready.sh: last line "    The signed half is archive.sh, run by someone with the signing identity." (after "==> Every check that needs no signing passed.")

Done when:
- Choosing the next show (past, today, tomorrow, canceled, postponed, empty, all past, far west/east): proven by WidgetLogicTests choosesTheFirstShowNotBeforeToday, todayAndTomorrow..., aCanceledShowIsSkipped, aPostponedShowSays..., emptyListAndAllPast..., deviceFarWestAndFarEast...; the writer side by theFileHoldsSavedShowsSoonestFirst... (canceled and past left out, postponed kept with its status).
- Day count across DST and month end, 8-entry timeline: proven by dayCountAcrossDaylightSavingAndMonthEnd, timelineIsNowPlusSevenLocalMidnights (crosses spring forward), timelineEntriesChooseDifferentlyAsDaysPass.
- File written after save/unsave/Saved load, deleted on sign-out/expiry/deletion, no token or artist ID, missing container a no-op: proven by WidgetSyncTests and theFileHoldsNoTokenArtistIDOrReason / aMissingContainerIsANoOp. NOT MET in one case: a Saved read in flight at sign-out writes the file back (below).
- Spotify rule per family, tap URL through pendingEventKey: proven by spotifyRuleInEachFamily, contentThroughTheFile..., aTapURLOpensTheShowThroughPendingEventKey; the app's wiring of the flag by my theContainerPublishesTheAccountsSpotifyFlag.
- ios-test builds the extension; check-release-ready passes; App Group on both bundles: checked. The built app and PlugIns/ConcertFinderWidget.appex both read 1.2.0 (4); check-release-ready reads "project.yml: version 1.2.0, build 4" and lists the group present on "." and the appex. release_kit.py set-build on a copy of project.yml rewrites the one project-level build (4 -> 5).
- A full scripts/ios-test.sh passes: NOT MET (my two tests fail).

Tests added:
- ios/ConcertFinderTests/WidgetVerifyTests.swift: in-flight Saved load at sign-out; container wires hasSpotify from the account; malformed widget URLs; tap keys with +, &, =, non-ASCII round-trip through handle(url:).

Failures:
- aSavedLoadInFlightAtSignOutDoesNotRewriteTheFile in WidgetVerifyTests.swift:42: expected no file after sign-out, got the previous account's show (evt-prev, "Turnstile", spotify: false). Likely cause: SavedModel.load() calls publishToWidget() after its await with no check that the session it started under still exists; signOut's clear() and saved.reset() run during the await. Breaks CFI-5 (and with spotify now false, a Spotify account's names appear unattributed in small/Lock Screen, CFI-6). Same path for an in-flight toggleSave and the feed's onSavesChanged re-read. Needs a non-test fix (e.g. a generation/session check before publishing, or cancelling the load on reset).
- aMalformedWidgetURLIsIgnored in WidgetVerifyTests.swift:67: "concertfinder://show?event_key=" set pendingEventKey to "" (expected nil). WidgetLink rejects it, then handle(url:) falls through to the generic event_key reader. See Beyond the brief.

Beyond the brief:
- Low: handle(url:) lets any concertfinder:// URL that WidgetLink rejects fall through to the generic reader, so an empty key or an unknown host with event_key sets pendingEventKey. The scheme is not registered in Info.plist, so only the widget can deliver one and it never builds an empty key; returning when url.scheme == WidgetLink.scheme would close it.
- Not testable here: the tap uses an unregistered custom scheme. WidgetKit delivers widgetURL to the containing app's onOpenURL without registration, so this should work; confirm on a device in the after-merge check.
- Account deletion when the server call fails: accountDeleted() is not called and the file stays, but the account and session still exist, so this matches the spec. A 401 there goes through handleSessionExpiry, which clears first.
Notes: the in-flight test uses a 0.8s stubbed delay and a 200ms sleep, the same pattern the suite already uses for in-flight feed requests.

## Round 2

Status: FAIL
Checks: scripts/ios-test.sh (full): 202 tests in 15 suites, 198 passed, 4 failed (all added this round, below), last line "== ios checks failed at: xcodebuild test". Two narrowed runs before it failed the same way.
        scripts/release/check-release-ready.sh: run twice, last line "    The signed half is archive.sh, run by someone with the signing identity." (after "==> Every check that needs no signing passed."); App Group present on "." and PlugIns/ConcertFinderWidget.appex.

Round 1 findings: fixed. aSavedLoadInFlightAtSignOutDoesNotRewriteTheFile and aMalformedWidgetURLIsIgnored pass, assertions unchanged; the 200 ms sleep is now a wait on the recorded request. Review items: fullColor reaches NextShowView and ShowDisplay (aTintedWidgetNeverShowsNames...), SpotifyMark gone and SpotifyAttribution shared from ios/Shared, widget AccentColor.colorset present, local_date golden assertion present, CLAUDE.md updated.

Done when: as round 1, except "file written after save, unsave and Saved load, deleted on sign-out" and "a full ios-test passes", both NOT MET (below).

Tests added (ios/ConcertFinderTests/WidgetVerifyTests.swift):
- aFeedSaveAnsweredDuringSignOutDoesNotRewriteTheFile: feed unsave answered while the sign-out handler awaits deregistration (the container's order, slow stub).
- aQuietReReadAnsweringFirstLeavesNoSpinnerBehind, aLoadAnsweringBeforeAnOlderQuietReReadWins: quiet re-read racing a load, both orders.
- aSavedLoadInFlightAtSessionExpiryDoesNotRewriteTheFile: passes.
- aSuccessfulEmptyLoadTurnsTheSpinnerOff.

Failures:
- aSuccessfulEmptyLoadTurnsTheSpinnerOff (and the two race tests, same cause): expected isLoading false after a successful load, got true. Cause: SavedModel.read sets applied = seq on success, then the last line `if !quiet && seq > applied { isLoading = false }` never fires, and the success path has no isLoading = false of its own. Every successful load leaves the spinner flag on; SavedView shows the spinner while isLoading && events.isEmpty, so an account with no saves (or whose last save was just removed) gets an endless spinner instead of "Nothing saved". A regression of existing behaviour, not only a race.
- aFeedSaveAnsweredDuringSignOutDoesNotRewriteTheFile: expected no file after sign-out, got the previous account's show (evt-prev, spotify: false). Cause: signOut clears the file, onSignOut resets the models, then awaits push.deregister() with the token still valid. A feed save answered in that window calls onSavesChanged, whose refreshQuietly() is a new read numbered after the reset, so the guard accepts it and publishes. FeedModel.toggleSave has no reset epoch and refreshQuietly no "signed in" check. Breaks CFI-5 and the spec ("written only by the account it describes"); with spotify now false a Spotify account's names would show unattributed (CFI-6). Fix ideas: drop onSavesChanged after FeedModel.reset(), or have SavedModel refuse to read between reset() and the next sign-in, or clear the file again at the end of signOut and the expiry task.

Beyond the brief:
- Low: handleSessionExpiry clears the file synchronously but resets SavedModel in a later Task; a Saved answer already queued on the main actor in that one turn would publish. Not reproducible deterministically; the delayed case passes.
- Low: a feed save answered after a deliberate sign-out sends the quiet re-read with no token; the 401 runs handleSessionExpiry and shows "session expired" on the login screen.
- Low: SavedModel.toggleSave failing after reset() sets error on the next account's Saved tab (pre-existing).
Notes: the in-flight tests use stub delays (0.3 s save, 1.5 s deregister, 0.8 s reads) and wait on recorded requests, not sleeps.

## Round 3

Status: PASS
Checks: scripts/ios-test.sh (full, one run): 217 tests passed, last line "== ios checks passed". One narrowed run of SessionLifecycleTests before it: 91 passed, "== ios partial run passed (not a full pass)". No failed run.
        scripts/release/check-release-ready.sh: exit 0, last line "    The signed half is archive.sh, run by someone with the signing identity." (after "==> Every check that needs no signing passed."); version 1.2.0 build 4; App Group present on "." and PlugIns/ConcertFinderWidget.appex.
LaunchUITests.testLoginScreenStatesThePrivacyPosition: not seen failing; passed in 5.2 s in my full run.

Session gate, rule by rule (docs/specs/widget.md, read against WidgetShare.swift, AuthController.swift, SavedView.swift):
- Starts closed: `isOpen = false`; theWriterStartsClosedAndDropsStalePublishes, aClosedGateSendsNoSavedRequest.
- Opened by finishSignIn (before `state = .signedIn`) and both restore() branches, nothing else: the only `open()` calls are those three (grep); restoreWithAStoredSession..., restoreFromTheCachedProfile..., signingInOpensTheGateAndALateProfileAnswerDoesNot; closed after restore without a token and (mine) with a revoked one.
- Sign-out, expiry, deletion close and bump, synchronously, first: `widget.clear()` is the first statement of signOut, handleSessionExpiry and accountDeleted; signOutExpiryAndDeletionCloseTheGate, signOutDeletesTheFileBeforeAnythingElseRuns, anExpiredSessionDeletesTheFileSynchronously.
- Reads, re-reads and saves record the generation and send nothing while closed; answers and errors applied only under it; writer drops stale or closed: aClosedGateSendsNoSavedRequest, aFeedSaveAnsweredDuringSignOutReadsNothingAndKeepsTheListEmpty, aFailedSaveAfterSignOut..., aLoadFailingAfterSignOut..., my round 1 and 2 in-flight tests.
- Older answer within a generation dropped; spinner owned by the newest load and off on every exit (`defer`): anOlderSavedAnswerArrivingLastIsDropped, my three spinner tests.
Earlier findings: round 1 and round 2 failures all pass, assertions unchanged. The edits to my tests are setup only (`share.open()`, `generation:` on direct publishes). SessionLifecycleTests' four `saved.widget = RecordingWidget()` lines and the other setup edits only open a gate the real app opens at sign-in; no assertion changed. RecordingWidget now mirrors the writer's drops, so the implementer's aSaveInFlightAtSignOutDoesNotRewriteTheFile no longer isolates the model's own check, but the real-writer tests above do.

Done when: all items proven as in round 1, plus the in-flight sign-out and expiry cases now met; full ios-test passes.

Tests added (WidgetVerifyTests.swift, "Round 3"): theContainerSharesOneGateBetweenAuthAndSaved (AppContainer's auth and Saved hold one writer); restoreWithARevokedSessionLeavesTheGateClosed; afterSignOutAndSignInTheNextAccountsLoadWritesItsFile (A writes, sign-out deletes, A's late re-read dropped, B's load writes B's file through the real controller).

Failures: none.

Beyond the brief:
- Low: SavedModel.toggleSave does not advance `applied`, so a Saved read sent before a save was accepted can answer after the save published and put the pre-save list and file back until the next load. Same account only (no CFI-5 issue).
- Low (convention): aFeedSaveAnsweredDuringSignOutReadsNothing... sleeps 50 ms to let a stray read appear; a negative wait, but a sleep.
Notes: toggleSubscribe has a generation check but no closed-gate guard; the spec does not ask for one.
