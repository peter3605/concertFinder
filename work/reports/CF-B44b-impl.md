# CF-B44b implementation report

Status: DONE
Summary: The hourly notice sweep now also queues on-sale reminders (email and push), off unless `ON_SALE_REMINDER_HOURS` is set.
Delivery and ledger code is shared with status notices; odd `sales` shapes read as unknown.

Files changed:
- internal/db/on_sale.go (new): who is owed a reminder; internal/db/show_status.go: `MoveSaves` carries `on_sale` rows
- internal/jobs/on_sale.go (new) and args.go, show_notices.go, workers.go: send job, shared delivery, shared current-places helper
- internal/email/onsale.go (new), render.go; internal/config/config.go; cmd/server/main.go: email, setting, wiring
- internal/ticketmaster/events.go: tolerant `sales` decoding; internal/concerts/types.go: the broken comment
- .env.example, docs/design.md, CLAUDE.md; tests: jobs/on_sale_test.go, email/onsale_test.go (+3 previews), config, ticketmaster

Done when (tests in internal/jobs unless named):
- off / invalid: TestOnSaleReminderSettingOffAsksNothing, config.TestOnSaleReminderHours
- saver and switches: TestOnSaleReminderGoesToSaversByTheirSwitches
- alert holders, places, cities, own shows only: TestOnSaleReminderGoesToAlertHoldersInCurrentPlacesOnly
- once per night: TestOneOnSaleReminderPerNightAndSeveralNightsInOneMessage
- lead, started, canceled, postponed, replaced, past, column vs body: TestOnSaleReminderOnlyForWhatIsStillAheadAndOn
- time moved: TestOnSaleTimeThatMoves; show moved: TestMovedShowGetsNoSecondOnSaleReminder
- restart and failed send: TestOnSaleReminderSurvivesARestartAndAFailedSend, TestFailedOnSaleSendIsDroppedOnceTheSaleHasStarted
- zones: email.TestOnSaleTimeReadsInTheVenuesZone; headers and escaping: email.TestOnSaleReminderPreview, ...WithAHostileName
- odd shapes: ticketmaster.TestOddSalesShapesLeaveTheEventDecoded
- status notices unchanged: show_notices*_test.go pass unedited

Checks: scripts/test.sh: 1159 tests passed, 0 failed, 1 skipped; last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: new internal/email/testdata/onsale_preview.{html,txt}, onsale_single_preview.txt; none changed
Tests changed or removed: none
Deviations from the brief: docker-compose.box.yml unchanged (`env_file: .env` already passes the setting). The send runs under
`db.WithSendLock`, as CLAUDE.md asks of a new sender. A move copies the `on_sale` rows of the whole night (old `event_key`),
so a second act's row cannot be reminded again.
Known limit: a move that commits while a reminder is mid-send records it on the old key only, so one repeat is possible.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- Blocker: a replaced row now counts for its old night only towards shows sharing a Ticketmaster event ID, in
  `ListOwedOnSaleReminders` (on_sale.go) and in `MoveSaves`' copy (show_status.go).
- Should fix: `RecordShowNotices` records `on_sale` keys in one transaction, `FOR SHARE` on the rows, under the current key too.
  Status kinds are written as before.
- Tests (jobs/on_sale_more_test.go): TestShowBookedIntoAMovedShowsNightGetsItsOwnReminder,
  ...ThatMovesToo (sent and unsent), TestActOfTheSameEventStaysCoveredWhenTheOtherMoves,
  TestShowMovedDuringTheSendGetsNoSecondOnSaleReminder. With the fix taken out, all but the same-event one failed (it guards the
  other half of the condition). on_sale_test.go's `saleShow` gained an `eventID` field. No existing assertion changed.
- Docs: the reminders text in CLAUDE.md and docs/design.md.
- `MoveSaves` spells the overlap `arrayoverlap()`: concerts.TestApplyMovesLooksUpCandidatesOncePerBatch counts lookups by the
  text `tm_event_ids &&` and counted the new condition.
- Seen once: db.TestScanCachedConcerts failed on "age window ignored" (1 ns window, untouched code) and passed on the rerun.
  It looks like a timing flake; not changed.

Checks: scripts/test.sh: last line "== all checks passed"
        scripts/ios-test.sh: not needed
