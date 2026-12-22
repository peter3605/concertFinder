# CF-B42a implementation report

Status: DONE
Summary: Added migration 0033 (`user_alert_known`, `user_alert_baselines`) and the scan's alert step, which notes
shows and announces only what appeared after the channel could have. `POST /me/picks/alerts`, `alerts` on picks
and `DELETE /picks/{id}?alerts=off` are in. Janitor and docs updated, and the two CF-B40 comment fixes made.

Files changed:
- migrations/0033_alert_known.{up,down}.sql (new): the two tables, plus baselines for existing subscriptions at every snapshot place; down drops both
- internal/db/alert_known.go (new): `SubscribeArtistsWithBaseline` (shared by single and bulk routes), unsubscribe, baseline/known reads and writes, `PruneAlertKnown`, `PickScanGrace`
- internal/db/subscribed_artists.go (changed): `SubscribeArtist`/`UnsubscribeArtist` moved into alert_known.go
- internal/db/artist_picks.go (changed): `Alerts` field, list reads it, new pick clears baseline, `RemoveArtistPickAndAlert`, `PickHasAlert`, `SetPickAlerts`
- internal/db/janitor.go (changed): digest-sent prune keeps rows while the show is in `concerts`
- internal/jobs/workers.go (changed): `notifyAlerts` replaces the notify step (runs for every user with a bell, even with no River client), janitor step `alert_known`
- internal/http/artist_picks.go, cmd/server/main.go (changed): `SetAlerts` route, `?alerts=off`, `alerts` on POST /picks
- internal/fallback/{http.go,fallback.go,retryafter_test.go}, .env.example (changed): the two CF-B40 comment fixes (CLAUDE.md's was already done)
- docs/design.md, CLAUDE.md (changed): tables, routes, janitor; one constraint after the ledger bullet
- internal/jobs/alerts_test.go, internal/db/alert_known_test.go, internal/http/pick_alerts_test.go (new): tests
- internal/http/golden_contract_test.go, ios/ConcertFinderTests/Fixtures/artist-picks.json (changed): one pick has `alerts: true`

Done when:
- Alert with baseline enqueues email and push; no alert none: TestAlertAnnouncesNewShowOnlyWithAnAlert
- Alerts on with shows in a complete snapshot, only the new one: TestAlertTurnedOnWithShowsAnnouncesOnlyTheNewOne
- Alerts on before any scan: TestAlertTurnedOnBeforeAnyScanAnnouncesNothingFirst
- Pick older than snapshot / made inside 5 minutes: TestAlertPickOlderThanCompleteSnapshotIsCovered, TestAlertPickMadeDuringTheScanIsNotCovered
- Incomplete scan: TestAlertIncompleteScanNotesAndBaselinesNothing
- New location or radius: TestAlertNewLocationOrRadiusAnnouncesNothingFirst
- Channel switched on later, both directions: TestAlertChannelSwitchedOnLaterStartsFromNow
- Known show still new to the digest: TestKnownShowIsStillNewToTheDigest
- Database error on known table: TestAlertKnownTableErrorAnnouncesNothing
- `POST /picks/alerts` (on/off, 409, 400s, 401, isolation): TestPickAlertRoutes, TestPickAlertsCapAnswers409AndChangesNothing
- `alerts` on GET/POST /picks and goldens: TestPickAlertRoutes, TestGoldenFixtures/artist-picks
- `?alerts=off`: TestPickAlertRoutes
- New pick clears baseline, picking again does not: TestNewPickClearsBaselinePickingAgainDoesNot
- Unsubscribe and account deletion: TestUnsubscribeAndAccountDeletionRemoveBothTables
- Migration backfill and down: TestAlertMigrationBaselinesExistingSubscriptionsAndDownWorks
- Janitor: TestJanitorKeepsAlertRowsWhileTheShowIsListed
- Comment fixes, docs, full run: done; scripts/test.sh below

Checks: scripts/test.sh: 861 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed (a fixture changed, no Swift; the app part CF-B42c adds its decoding test)
Migrations: 0033 alert_known: adds the two tables and baselines; down drops both (the previous release ignores them)
Golden files regenerated: artist-picks.json (web golden and ios fixture): each pick gained `alerts`; the first is true
Tests changed or removed: none
Deviations from the brief: none. Interpretations: unsubscribing also deletes known rows for shows the person's snapshots list under that artist; the alert step now also runs with no River client (it notes and baselines, enqueues nothing); `PickScanGrace` in db equals `ScanBudget`, pinned by a jobs test.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- `notifyAlerts` (internal/jobs/workers.go) now writes the baselines before inserting any job and returns without
  inserting if the write fails. The job set is still decided from the baselines read at the start, so an artist
  baselined in this scan is announceable from the next one. An incomplete scan still baselines nothing and still
  announces.
- TestAlertAnyTableFailureAnnouncesNothing/writing_baselines now passes (`--go ./internal/jobs`: 89 passed).
- Earlier-place decision and the migration-test move: no change, as the brief says.
- Checks: scripts/test.sh, last line "== all checks passed". An earlier full run failed once in
  internal/concerts TestSearchTicketmasterRefusalIsIncomplete with `relation "users" does not exist`, in a package
  I did not touch. It did not recur on the next full run. Worth watching for a shared-database race.
- Tests changed or removed: none.

## Fix round 2

Status: DONE
- `concerts.SearchDeps.Failed` (`*FailedTargets`, mutex-guarded, nil-safe) collects target IDs whose Ticketmaster
  resolve or fetch failed, or whose listing came back partial. The scan stays complete. The worker creates one per
  scan, stores the IDs in `user_concert_snapshots.failed_artists` (added in unshipped 0033, dropped in its down
  file; written on every upsert, read by `GetConcertSnapshot`), and `notifyAlerts` baselines only targets not in it.
- Covered per the amended spec: `db.WriteAlertBaselines(targets, seen)` takes searched-in-full targets and
  non-target artists seen in what the scan found; the same statement drops current picks from `seen`.
  `baselineFromSnapshots` skips `failed_artists`, and lets `artist_refs` baseline only non-picks (a pick needs the
  `ScanBudget` grace). Known-noting from refs is unchanged.
- `POST /picks`: a failed `PickHasAlert` is logged with the user ID and answers 500.
- Both notes done (test comment, bare block in `Work`). `docs/design.md` and the `CLAUDE.md` bullet state the coverage rule.
- Tests (internal/http/pick_alerts_coverage_test.go, real worker, River insert client, Ticketmaster stub extended
  with failure, paging and genre-listing controls in picks_scan_test.go): TestFailedLookupIsNotCoveredByACompleteScan,
  TestPartialListingIsNotCoveredByACompleteScan, TestBellAfterAFailedLookupWritesNoBaseline,
  TestPickSeenInAGenreFeedIsNotBaselinedByTheBell, TestPickMadeDuringAScanGetsNoBaselineFromItsGenreListing,
  TestUnpickedArtistSeenOnlyInAGenreListingIsBaselined, TestAddPickAnswers500WhenTheAlertLookupFails.
- Each new test fails without its fix (mutation, then restored): collector disabled (3 fail); worker ignores
  failed IDs (2); subscribe ignores failed_artists (1); subscribe lets an act cover a pick (1); write no longer drops
  picks from `seen` (1); handler ignores the lookup error (1). The unpicked-artist test is the control and passes both ways.
- Notes: the partial-listing test needs a second permit for page 1 (a pick reserves one), so it adds a pick whose listing is
  pre-cached. The mid-scan pick is made from the stub's genre handler, which runs after targets are chosen.
- Checks: scripts/test.sh: 876 tests passed, 0 failed, 1 skipped, last line "== all checks passed" (the final run,
  after all mutations were reverted).
- Tests changed or removed: none (alerts_test.go and alert_known_test.go only gained the new arguments in their calls).
- Deviations: none. Questions: none.

## Fix round 3

Status: DONE
- Merge: conflicts in `CLAUDE.md` (both bullets kept, alert bullet extended) and `notifyAlerts` resolved; `rg` finds no
  markers. A canceled show by a baselined artist is now noted only on a channel that is off, and announced nowhere.
- Migration renumbered to 0036 (both files, migration test, comments, design.md). `docs/conventions.md` next is 0037.
- Timeout rule: in `searchOne`, resolve and fetch treat an error as cleanup only when `ctx.Err() != nil`.
  TestTimedOutLookupIsNotCoveredByACompleteScan passes unchanged.
- Tests added: internal/jobs/alerts_merge_test.go: TestAlertCanceledShowIsAnnouncedWhenItReturns,
  TestAlertCanceledShowSeenBeforeTheBaselineIsNotAnnouncedOnReturn, TestAlertCanceledShowOnAChannelThatIsOffIsNoted,
  TestAlertNewExtraCityAnnouncesOnlyWhatAppearsAfterItsFirstScan. internal/concerts/failed_targets_test.go:
  TestSearchReportsATimedOutResolutionAsFailed (the resolve path; the existing test covers fetch).
- Tests changed: internal/jobs/canceled_test.go TestScanDoesNotQueueACanceledShowForAnAlert: inserts a baseline in setup
  and passes the new arguments to `enqueueNotifications`; assertions unchanged. None removed.
- Checks: scripts/test.sh: 1078 tests passed, 0 failed, 1 skipped, last line "== all checks passed".
- Golden files regenerated: none this round. Deviations: none. Questions: none.
- Noticed, not changed: (1) `notifyAlerts` can still queue a replaced (`superseded_by`) key; the sending workers drop
  it (`GetConcertsByDedupKeys`), so nothing is sent or recorded. (2) By reading: known rows are per person, not per
  place, so if a new city's first scan finds a just-listed show that home also covers before home's scan does, it is
  noted and home never alerts it. That follows the spec's Scan rule as written.
  (3) Deleting a city keeps its baselines, so adding it again behaves like returning to an earlier place (decision 0001).
