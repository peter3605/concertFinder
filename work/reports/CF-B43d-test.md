# CF-B43d test report

Status: PASS
Checks: scripts/test.sh: not needed (iOS test files only)
        scripts/ios-test.sh: 217 tests passed, last line "== ios checks passed"

Done when:
- Cause of item 1 in the report, with evidence: the implementer's cause is right, and I confirmed it by running it. A
  temporary probe (removed afterwards; the diff is back to the implementer's 8 lines) stored `concertsJSON` (with `evt-1`)
  on disk the way earlier tests leave it, then ran the old test body 5 times through `MainTabView` on the offline container.
  First run: 5/5 raised the banner. Second run: 4 raised it and 1 did not (`events=1 cached=true path=1`): the feed
  restored `evt-1` from `SnapshotCache`, `openEvent`'s second `push` found it, the show opened and
  `missingDeepLinkEvent` stayed false. That is the CI symptom. It is a race between `FeedView`'s `start()` applying the
  cache and `openEvent` finishing, so it shows up only sometimes. It is not an app bug: a show the feed holds should open.
  No test outside the serialized suite loads a feed, so only earlier tests in that suite can leave the file behind.
- Three narrowed passes in a row: `-only-testing:ConcertFinderTests/SessionLifecycleTests` passed 3 times out of 3,
  91 tests each, last line "== ios partial run passed (not a full pass)". None failed, so I have no failure log.
- Full runs: I made one, as asked ("217 tests passed", "== ios checks passed"). The implementer reports two; I did
  not repeat the second.
- Item 2: checked by reading. Both tests now await `CachedProfile.save` before `handleSessionExpiry()`, so the
  wait can only end because the clear ran.
- No assertion changed: `git diff HEAD` adds one `SnapshotCache.shared.clear()`, two `CachedProfile.save` lines
  and comment text. Nothing is removed or loosened.

Tests added: none (the probe was temporary and is removed)

Failures: none in my runs. The implementer's one failed partial run is still unexplained; see below.

Beyond the brief:
- Low to medium, test-only: `handleSessionExpiry()`'s task clears `CachedProfile` and then, after another await,
  `SnapshotCache`. `waitForNoCachedProfile` returns as soon as the profile is gone, so the snapshot clear can still be
  pending when the next test starts. A test that seeds the disk with `storeOnDisk` (for example
  `aTapThatLaunchesTheAppOpensTheShowItNames` or `theDiskFeedDoesNotOutrankASavedListReadSince`) could have its seed
  deleted. This is a likely candidate for the implementer's unexplained failure, but I have not reproduced it.
  Fix: make the wait also check `SnapshotCache.shared.load() == nil`.
- Low, app: `AuthController.updateProfile` saves in a `Task` that nobody awaits. If a late save lands after another
  test's expiry clear, `waitForNoCachedProfile` would time out. I did not see this happen.
- The widget file is a fresh temp directory per test (`widgetFile()`), so tests share no widget-file state.

Notes: the narrowed logs are in /private/tmp/claude-501/s/126777756389/scratchpad/narrow-{1,2,3}.log and the full log
is /private/tmp/claude-501/s/126777756389/full-1.log.

## Round 2 (after fix round 1)

Status: PASS
Checks: scripts/ios-test.sh (one full run, mine): "217 tests passed", last line "== ios checks passed"
        (log /private/tmp/claude-501/s/126777756389/scratchpad/retest-full-1.log). No run failed. I did not repeat the
        narrowed runs; the implementer reports three narrowed and two full passes for this round.

- Snapshot-delete race: closed, checked by reading. `handleSessionExpiry()` (AuthController.swift:581) clears
  `CachedProfile`, then `SnapshotCache`. `seedDisk()` puts both on disk first and `waitForExpiryCleanup` returns only
  when both load nil, so it cannot return before the second clear. All four unawaited expiry callers now seed and wait
  (2 in WidgetSyncTests, 2 in WidgetVerifyTests); every `signOut`/`accountDeleted` caller awaits its clears. No suite
  outside the serialized one reads or writes either file (AppBundleTests and ModelDecodingTests only decode types).
- `seedDisk()` leaving state when a test fails early: an `#expect` failure or a wait that times out cannot, because
  neither stops the test, so `handleSessionExpiry()` and the wait still run. Two narrow paths can: (a) if
  `CachedProfile.save` throws, the snapshot stored a line earlier stays; (b) a thrown error (only task cancellation)
  between `seedDisk()` and `handleSessionExpiry()` in `aSavedLoadInFlightAtSessionExpiryDoesNotRewriteTheFile` leaves
  both. Either needs a disk-write failure or cancellation, the run has already failed, and what is left is an empty
  feed and profile "x". Low; a `defer` that clears both would close it.
- No assertion changed: the diff adds seed and wait calls, one `recorded = []`, and rewords one `Issue.record`
  message for the wider wait. Every `#expect` is as before.

Tests added: none.
Beyond the brief: the two narrow leak paths above (low, test-only).
