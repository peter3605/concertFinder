# CF-B46b review report

Verdict: PASS
Summary: Test-only change. The three sleeps in WidgetVerifyTests.swift used as waits are gone. Two now wait on
the profile save landing, and the closed-gate one is deleted, which the tester's mutation run showed still fails
when the gate guard is removed. The fire-and-forget `defer { Task { clear() } }` cleanups are replaced by awaited
clears, which fixes cross-test interference without touching any assertion. No app code, API, data or deploy
surface changes. One wait added in fix round 2 does not do what its comment says.

Findings:
- [Should fix] ios/ConcertFinderTests/WidgetSyncTests.swift:158,184,189: `waitForNoCachedProfile` returns once
  `CachedProfile.load()` is nil. Neither test saves a profile first, so the file is normally absent and the wait
  returns on its first poll, before `handleSessionExpiry()`'s `Task { await onSignOut?(); CachedProfile.clear(); ... }`
  (AuthController.swift:581-585) has run. That clear can still delete a later test's profile. The doc comment
  ("wait for it so it cannot delete a later test's profile") claims more than the code does. The brief's own
  condition is met literally, so this is not a blocker. Fix: in both tests, `try await CachedProfile.save(Me(id: "x",
  spotifyUserId: "", displayName: "X"))` before `auth.handleSessionExpiry()`, so a nil load can only mean the clear
  ran. Alternatively, since `onSignOut` is nil here, give the test a hook such as `auth.onSignOut = { flag = true }`
  and wait on it, then on a nil load. Put this in the next widget-test task (no fix round is left here).
- [Note] WidgetVerifyTests.swift:93 and WidgetSyncTests.swift:189: two near-identical poll loops beside
  `widgetWaitUntil`, which exist because `widgetWaitUntil` takes a synchronous closure. An async overload of
  `widgetWaitUntil` would remove both. Not worth a round on its own.
- [Note] WidgetVerifyTests.swift:385-399: deleting the 50 ms sleep without a replacement is justified. `await
  toggle.value` comes after sign-out, and the tester's guard-removal run failed at :397 (3 == 2), so the test can
  still fail.
- [Note] WidgetVerifyTests.swift:490: the restore test's clear runs before the `guard`, as fix round 2 asked.
  `restore()` only loads the cache (AuthController.swift:178), so nothing re-writes it after the clear.
- [Note] The duplicated doc comment the brief names is not in the file at HEAD. The implementer and the tester both
  reported this. Nothing to do.
- [Note] Round 3's first full run failed in `aKeySetBeforeTheTabsAppearIsOpenedOnce` (SessionLifecycleTests.swift:1250),
  a file this task does not touch and a test that does not use `CachedProfile`. It is the same test that failed CI in
  CF-B43-ci. It is not caused by this change, but it is still intermittent.

Assertions: `git diff HEAD -- ios` adds or removes no `#expect`/`#require` in a test body. The only test changes are
the waits and cleanups that the brief and its "Changes" section list.

Invariants checked: CFI-1, CFI-2, CFI-3, CFI-5, CFI-6, CFI-11: all hold (test code only, with no fixtures holding
secrets or addresses). The others are not touched.
For the orchestrator: (1) carry the `waitForNoCachedProfile` fix above into a follow-up; (2) give
`aKeySetBeforeTheTabsAppearIsOpenedOnce` its own task, since it has now flaked in CI and in this loop.
