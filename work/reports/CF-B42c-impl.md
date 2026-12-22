# CF-B42c implementation report

Status: DONE
Summary: The app has a bell per pick in Settings, one alert switch in onboarding, and the "How should we tell you?"
prompt. iOS is asked for notification permission only when "Notifications" is pressed.

Files changed (under ios/ConcertFinder unless said):
- Features/Picks/AlertPrompt.swift (new): prompt model (permission is a closure) and view.
- Features/Picks/PicksModel.swift, PicksEditor.swift: bell with rollback, session gates, bells, under-list slot.
- Features/Onboarding/OnboardingModel.swift, WelcomeView.swift: switch, `finishPicks`, prompt; a late address
  confirmation no longer writes the profile back after sign-out (`EmailAddressSections`).
- App/ConcertFinderApp.swift: keeps pick, feed and Saved bells agreeing; makes the prompt.
- Features/Feed/FeedView.swift: onboarding's failure message. Feed/FeedModel.swift, Saved/SavedView.swift: `setSubscribed` no longer private.
- Features/Settings/SettingsView.swift: toggles follow a profile changed by the prompt.
- Core/Models/Models.swift, Core/Networking/APIClient.swift: `alerts`, `setPickAlerts`, `?alerts=off`.
- ios/ConcertFinderTests/PickAlertTests.swift (new), SessionLifecycleTests.swift (stub records the sent path and query).

Done when (PickAlertTests.swift):
- decode / older server: `artistPicksDecodeAlertsAndAnOlderServerGetsNoBell` (model level; the view draws no bell when `alerts` is nil)
- bell: `theBellSubscribesByTMIDWithTheNameAndUnsubscribes`, `aRefusedBellGoesBackAndSaysWhy`,
  `aSecondTapWhileTheBellIsInFlightIsIgnored`, `thePickBellAndTheFeedAndSavedBellsAgree`
- remove: `removingAPickTurnsItsAlertOff`
- onboarding: `onboardingSendsNothingWithTheSwitchOff`, `onboardingWithTheSwitchOnSendsOneRequest`,
  `aFailedSwitchStillEndsOnboardingAndTellsTheFeed`, `continueWaitsForAnArtistChangeAndArtistsAreFixedWhileItWorks`
- prompt: `thePromptShowsOnlyWithBothChannelsOff`, `notificationsAllowedSetsPushOnce`,
  `notificationsRefusedSetsNothingAndLeavesEmailOffered`, `emailWithNoAddressAsksForOneThenOptsIn`,
  `aFailureLeavesThePromptUsableAndNotNowSendsNothing`; permission only on press is their counter
- sign-out: `lateAnswersAfterSignOutChangeNoPicks`, `aLateSwitchAnswerAfterSignOutChangesNothing`,
  `anAnswerFromTheSystemDialogAfterSignOutOptsNobodyIn`, `aLateEmailAnswerDoesNotTouchTheNextAccount`
- full run: 235 tests passed, 107 s. The screens themselves are not driven by a test; check them on a device.

Checks: scripts/test.sh not needed; scripts/ios-test.sh: last line "== ios checks passed"
Migrations: none. Golden files: none. Tests changed or removed: none (one field added to the test stub's record).
Deviations from the brief: a failed bell shows a dialog, not the list's banner, so it cannot be off screen; the
Settings prompt sits under the list and is scrolled into view.
Questions for the orchestrator: none. Note: the existing feed primer ("Want to hear about new shows?") can still be
offered once after the first scan to someone who already answered this prompt.

## Fix round 1

Status: DONE
Fixed (paths under ios/ConcertFinder):
- Reload bug (bell, add, remove): `PicksModel` keeps a `revision` and a `settled` record per artist; `load()` lays
  changes made after it was sent over its answer. A failed change records nothing; `reset()` clears it. Genres unchanged.
- The `defer` blocks of add, remove and bell clear only their own session's mark.
- Held picks show alerts on after onboarding's switch succeeds (recorded in `settled` too).
- The prompt says "There's no email address on your account." above the address field.
- Settings: one `.onChange` per field.

Tests added (PickAlertTests.swift): `aReloadReadBeforeTheBellWentOffDoesNotTurnItOn`,
`aReloadReadBeforeAnAddAndARemoveUndoesNeither`, `aFailedChangeKeepsTheEarlierOneOverAReload`,
`aReloadSentAfterAChangeTakesTheServersAnswer`, `aLateAnswerDoesNotFreeTheNextAccountsRequest`; one assertion on the
held picks added to `onboardingWithTheSwitchOnSendsOneRequest` (this task's own test).
Tests changed or removed: none of the tester's. The review asked to extend
`aLateSuccessAfterSignOutLeavesTheNextAccountsPickAlone`; to keep it unchanged, the busy-mark check is the new test.
Not covered by a test: the prompt's line and Settings' `.onChange` (views).

Checks: scripts/ios-test.sh (full, 110 s; Swift Testing: 244 tests passed): last line "== ios checks passed"
