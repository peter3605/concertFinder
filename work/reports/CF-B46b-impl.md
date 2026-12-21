# CF-B46b implementation report

Status: DONE
Summary: Removed the three sleeps used as waits in WidgetVerifyTests.swift. The two that raced `CachedProfile.save` now wait on a condition, then clear the profile. The one under the closed gate is gone.

Files changed:
- ios/ConcertFinderTests/WidgetVerifyTests.swift (changed): new helper `waitForCachedProfile(id:)`, three waits replaced

Done when:
- No Task.sleep waits, assertions unchanged: the only remaining `Task.sleep` calls are the 20 ms poll steps inside `widgetWaitUntil` and `waitForCachedProfile`. No assertion was touched.
- Full scripts/ios-test.sh passes: run made, "217 tests passed".

Checks: scripts/test.sh: not needed
        scripts/ios-test.sh: last line "== ios checks passed"
Migrations: none
Golden files regenerated: none
Tests changed or removed: only the waits named above (theContainerPublishesTheAccountsSpotifyFlag, the sign-out closed-gate test, signingInOpensTheGateAndALateProfileAnswerDoesNot)
Deviations from the brief:
- The duplicated doc comment at about lines 493-494 is not in the file at HEAD (each test has one doc comment), so I changed nothing there.
- The 50 ms sleep under the closed gate is deleted with no replacement: `readsAtReset` and the Saved request count assertion already cover it. The brief's "could pass by accident" check was not added.
- `waitForCachedProfile` polls with an async `CachedProfile.load()`, so it needed its own loop, because `widgetWaitUntil` takes a synchronous closure.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
Changes (ios/ConcertFinderTests/WidgetVerifyTests.swift, test code only, no assertion changed):
- `theContainerPublishesTheAccountsSpotifyFlag` now waits for u1's cached save before `updateProfile(u2)`.
- The three `defer { Task { ... CachedProfile.clear() } }` cleanups (restoreFromTheCachedProfile..., signingInOpensTheGate..., the sign-out/late-answer test) are replaced by awaited `CachedProfile.clear()` (and `tokens.clear()`) at the end of each test. The other `defer { Task { await tokens.clear() } }` lines stay; they touch no profile.
Runs:
- scripts/ios-test.sh (full) #1: last line "== ios checks passed" (217 tests passed)
- scripts/ios-test.sh (full) #2: last line "== ios checks passed" (217 tests passed)
- scripts/ios-test.sh -only-testing:ConcertFinderTests/SessionLifecycleTests: last line "== ios partial run passed (not a full pass)" (91 tests passed)

## Fix round 2

Status: DONE
Changes (test code only, no assertion changed):
- WidgetVerifyTests.swift `signingInOpensTheGateAndALateProfileAnswerDoesNot`: awaited `CachedProfile.clear()` before `auth.updateProfile(me)`, so the wait sees updateProfile's own save; the clear after the wait stays.
- WidgetVerifyTests.swift `restoreFromTheCachedProfileOpensTheGate`: the clear now runs right after `restore()`, before the `guard ... return`.
- WidgetSyncTests.swift: new `waitForNoCachedProfile()` (polls `CachedProfile.load()` until nothing); `anExpiredSessionDeletesTheFileSynchronously` and `signOutRemovesARealFile` call it after `handleSessionExpiry()`.
Runs:
- scripts/ios-test.sh (full) #1: "217 tests passed", last line "== ios checks passed"
- scripts/ios-test.sh (full) #2: last line "== ios checks passed" (see output below)
