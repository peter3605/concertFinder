# CF-B42a test report

Status: PASS (round 4, last section; rounds 1 and 3 were FAIL, round 2 PASS, all kept as written)
Checks: scripts/test.sh (full, final tree): 866 tests passed, 2 failed (one subtest and its parent), 1 skipped,
        last line "== checks failed at: go test". It stops there, so I ran `--web` and `--config` separately:
        both ended "== partial run passed (not a full pass)".
        scripts/ios-test.sh: not needed (not named by the brief; not run)

Failures:
- TestAlertAnyTableFailureAnnouncesNothing/writing_baselines in internal/jobs/alerts_failure_test.go: expected no
  jobs, got one email and one push. The spec (Scan) says a failure to read or write either table announces
  nothing for that scan; CLAUDE.md's new bullet says the same. Cause: `notifyAlerts` (internal/jobs/workers.go)
  inserts the jobs before `db.WriteAlertBaselines`, whose error is only logged. Fix: write baselines first and
  return on error. Impact is small: the shows announced are correct ones, for artists already baselined.

Done when:
- Alert + baseline enqueues email and push, no alert none: TestAlertAnnouncesNewShowOnlyWithAnAlert, TestPickAlertThroughTheRealScan
- Alerts on with shows in a complete snapshot: TestAlertTurnedOnWithShowsAnnouncesOnlyTheNewOne. Before any scan: TestAlertTurnedOnBeforeAnyScanAnnouncesNothingFirst, TestPickAlertThroughTheRealScan
- Older pick covered / pick made during the scan not: TestAlertPickOlderThanCompleteSnapshotIsCovered, TestAlertPickMadeDuringTheScanIsNotCovered
- Incomplete scan: TestAlertIncompleteScanNotesAndBaselinesNothing; real quota-capped scan in TestPickAlertThroughTheRealScan
- New location or radius: TestAlertNewLocationOrRadiusAnnouncesNothingFirst. Channel on later, both ways: TestAlertChannelSwitchedOnLaterStartsFromNow
- Known show still in the digest: TestPickAlertThroughTheRealScan runs the real digest worker (the implementer's test checks only the filter)
- Error reading the known table: TestAlertKnownTableErrorAnnouncesNothing (met; the failure above is the spec's wider rule)
- `POST /picks/alerts`: TestPickAlertRoutes, TestPickAlertsCapAnswers409AndChangesNothing. `alerts` on GET and POST /picks, goldens: TestPickAlertRoutes, TestGoldenFixtures
- `?alerts=off` both or neither: TestPickAlertRoutes, TestRemovePickAndAlertIsAllOrNothing
- New pick clears the baseline: TestNewPickClearsBaselinePickingAgainDoesNot. Unsubscribe, account deletion: TestUnsubscribeAndAccountDeletionRemoveBothTables (see Notes)
- Migration and down: TestAlertMigrationBaselinesExistingSubscriptionsAndDownWorks. Janitor: TestJanitorKeepsAlertRowsWhileTheShowIsListed; its place in the worker checked by reading
- Comment fixes and docs: checked by reading. Full `scripts/test.sh` passes: NOT MET, the failure above

Tests added or changed:
- internal/jobs/alerts_failure_test.go: other table failures (known write and baseline read pass); neither channel on; two people
- internal/http/pick_alerts_scan_test.go: real scan worker, insert-only River, incomplete then complete then new show, digest
- internal/db/alert_migration_test.go: `?alerts=off` rollback; and the migration test, moved here from alert_known_test.go.
  It dropped tables in the database parallel packages share (the CF-B24 deadlock); now isolated, down/up twice, assertions kept

Beyond the brief: low. By reading, not tested: back at an earlier place, the old baseline still holds, so every
  show listed there meanwhile is announced at once. The spec's per-place rule says so; worth a decision.
Notes: unsubscribing leaves known rows for shows no longer in any of the person's snapshots (no artist column to
  match on). I found no wrong behaviour from it, and the janitor or account deletion removes them.

## Round 2 (after fix round 1)

Status: PASS
Checks: scripts/test.sh (full, final tree): 869 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
- Failure above fixed: `notifyAlerts` writes baselines before any insert and returns on error.
  TestAlertAnyTableFailureAnnouncesNothing passes, all three cases. Every "Done when" item is now met; proofs as above.
- Added TestAlertBaselineWriteOrderDelaysAndNeverLeaks (internal/jobs/alerts_failure_test.go): a failed baseline
  write delays the alert to the next scan; an incomplete scan still announces for a baselined artist; the scan that
  baselines an artist does not announce it.
- Runs this round: 1 temporary probe (failed on purpose, below), 1 narrowed jobs run (17 passed), 1 full run (passed).

Beyond the brief: test flake, `relation "users" does not exist` in TestSearchTicketmasterRefusalIsIncomplete. Low
(can turn CI or a full run red at random; no effect on the product). It predates this task.
- Cause: `statsTestPool` in internal/concerts/fallback_stats_test.go connects to the shared database and never calls
  `db.Migrate`. A full run (`fresh_db` in scripts/test.sh) and CI start from an empty database, so the package relies
  on another package having migrated it first. The test in fallback_state_test.go inserts into `users` and is
  fatal on error; it came with CF-B40 (a85bf9f). The two sibling summary tests pass even with no tables.
- Evidence: a temporary test (since removed) ran it against an empty `testdb.Empty` database and got the same error
  at fallback_state_test.go:99. The failed run's own log was overwritten, so its timing cannot be checked.
- Not this task: every test that runs a down file, or drops or renames an app table, was read. CF-B42a's (alert_migration_test.go,
  alerts_test.go, alerts_failure_test.go) use `testdb.Isolated`. The older ones use an isolated database or a private
  schema, except 0032's in remove_songkick_migration_test.go, which runs on the shared one and does not touch `users`.
- Suggested fix, not made: call `db.Migrate` in `statsTestPool`, as the other packages' pools do.

## Round 3 (after fix round 2)

Status: FAIL
Checks: scripts/test.sh (full, final tree): 876 tests passed, 1 failed, 1 skipped, last line "== checks failed at: go test".
        It stops there, so the web and deploy-config steps did not run this round.

Failure:
- TestTimedOutLookupIsNotCoveredByACompleteScan (new, internal/http/pick_alerts_timeout_test.go): expected no baseline
  after a timed-out lookup and no job from the first good scan; got `failed_artists` empty, one baseline, then an email and
  a push job for a show that was already listed. Spec "Covered" and CFI-7: the burst fix round 2 was meant to stop.
  Cause: internal/concerts/search.go, `searchOne`, the switch after `loadOrFetchTM`. The Ticketmaster client's own 10 s
  `http.Client.Timeout` satisfies `errors.Is(err, context.DeadlineExceeded)`, so it falls into the "ctx cleanup" case,
  which neither records the ID nor logs. The scan's context is alive, so the scan ends complete.
  Fix: treat it as cleanup only if `ctx.Err() != nil`; otherwise warn and `d.Failed.add(a.ID)`.
- Same area, by reading: a listing cut at `MaxEventPages` (over 1000 events) returns `complete = false` with no error, so it is
  not recorded as partial. Practically unreachable; recording whenever `!complete` in `loadOrFetchTM` covers it.

Fix round 2's items, all others met: 500 and failed-page lookups, bell after a failed lookup, pick seen in a genre feed, pick made
mid-scan, unpicked genre artist, 500 on a failed alert lookup (the seven tests in pick_alerts_coverage_test.go and the round 1
and 2 tests pass). Failed resolutions, `failed_artists` in the upsert and down file, both notes and the docs: checked by reading.
"Full scripts/test.sh passes" is NOT MET. The other "Done when" items stand as proven above.

Runs this round: 1 narrowed (the new test failed, 2 temporary probes passed, probes since removed), 1 full (failed as above).

Beyond the brief:
- Question: page size is 100 (`eventsPageSize`). One artist passing 100 listings near one place is unrealistic for a touring act:
  all music within 50 miles of New York was 3,654 events (events.go). It is possible for a nightly resident production, more so
  at a wide radius (the app allows 200 miles, the site 500). That is judgement; I did not query Ticketmaster.
  The effect is wider than that pick. Probe, two picks, both uncached, one with two pages: three scans in a row were
  incomplete, with no baselines for EITHER pick, so every bell without a baseline stays silent. "Every time" is slightly too
  strong: with the other pick cached its unused permit paid for page 2 and the scan completed. A lone such pick has no
  spare, and the 07:00 UTC nightly scan finds the 12 h cache expired. Unspent genre permits or warm profile artists also help.
  Low likelihood, silent when it happens; worth a follow-up task.
- Medium: a genre listing whose later page fails leaves the scan complete, so an unpicked artist seen on page 1 is baselined
  and its old show on page 2 is announced next scan (probe: 2 jobs). The spec's genre rule allows it as written ("has an act
  in what the scan found") but covers only a moving horizon, not a failed page. Needs a spec line, or skip `seen` that scan.
- Low, by reading: a profile artist Ticketmaster does not know is baselined even if the fallback chain was skipped (budget or gate),
  so shows the fallback finds on a later night are announced as new. The spec defines coverage by Ticketmaster alone.
- Low, by reading, older than this task (CF-30): a Spotify user with a bell on a profile artist who then picks that artist loses it.
  `mergeTargets` drops the profile entry, shows carry the `tm:` ID, and the Spotify-ID bell never matches again.

## Round 4 (after fix round 3)

Status: PASS
Checks: scripts/test.sh (full, final tree): 1085 tests passed, 0 failed, 1 skipped (TestJSONLDViability), last line
        "== all checks passed". The tree as handed over gave 1078 passed and the same last line. scripts/ios-test.sh: not needed.

Fix round 3's items:
- Merge: no conflict markers. Read against HEAD: nothing from CF-B43 to CF-B48 was removed except the notify step this task
  replaces, which keeps the canceled rule; send locks, moves, the digest's city union and the janitor's city keys are intact.
- Renumbered to 0036; every 0033 left outside work/ is CF-B43's; conventions say 0037. Up, down, up: TestAlertMigrationBaselines...
- Timeout rule: TestTimedOutLookupIsNotCoveredByACompleteScan (round 3's failure) passes unchanged; resolve path:
  TestSearchReportsATimedOutResolutionAsFailed.
- Merge tests: the four in internal/jobs/alerts_merge_test.go. canceled_test.go gained a baseline in setup, assertions unchanged (allowed).
- Earlier "Done when" items stand as proven above; all their tests pass, and the full run is now met.

Tests added:
- internal/jobs/alerts_merge_verify_test.go: a show found by home and a city is queued twice and sent once per channel; a replaced
  (`superseded_by`) show reaches nobody and is not recorded, the new date is sent. Real email and push workers.
- internal/http/pick_alerts_merge_test.go: the same rules through the real scan: a canceled Ticketmaster listing, then its
  return; an extra city's first and next scan. The stub in picks_scan_test.go can now send a status.
- internal/concerts/failed_targets_test.go: the scan's own deadline makes it incomplete and reports no target as failed.

Would they fail if the code were wrong? Eight one-line faults, each put into a scratch copy outside the repo (since deleted),
each caught: canceled skipped before noting; canceled queued; canceled noted on every channel; baselines ignoring the place;
timeout as cleanup in fetch, and in resolve; the scan's deadline counted as a failure; replaced rows returned to senders.

Failures: none
Beyond the brief:
- Low, by reading: a name resolution that times out used to make the scan incomplete, so it was retried. It is now a complete
  scan with the artist in `failed_artists`, as a 500 already was, and a high-score artist goes on to the fallback chain. This
  follows from the rule as briefed. If Ticketmaster stalls for a whole cold scan, the empty feed stands until it goes stale (6 h).
- Low, confirmed: a replaced show still in a scan's results is queued on every scan and dropped by the sender. Wasted jobs only.
- Not re-tested, out of scope by Peter's decision: the items round 3 listed.
Notes: none
