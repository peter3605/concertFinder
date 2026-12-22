# CF-B42c test report

Status: FAIL (one bug; everything else in the brief is proven)
Checks: scripts/test.sh: not needed
        scripts/ios-test.sh: as delivered 235 tests passed, "== ios checks passed". Final full run, with my tests
        (239 run, 1 failed, 122 s): last line "== ios checks failed at: xcodebuild test"

Done when (tests in PickAlertTests.swift; views are not driven by any test):
- `alerts` decodes; absent means no bell: proven by `artistPicksDecodeAlertsAndAnOlderServerGetsNoBell` (model); view by reading PicksEditor.swift
- Bell requests, rollback, second tap, 409: proven by `theBellSubscribesByTMIDWithTheNameAndUnsubscribes`, `aRefusedBellGoesBackAndSaysWhy`,
  `aSecondTapWhileTheBellIsInFlightIsIgnored`. The state after a press is NOT reliable: see Failures
- `?alerts=off`: proven by `removingAPickTurnsItsAlertOff`
- Onboarding: proven by `onboardingSendsNothingWithTheSwitchOff`, `onboardingWithTheSwitchOnSendsOneRequest`,
  `aFailedSwitchStillEndsOnboardingAndTellsTheFeed`, `continueWaitsForAnArtistChangeAndArtistsAreFixedWhileItWorks`
- Prompt: proven by `thePromptShowsOnlyWithBothChannelsOff`, `notificationsAllowedSetsPushOnce`, `notificationsRefusedSetsNothingAndLeavesEmailOffered`,
  `emailWithNoAddressAsksForOneThenOptsIn`, `aFailureLeavesThePromptUsableAndNotNowSendsNothing`; the iOS Settings button by reading AlertPrompt.swift
- Permission only on press: proven by the counter in those tests, and by reading: `makeAlertPrompt`'s closure is the flow's only caller
- Sign-out: proven by the four existing late-answer tests and my new one; `onSignOut` calling both resets by reading ConcertFinderApp.swift
- Existing tests unchanged: checked in the diff (the stub gained one field). No sleeps used as waits. Full run passes: NOT MET

Tests added (PickAlertTests.swift):
- `aReloadReadBeforeTheBellDoesNotPutItBack` (fails), `onboardingAgainstAnOlderServerSendsNoAlertRequest`,
  `aLateSuccessAfterSignOutLeavesTheNextAccountsPickAlone` (bell and remove)

Failures:
- `aReloadReadBeforeTheBellDoesNotPutItBack` in PickAlertTests.swift: expected the bell on, got off, though the subscribe succeeded.
  Cause: `PicksModel.load()` waits for picks and genres, then replaces `artists`. `pendingAlerts` protects a bell only while its own
  request is in flight, so one that finishes before the reload applies is overwritten with what was read before the press.
  Reach: the page reloads each time it appears, over the list already shown, so a quick tap on a slow connection does it.
  Effect: the bell reads off while the server, the feed and Saved have it on (the brief says they agree), and the prompt
  disappears, because `PicksView.asking` needs `alerts == true`. Turning a bell off has the same fault in reverse. It lasts until the next load.
  Needs: `load()` must keep any bell changed since that load was sent, not only those still in flight.

Beyond the brief:
- Low, by reading: Settings now syncs all three toggles whenever the profile changes. Two toggles changed quickly: the first
  answer briefly shows the second as off until its own answer. Nothing wrong is sent.
- Low, by reading, older than this task: an add or remove that finishes during a reload can be undone on screen the same way.
Notes: the look of the bells, prompt, switch and feed notice needs a device check (after-merge.md).

## Round 2

Status: PASS
Checks: scripts/test.sh: not needed
        scripts/ios-test.sh: full, twice. As delivered: 244 Swift Testing tests passed. Final, with my two tests: 246 passed, 111 s:
        last line "== ios checks passed"

Round 1's bug is fixed: `aReloadReadBeforeTheBellDoesNotPutItBack` now passes, so every "Done when" item is met. The rest are proven as in round 1.

"## Changes":
- Reload keeps finished changes: bell off, add and remove, on-then-failed-off, and a later load taking the server's answer are proven by the
  implementer's four reload tests, plus my two below. Genres unchanged (read).
- `defer` clears only its own session's mark: `aLateAnswerDoesNotFreeTheNextAccountsRequest` for bell and remove; add by reading (same line).
- Held picks on after onboarding's switch: the new assertion in `onboardingWithTheSwitchOnSendsOneRequest`.
- "There's no email address on your account." and one `.onChange` per Settings field: by reading only (views).
- My round 1 tests: still there with the same assertions, by reading (the file is not committed yet, so there is no diff to check).

Tests added (PickAlertTests.swift):
- `aReloadKeepsItsOwnNewsBesideTheLatestChange`: remove then re-add during a reload; the reload's news about other artists still arrives
- `aReloadReadBeforeOnboardingsSwitchDoesNotTurnTheBellsOff`

Failures: none
Beyond the brief: low, older, left alone as the brief says: `toggle(_ genre:)`'s `defer` still clears its mark across a sign-out.
Notes: the script's own line says 243, not 246 + 4 UI tests. Its grep misses the 8 parameterised tests, whose log lines start with an
invisible character, and counts the run's summary line. No test is missing. 7 UI tests skip because they need a session or an address.
The sign-out tests order answers by stub delays (1 s against 2 s), so a very slow machine could upset them; none did in two runs.
Device check still needed for the look of the bells, prompt, switch and notice (after-merge.md).
