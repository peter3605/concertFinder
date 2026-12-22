# CF-B43d implementation report

Status: DONE
Summary: Item 1 was a test-isolation bug, not an app bug. Item 2 saves a profile before the expiry, as asked.
Test files only; no app code.

Files changed:
- ios/ConcertFinderTests/SessionLifecycleTests.swift (changed): `aKeySetBeforeTheTabsAppearIsOpenedOnce` awaits `SnapshotCache.shared.clear()` first.
- ios/ConcertFinderTests/WidgetSyncTests.swift (changed): both tests `CachedProfile.save(Me(...))` before `handleSessionExpiry()`; doc comment of `waitForNoCachedProfile` says why.

Cause of item 1 (by reading the code; I did not catch a failing run with the old test):
`MainTabView`'s feed runs `FeedModel.start()` (FeedModel.swift:253), which restores the on-disk
`SnapshotCache` snapshot when `events` is empty. That file is shared by every test in the process. Any test that
loads a feed through the stub writes it (`load()` stores it, line 283), and `evt-1` is in `concertsJSON`; only some
tests clear it afterwards. If one of those ran earlier, the test's feed restored `evt-1` from disk,
`openEvent` found it held (FeedModel.swift:448) and pushed it, so `missingDeepLinkEvent` was never raised and the
20 s wait expired. Whether it fails depends on which tests ran before it, which fits "sometimes". The app
behaves correctly: a key set before the tabs appear is tried once.

Done when:
- Cause in report: above.
- SessionLifecycleTests three in a row: the last three runs after my final edit passed, 91 tests each, last line
  "== ios partial run passed (not a full pass)". Before them, one earlier partial run after the same edit failed
  (last line "== ios checks failed at: xcodebuild test", "** TEST FAILED **"); I did not keep its log, so I do not
  know which test failed. The four partial runs after it all passed.
- Two full runs: both "217 tests passed", last line "== ios checks passed".

Checks: scripts/test.sh: not needed
        scripts/ios-test.sh: last line "== ios checks passed"
Migrations: none
Golden files regenerated: none
Tests changed or removed: the two named above (setup only); no assertion added, removed or weakened.
Deviations from the brief: none
Questions for the orchestrator: the one unexplained partial-run failure above. If it recurs, capture
.loop/ios-test.log before the next run.

## Fix round 1

Status: DONE
Cause: `handleSessionExpiry()`'s task clears the profile, then the feed snapshot a step later; the old wait returned
after the first, so the snapshot clear could delete a later test's seed.

Changes (test code only, no app code):
- WidgetSyncTests.swift: `waitForNoCachedProfile` replaced by `waitForExpiryCleanup` (waits until `CachedProfile.load()` and
  `SnapshotCache.shared.load()` are both nil). New `seedDisk()` stores a profile and a feed snapshot first, so the wait can only
  end because the whole clear ran; it restores the stub routes and recorded requests. Both WidgetSync expiry tests use them.
- WidgetVerifyTests.swift: the other two tests that call `handleSessionExpiry()` without waiting
  (`aSavedLoadInFlightAtSessionExpiryDoesNotRewriteTheFile`, and the "expiry" pass of `signOutExpiryAndDeletionCloseTheGate`)
  now seed and wait the same way. The other `signOut`/`accountDeleted` callers are awaited and need nothing.
  SessionLifecycleTests has no other caller.

Runs (logs in /private/tmp/claude-501/s/126777756389/scratchpad/fix-narrow-{1,2,3}.log, fix-full-{1,2}.log):
- Narrowed `-only-testing:ConcertFinderTests/SessionLifecycleTests` x3: all passed, last line "== ios partial run passed (not a full pass)" each.
- Full `scripts/ios-test.sh` x2: both "217 tests passed", last line "== ios checks passed".
- No run failed in this round.
Tests changed: setup and waits only; no assertion added, removed or weakened.
