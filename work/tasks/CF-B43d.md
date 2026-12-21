# CF-B43d: Two iOS test races

Story: CF-B43 (and CF-B46's tests). Checks: scripts/ios-test.sh

## Goal
Neither test can fail or interfere with another because of timing.

## What to build
1. `aKeySetBeforeTheTabsAppearIsOpenedOnce` (`ios/ConcertFinderTests/SessionLifecycleTests.swift`, about line 1250) still fails
   sometimes, after CF-B43-ci made it wait for both conditions (CI run 50880133378, and a local full run in
   `work/reports/CF-B46b-test.md` round 3): `missingDeepLinkEvent` is still false after 20 s. First find out why. It may be
   the test (window setup, a previous test's state, the offline container), or a real app bug where a key set before the tabs
   appear is sometimes never tried. If it is an app bug, stop and report it with the cause; do not fix app code. If it is the
   test, make it deterministic.
2. `waitForNoCachedProfile` in `ios/ConcertFinderTests/WidgetSyncTests.swift` (two tests): save any profile with
   `CachedProfile.save` before `handleSessionExpiry()`, so an empty load can only mean the clear ran
   (`work/reports/CF-B46b-review.md`).

No assertion is removed or weakened.

## Done when
- [ ] The cause of item 1 is in the report, with evidence.
- [ ] `scripts/ios-test.sh -only-testing:ConcertFinderTests/SessionLifecycleTests` passes three times in a row, then two full runs pass.

## Tests this task may change or remove
The setup and waits of the tests named above.

## Changes
- Fix round 1 (`work/reports/CF-B43d-test.md`, "Shared on-disk state"): after `handleSessionExpiry()` the snapshot is deleted one
  step after the profile. In `WidgetSyncTests.swift`, also wait until `SnapshotCache` holds nothing, and if any other test that
  calls `handleSessionExpiry()` or `signOut` and ends without waiting exists in SessionLifecycleTests or the widget tests, do the
  same there. Test code only. Same runs as before: three narrowed passes in a row, then two full.
