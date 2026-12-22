# CF-B44b test report

Status: PASS
Checks: scripts/test.sh: 1164 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        (before my tests: 1159 passed, same last line)
        scripts/ios-test.sh: not needed

Done when (tests in internal/jobs unless named):
- Setting unset/0 asks nothing; invalid stops startup: TestOnSaleReminderSettingOffAsksNothing (no pool, so a query would panic),
  config.TestOnSaleReminderHours. Starting with it unset: that test, plus reading `cmd/server/main.go`; the server was not run
- Saver, by switches, no address: TestOnSaleReminderGoesToSaversByTheirSwitches
- Alert holder, bystander, left place, second city: TestOnSaleReminderGoesToAlertHoldersInCurrentPlacesOnly; a saved home:
  TestOnSaleReminderUsesTheHomeAPersonSaved (new)
- Saved and alerted, two acts, act appearing later: TestOneOnSaleReminderPerNightAndSeveralNightsInOneMessage
- Too early, started, canceled, postponed, replaced, past; column vs body: TestOnSaleReminderOnlyForWhatIsStillAheadAndOn
- On-sale time moved before and after sending: TestOnSaleTimeThatMoves
- Show moved to another day: TestMovedShowGetsNoSecondOnSaleReminder; through `ApplyMoves`:
  TestShowMovedByAScanGetsNoSecondOnSaleReminder (new)
- Restart, failed send, on-sale passed by the retry: TestOnSaleReminderSurvivesARestartAndAFailedSend,
  TestFailedOnSaleSendIsDroppedOnceTheSaleHasStarted
- Venue's zone, day line, both halves of the year, no/unknown zone: email.TestOnSaleTimeReadsInTheVenuesZone
- Unsubscribe link and headers, escaping, subject: email.TestOnSaleReminderPreview, email.TestOnSaleReminderWithAHostileName
- Never another's shows: the alert-holders test above (reads both recipients' mail), and the per-user query
- Odd `sales` shapes: ticketmaster.TestOddSalesShapesLeaveTheEventDecoded
- Status notices: no existing test file changed (git diff), and they pass in the full run

Tests added:
- internal/jobs/on_sale_more_test.go: a saved home; `user_digest_sent` left alone; switch, save, bell or status changed between
  queuing and sending; four sends at once give one email; a move made by `ApplyMoves`
- internal/email/onsale_dst_test.go: both 1:30 AMs when clocks go back, and the spring change

Failures: none

Beyond the brief:
- Low: the repeat the implementer reports (a move committing while a reminder is mid-send) is real by reading: the ledger row lands on
  the old key only, and `MoveSaves` has already copied. Not reproduced; needs that exact overlap, costs one duplicate.
- Low: zone names in production depend on the base image's zoneinfo (no `time/tzdata` import). I did not check the image; if it were
  missing, times would read as UTC, labelled UTC. Peter can confirm on the first real reminder.
Notes: `docker-compose.box.yml` passes the setting by `env_file: .env`, read, not run. No mutation runs: non-test code is off limits.

## Round 2

Status: PASS
Checks: scripts/test.sh: 1173 tests passed, 0 failed, 1 skipped, last line "== all checks passed" (also passed before my tests)
        scripts/ios-test.sh: not needed

The fixes (tests in internal/jobs/on_sale_more_test.go):
- Blocker, another show on a moved show's old night gets its own reminder: TestShowBookedIntoAMovedShowsNightGetsItsOwnReminder;
  and if it moves too, sent or unsent: ...ThatMovesToo. Acts of the same event stay covered:
  TestActOfTheSameEventStaysCoveredWhenTheOtherMoves, TestActsOfOneEventMovedToDifferentDaysAreRemindedOnce (new; the copy in `MoveSaves`)
- Should fix, a move during the send: TestShowMovedDuringTheSendGetsNoSecondOnSaleReminder (move committed before the record);
  TestRecordingAnOnSaleReminderWaitsForAMoveUnderWay (new; move not yet committed, so it needs the `FOR SHARE`)
- Status kinds recorded as before: TestStatusNoticeIsStillRecordedUnderItsOwnKeyOnly (new); show_notices tests unedited and passing
- Every other "Done when" item: same tests as round 1, still passing. CLAUDE.md, design.md and the spec agree with the code.

Failures: none in the final run. My first run with the new tests stopped at go vet (a helper name of mine clashed); renamed.

db.TestScanCachedConcerts: timing in the test, not a bug (by reading; not reproduced). `fetched_at` is the database container's `now()`,
the cutoff is Go's `time.Now()` less 1 ns, so a container clock slightly ahead of the Mac's fails it. Real windows are hours or
days. Fix when convenient: age the rows with an UPDATE, or use a negative window. Neither file is touched by this task.

Beyond the brief:
- Low, by reading, not reproduced: `RecordShowNotices` locks its rows in key order, `MoveSaves` updates the old row and then, when both rows
  hold the same status (rescheduled), the new one. If one send covers both rows during that move, they could deadlock; Postgres would
  cancel one, and if it is the record, that reminder repeats. Needs a very exact overlap.
Notes: the case where the record goes first and the move waits is checked by reading only. The implementer's claim that the new tests fail
without the fix was not re-run (non-test code is off limits); I read each against the old conditions and agree.
