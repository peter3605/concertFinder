# CF-B43d review report

Verdict: PASS
Summary: Test code only, in three files. `aKeySetBeforeTheTabsAppearIsOpenedOnce` now clears the shared on-disk feed snapshot
before it starts. The tester reproduced the cause (a restored `evt-1` opens the show, so no banner is raised), so this fixes the
cause and does not hide the symptom. All four unawaited `handleSessionExpiry()` callers now seed both files and wait until both
are gone, which closes the snapshot-delete race from fix round 1. No app code, API, migration or setting is touched.

Findings:
- [Note] ios/ConcertFinderTests/WidgetVerifyTests.swift:298: the added `StubURLProtocol.recorded = []` makes no difference:
  `recorded` is already `[]` (line 288), `publish` makes no request, and `seedDisk()`'s `defer` puts back the value from before
  the seed once its request has finished. It weakens nothing, because the wait that follows still counts exactly one request,
  the Saved load. It also keeps that wait from depending on `seedDisk`'s restore. Keep it.
- [Note] ios/ConcertFinderTests/WidgetSyncTests.swift:202: the reworded `Issue.record` fires under a stricter condition than
  before (the profile *or* the snapshot is still on disk, where before it was only the profile), and it is still a recorded
  failure. It weakens nothing.
- [Note] WidgetVerifyTests.swift:304: `waitForExpiryCleanup` now runs between `await load.value` and the "wrote the file back"
  check. The extra time can only give a late write more chance to land, so the check is at least as strong as before. Every
  `#expect` is unchanged.
- [Note] WidgetSyncTests.swift:206-217: the seeded snapshot has zero events. `SnapshotCache.store` and `load` keep an empty
  entry, so the wait really depends on the second clear in `handleSessionExpiry()` (AuthController.swift:581-583).
- [Note] As the tester noted, `seedDisk()` can leave files behind only if a disk write fails or the task is cancelled, and by
  then the run has already failed. A `defer` that clears both files would close this. It is optional.
- [Note] The implementer's one failed narrowed run in round 0 is still unexplained. The snapshot race fixed in round 1 is a
  plausible cause. Neither round 1 nor round 2 saw a failure.

Invariants checked: CFI-1, CFI-2, CFI-3, CFI-6 hold. The test fixtures contain no Spotify data, secrets or addresses (the
profile is the placeholder "x"/"X"), and no contract changes. The others are not touched.
For the orchestrator: none
