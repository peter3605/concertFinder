# CF-B46b: Widget tests wait for what they assert

Story: CF-B46 (follow-up from `work/reports/CF-B46-review.md`, round 3, "Should fix")
Checks: scripts/ios-test.sh

## Goal
No test in `ios/ConcertFinderTests/WidgetVerifyTests.swift` sleeps (docs/conventions.md, "Tests").

## What to build
- The sleep at about line 385: delete it; awaiting the toggle already settles the case under a closed gate. If the test then
  could pass by accident, wait on something observable instead (a recorded request count staying at zero after the awaited
  call is enough).
- The sleeps at about lines 57 and 508 race `updateProfile`'s fire-and-forget `CachedProfile.save`: wait with
  `widgetWaitUntil` until `CachedProfile.load()` returns the profile, then clear it, so nothing leaks into a later test.
- Also any other `Task.sleep` used as a wait in that file, the 50 ms one in
  `aFeedSaveAnsweredDuringSignOutReadsNothingAndKeepsTheListEmpty` included.
- Fix the duplicated doc comment at about lines 493-494.

No app code changes. Every assertion stays as it is.

## Done when
- [ ] No `Task.sleep` waits in the file; assertions unchanged.
- [ ] A full `scripts/ios-test.sh` passes.

## Tests this task may change or remove
Only the waits and the one comment named above.

## Changes
- Fix round 1 (`work/reports/CF-B46b-test.md`): `theContainerPublishesTheAccountsSpotifyFlag` can time out in
  `waitForCachedProfile`. Wait for u1's cached save before `updateProfile(u2)`, and replace the `defer { Task { CachedProfile.clear() } }`
  cleanups in this file with awaited clears, so no test deletes another's profile. Still test code only; no assertion changes.
  Finish on two full `scripts/ios-test.sh` runs and one narrowed SessionLifecycleTests run, all passing.
- Fix round 2, the last (`work/reports/CF-B46b-test.md` "Round 2", "Beyond the brief"). Both are in scope:
  1. `signingInOpensTheGateAndALateProfileAnswerDoesNot`: clear the cached profile before `auth.updateProfile(me)`, then wait for
     its save, then clear.
  2. `WidgetSyncTests.swift`, `anExpiredSessionDeletesTheFileSynchronously` and `signOutRemovesARealFile`: wait until the
     clear `handleSessionExpiry()` starts has finished (`CachedProfile.load()` returns nothing) before the test ends.
  Also put `restoreFromTheCachedProfileOpensTheGate`'s clear where an early return cannot skip it. Test code only; no
  assertion changes. Finish on two full `scripts/ios-test.sh` runs.
