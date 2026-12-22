# CF-B43-ci: A timing race in an iOS test fails CI

Story: CF-B43 (part 3, commit 6c5e2ff). CI run 50880133378, iOS job: `aKeySetBeforeTheTabsAppearIsOpenedOnce` failed at
`#expect(container.feed.missingDeepLinkEvent, "the tap was tried")`. It passes on this machine.
Checks: scripts/ios-test.sh

## Goal
The test waits for what it asserts, so a slow runner does not fail it.

## What to build
In `ios/ConcertFinderTests/SessionLifecycleTests.swift`, the first `showTabs` waits until `pendingEventKey == nil`, which happens
as soon as the tap is taken, while the expectation it then checks is set later, when the open has been tried. Wait until
both hold, with the same 20 s limit. Look for the same pattern (waiting on one condition and asserting another that comes
later) in the other tests in that file added for CF-B43c, and fix those the same way. No app code changes, unless the race
is in the app: then stop and report it.

The working tree also holds CF-B45b's uncommitted app changes (`work/tasks/CF-B45b.md`). Leave them alone; touch only the
test file.

## Done when
- [ ] Every assertion in the changed tests is unchanged; only what they wait for changes.
- [ ] A full `scripts/ios-test.sh` passes.

## Tests this task may change or remove
The waits in `SessionLifecycleTests.swift`, as above. No assertion is removed or weakened.
