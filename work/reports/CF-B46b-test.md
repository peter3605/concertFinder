# CF-B46b test report

Status: FAIL
Checks: scripts/test.sh: not needed
        scripts/ios-test.sh (full, code restored): last line "== ios checks passed"

Done when:
- No `Task.sleep` waits; assertions unchanged: met. The only `Task.sleep` calls left are the 20 ms poll steps
  inside `widgetWaitUntil` and `waitForCachedProfile`. `git diff HEAD` adds or removes no `#expect` line.
- The deleted 50 ms sleep in `aFeedSaveAnsweredDuringSignOutReadsNothingAndKeepsTheListEmpty`: the test cannot pass
  by accident. I removed `guard widget.isOpen else { return }` from `SavedModel.read` and ran
  `scripts/ios-test.sh -only-testing:ConcertFinderTests/SessionLifecycleTests`: it failed at
  WidgetVerifyTests.swift:397, `(Self.savedReads() → 3) == (readsAtReset + 0 → 2)`. `aClosedGateSendsNoSavedRequest`
  also failed (`2 == 0`). Why it holds: the unsave answers at 0.3 s, so `onSavesChanged`'s Task runs while sign-out
  is still awaiting the 1.5 s deregistration, which is before the assertions. I then restored the guard by copying back a backup,
  and SavedView.swift's SHA-1 matched the original (86e7872a...). `git status` shows no app file changed.
- A full `scripts/ios-test.sh` passes: it did on the final run. But see the failure below, which comes from this change.

Tests added: none

Failures:
- `theContainerPublishesTheAccountsSpotifyFlag` in WidgetVerifyTests.swift failed after 20.249 s, in the narrowed run
  above. That test never calls `SavedModel.read`, so removing the guard cannot have caused it. 20 s is the
  timeout of the new `waitForCachedProfile`: the file never held profile "u2". It passed in the later full run, so
  it is intermittent. Likely cause: the wait is on a value that something else can overwrite. `updateProfile` runs
  `Task { try? await CachedProfile.save(me) }` once for u1 and once for u2. `save` is nonisolated async, so the two writes
  are not ordered and u1 can land last. Earlier tests in the suite (lines 483, 511, 573) also clean up with
  `defer { Task { try? await CachedProfile.clear() } }`, which can delete u2 after this test has started. Before this
  change the 100 ms sleep asserted nothing, so the race was silent. The helper now records an Issue.
  Fix (test code only): before calling `updateProfile(u2)`, wait for u1's save to land, so only one write is
  outstanding. Replace the `defer { Task { ... clear() } }` cleanups with awaited clears, so no clear from one test
  runs into the next. Both changes are beyond the brief's list, so this is the orchestrator's call.

Beyond the brief:
- The brief's duplicated doc comment at about lines 493-494 is not in the file. I agree with the implementer's report.
  Not a defect.

Notes: runs made, in order: (1) narrowed SessionLifecycleTests with the guard removed, which failed as expected
  for the two gate tests and once, unexpectedly, for `theContainerPublishesTheAccountsSpotifyFlag`; (2) full
  scripts/ios-test.sh with the code restored, which passed with last line "== ios checks passed". The flake did not
  come back in run 2, but one run does not show it is gone.

## Round 2 (after fix round 1)

Status: PASS
Checks: scripts/test.sh: not needed
        scripts/ios-test.sh (full, one run): "217 tests passed", last line "== ios checks passed"

Done when:
- No `Task.sleep` waits; assertions unchanged: checked by reading. `git diff HEAD -- ios` adds or removes no
  `#expect`/`#require` line; the only `Task.sleep` calls left are the 20 ms poll steps in `widgetWaitUntil` and
  `waitForCachedProfile`.
- Full `scripts/ios-test.sh` passes: the run above, the only run I made this round.

The race from round 1, by reading: closed. `theContainerPublishesTheAccountsSpotifyFlag` now waits for u1's write
before `updateProfile(u2)`, so one save is outstanding at a time (`save` writes `.atomic`, so `load()` returning u1
means that write is finished). No `defer { Task { CachedProfile.clear() } }` is left in the file.

Early return after moving cleanups to the end: three tests can skip their clear, each only on a `guard ... return`
that has already recorded an Issue (or on cancellation). Only `restoreFromTheCachedProfileOpensTheGate` can leave a
file then: it saves the profile itself before `restore()`. In the other two the guard fails before any
`updateProfile`, and `finishSignIn` saves only on a successful sign-in. A leftover `profile.json` changes no other
test's outcome that I can find (the restore tests without a token end signed out before reading it;
`restoreFromTheCachedProfile` overwrites it). How bad: low, it only happens in a run that is already failing.

Tests added: none

Beyond the brief (both flakes, low; same class as the round-1 failure, much narrower):
- `signingInOpensTheGateAndALateProfileAnswerDoesNot`: `finishSignIn` already awaited `CachedProfile.save(me)`, so
  `waitForCachedProfile(id: me.id)` returns at once and does not wait for `updateProfile`'s save. That save can
  land after the clear and leave a profile for the next test. Test-only fix: `try? await CachedProfile.clear()`
  before `auth.updateProfile(me)`, then wait.
- WidgetSyncTests.swift `anExpiredSessionDeletesTheFileSynchronously` and `signOutRemovesARealFile` call
  `handleSessionExpiry()`, whose `Task { ... CachedProfile.clear() }` the test never awaits. If either runs just
  before `theContainerPublishesTheAccountsSpotifyFlag`, that clear can delete u1 and time the wait out. Outside this
  brief's file list; orchestrator's call.
Notes: one full run only, so the passing run says nothing about how often these happen.

## Round 3 (after fix round 2)

Status: PASS
Checks: scripts/test.sh: not needed
        scripts/ios-test.sh (full) #1: FAILED, last line "== ios checks failed at: xcodebuild test"
        scripts/ios-test.sh (full) #2: "217 tests passed", last line "== ios checks passed"

Done when:
- No `Task.sleep` waits; assertions unchanged: checked by reading. `git diff HEAD -- ios` adds or removes no
  `#expect`/`#require`/`Issue.record` line in a test body. The only `Task.sleep` calls are 20 ms poll steps inside
  `widgetWaitUntil`, `waitForCachedProfile` and the new `waitForNoCachedProfile`. No new sleep is used as a wait.
- Full `scripts/ios-test.sh` passes: run #2.

The three races, by reading:
- `signingInOpensTheGateAndALateProfileAnswerDoesNot`: closed. It clears the cache before `updateProfile(me)`, so
  `waitForCachedProfile(id: me.id)` can only succeed once updateProfile's own save has landed. Then it clears.
- `restoreFromTheCachedProfileOpensTheGate`: closed. The clear runs right after `restore()`, before the `guard ... return`.
- WidgetSyncTests `anExpiredSessionDeletesTheFileSynchronously` / `signOutRemovesARealFile`: narrowed, not closed
  (see Beyond the brief). The change does what the brief describes.

Failures:
- Run #1: `aKeySetBeforeTheTabsAppearIsOpenedOnce` in SessionLifecycleTests.swift:1250, after 21.4 s:
  `missingDeepLinkEvent` was false after the 20 s wait. This task does not change that file, and the test never reads
  or writes `CachedProfile`. It is the same test that failed CI in CF-B43-ci. It passed in run #2. Likely cause: an
  existing timing flake in the deep-link open under a loaded simulator, not this change.

Tests added: none

Beyond the brief (low):
- `waitForNoCachedProfile` waits for "load() returns nil". Neither WidgetSync test saves a profile first, so the
  file is normally absent before `handleSessionExpiry()` runs. The wait then returns on its first poll, before
  the clear task has run, so it proves nothing about that clear. A later test's profile could still be deleted. The
  window is now one file removal long. Test-only fix: `try await CachedProfile.save(<any Me>)` before
  `handleSessionExpiry()`, so "nil" can only mean the clear finished.
- `aKeySetBeforeTheTabsAppearIsOpenedOnce` is still intermittent (run #1 above). It needs its own task.
Notes: two full runs this round: one failure (above), then one pass.
