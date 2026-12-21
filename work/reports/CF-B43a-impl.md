# CF-B43a implementation report

Status: DONE
Summary: The server reads Ticketmaster's show status, merges and stores it with an `as_of` guard, follows moved shows (saves move with `moved_from`), keeps canceled shows out of digest, alert, push and discover, and sends one notice per channel to people who saved a show that was canceled or postponed (hourly sweep, ledger written after the send). `status` and `rescheduled_from` are added to responses; emails show status labels and a new notice email.

Files changed:
- migrations/0033_show_status.{up,down}.sql (new): columns, GIN and partial indexes, `moved_from`, `user_show_notices`
- internal/ticketmaster/events.go: decode `dates.status.code`, `NormalizeStatus`, `AsOf` (json:"-")
- internal/concerts/{types,dedup,events,search,genres,discover}.go: status vote and merge, event and act status, as_of stamping, discover skips canceled
- internal/concerts/moved.go (new): `RowOf`, `isMoveOf`, `ApplyMoves`
- internal/db/{concerts,concert_cache,saved_concerts}.go, show_status.go (new): guarded upsert, superseded rows, `MoveSaves`, notice queries and janitor prune
- internal/jobs/{workers,push,args,schedule}.go, show_notices.go (new): canceled drop, `sendToDevices`, sweep and send workers, `HourlyAt`, janitor step
- internal/email/{render,notice}.go (new notice): labels, notice email
- internal/http/saved_concerts.go: `rescheduled_from` and "rescheduled" from the viewer's own save
- cmd/server/main.go: workers and `hourly_show_notices` (`HourlyAt(15)`)
- Tests (new): ticketmaster/status_test, concerts/{status,moved}_test, db/show_status_test, jobs/{show_notices,canceled}_test, email/notice_test, http/show_status_test; golden `show-status` case
- docs/design.md, CLAUDE.md (one constraint), web/src/pages/privacy.tsx (one bullet: notice record)

Done when:
- Status decode, cache without field: ticketmaster `TestEventStatusDecodesEveryCodeTheSpecNames`, `TestEventStatusInTheCachedBlob`, `TestNormalizeStatus`
- Merge in every order, other sources do not vote, event/act status: `TestMergeVotesMostAliveInEveryOrder`, `TestEventAndActStatus`
- Keys unchanged: `TestStatusIsNotPartOfTheKeysOrTheBody`
- Responses and goldens: `TestFeedAndSavedListCarryStatusAndNothingInternal`, `TestGoldenFixtures/show-status`
- Older answer never overwrites, no as_of overwritten: `TestUpsertNeverLetsAnOlderAnswerOverwriteANewerRow`, `TestUpsertOverwritesARowWithNoAsOf`, `TestUpsertStatusChangedAtMovesOnlyWhenAStatusAppears`
- Moved show cases: `TestMovedShowMovesEachPersonsSave`, `TestMovedShowIsNotMovedBackByAnOlderListing`, `TestMoveNeverMixesArtistsOrPartialIDs`, `TestSavingOrUnsavingAReplacedKeyActsOnTheRowItBecame`, `TestSavedListFollowsAMovedShowAndSaysSo`
- Canceled in no digest/alert/push, between queue and send, not recorded, announced on return: `TestDigestLeavesOutACanceledShowAndAnnouncesItIfItReturns`, `TestInstantAlertSkipsAShowCanceledBetweenQueueingAndSending`, `TestPushSkipsAShowCanceledBetweenQueueingAndSending`, `TestScanDoesNotQueueACanceledShowForAnAlert`
- Notice rules: `TestCanceledShowNoticeIsSentOnceOnEachChannelThatIsOn`, `TestPostponedNoticeSaysWhatToDo`, `TestNoticeGoesOnlyToWhoIsOwedOne`, `TestAFailedSendIsRetriedByTheNextSweep`, `TestPostponedThenCanceledGivesTwoNoticesButARepeatGivesOne`, `TestNoticeIsSentThoughTheShowWasAlreadyAnnounced`, `TestSeveralChangesAreOneMessage`
- Sweeps send once, restart, `HourlyAt`: same first test (repeat sweeps), `TestShowNoticeSendsAreUniquePerPersonAndChannel` (real river uniqueness), `TestHourlyAtIsAWallClockSchedule`
- Dead or disabled token: `TestNoticePushHandlesDeadAndFailingDevices`
- Discover: `TestDiscoverLeavesOutCanceledShows`
- Migration, old rows, janitor: `TestShowStatusMigrationDownThenUp`, `TestPruneShowNoticesKeepsNoticesWhoseShowRemains`, `TestListOwedShowNoticesTakesTheClockAsAnArgument`
- Email: `TestDigestAndAlertLabelAPostponedOrRescheduledShow`, `TestShowNoticePreview`
- `internal/concerts` on an empty DB: `statsTestPool` now calls `db.Migrate`; full run passes

Checks: scripts/test.sh: 889 passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: 112 passed, last line "== ios checks passed" (a new fixture file was added)
Migrations: 0033_show_status: adds the columns, indexes, `moved_from` and `user_show_notices`; down drops them all (BEGIN/COMMIT), tested down then up with old-style rows.
Golden files regenerated: ios/ConcertFinderTests/Fixtures/show-status.json (new); no existing fixture changed. Email previews: notice_preview.html/.txt and notice_single_preview.txt (new); existing previews unchanged.
Tests changed or removed: `statsTestPool` in internal/concerts/fallback_stats_test.go now migrates (the brief requires it). No test removed. `sendRound` was refactored into `sendToDevices` with its tests unchanged.
Deviations from the brief: none. Spec choices: a notice push for several shows puts "Changes to N shows you saved" in the title and the artist names in the body; event-level `rescheduled_from` is set only when all acts agree.
Questions for the orchestrator:
- Migration number clash: CF-B42a's stashed code also uses 0033 (`alert_known`); one needs renumbering when the stash returns. A persistent test DB may hold that one until the next full run resets it.
- Known limit: `SnapshotCache` can serve a stale status or replaced row until the next scan. During a rollout the old release's upsert leaves the new columns stale against `data`.
- Notice jobs are queued for any person with a channel switched on, even without a device; the worker then does nothing and the notice stays owed.

## Fix round 1

Status: DONE
Fixed (each against the tester's four failures, tester's tests unchanged):
- Merge and discover: `Concert.recordVote` keeps the newest answer per event ID (more alive on a tie), then the most alive across IDs; `FromCachedTicketmaster` takes the first (newest) copy of an event ID before the canceled check.
- Move: `db.MoveSaves` copies notice rows for savers of the old key only where `kind` equals the new row's status. Test both directions: tester's `TestAMovedShowWithTheSameStatusIsNotAnnouncedTwice` and my `TestAMovedShowThatIsNormalAgainIsAnnouncedWhenItIsPostponedAgain` (fails if the kind condition is dropped).
- Snapshot cache: `db.ShowGeneration` (atomic counter) bumped by `UpsertConcerts` when a stored status differs from the incoming and by `MoveSaves`; `SnapshotCache` entries carry the generation read before the rows, a read under another one misses. Not bumped per scan.
- Fallback-only answer: `ConcertRow.NoListing` (no event ID, set by `RowOf`) goes through `upsertUnlisted`, which writes body and date only, keeping the stored status (column and body), `status_changed_at`, IDs, `as_of` and `superseded_by`. New test `TestAFallbackOnlyAnswerKeepsStoredStatusIDsAndReplacement` (fails with NoListing off).
Files changed: internal/db/{concerts,show_status}.go, internal/concerts/{dedup,types,discover,moved}.go, internal/http/{snapshot_cache,concerts}.go; new tests internal/concerts/status_fallback_test.go, internal/jobs/show_notices_moved_kind_test.go; docs/design.md, CLAUDE.md.
Tests changed: `noticeEnv.setStatus` in internal/jobs/canceled_test.go now gives its row an event ID (it models a Ticketmaster answer; an ID-less row is now the fallback's and keeps its status).
Spec/behaviour note: as_of of a fallback-only row is kept as stored (not advanced to now), so it cannot block an older cached Ticketmaster listing; spec says "stay as stored" for the other four fields.
Checks: scripts/test.sh full: 898 passed, 0 failed, 1 skipped, last line "== all checks passed"; scripts/ios-test.sh: not needed. Golden files regenerated: none. Migrations: none new.

## Fix round 2

Status: DONE
Built (the tester's four failures, both review blockers, all four "Should fix", the loop Note, the fallback-only null `as_of`):
- Generation: `db.UpsertConcerts` runs both upserts in one transaction, reads the rows `FOR UPDATE` in key order, compares with `RETURNING`
  and bumps after commit only when `status` or `superseded_by` of an existing row really changed. `statusWillChange` is gone.
- Merge: `recordVote` folds a merged show's per-ID votes (`Merger.All` copies the map), so merging merged shows equals merging the raw listings once.
- Blocker 1: `MoveSaves` gives the new row the old `status_changed_at` when statuses are equal and the old time is earlier or null.
- Blocker 2: `ticketmaster.Event.StatusKnown` (set by `decodeEvents`, serialized, omitempty; `StatusRead()` also counts a listing that carries a status). An
  unmarked cached listing gets no `AsOf` and does not vote; `RowOf` stores a zero `AsOf` as null; over a row with null `as_of` the status is stored and
  `status_changed_at` is left alone. An answer with no time never counts as newer in `isMoveOf`.
- `ApplyMoves`: one `MoveCandidates` call per batch, each candidate decoded once. `MoveSaves` takes the new row's `as_of` and re-checks it in the UPDATE.
- A new fallback-only row stores null `as_of`. Docs: `CLAUDE.md` (one constraint extended), `docs/design.md`. Removed the first `sendKeys` rebuild in the digest worker.
Tests added: db/show_generation_moves_test.go, jobs/show_notices_move_time_test.go (3), concerts/status_marker_test.go (2), concerts/moved_batch_test.go
(counts candidate lookups through a pgx tracer), one in ticketmaster/status_test.go. Each fails when its fix is removed (checked by mutation: the MoveSaves guard,
the `StatusRead` condition in `stampAsOf`, the `as_of IS NOT NULL` condition on `status_changed_at`, the equal-status copy of `status_changed_at`). The
"owed change is sent once after a move" test guards against over-correcting; it passes with or without the fix.
Tests changed: `TestAFallbackOnlyShowNobodyHasStoredIsInsertedNormally` (concerts): now wants a null `as_of`, a listing a year old filling it, and
`status_changed_at` still null (brief's new rule, and the first-learned rule). Test helpers `listing`, `show` (concerts) and the event in `genre_merge_status_test.go`
set `StatusKnown: true`, as a decoded event does. No test removed.
Checks: scripts/test.sh full, last line "== all checks passed" (915 passed, 0 failed, 1 skipped); scripts/ios-test.sh: not needed. Migrations, golden files: none.
Neighbouring case not built (spec silent): a legacy old row (null `as_of`) moved to a new day that Ticketmaster lists postponed or canceled gives the new row
`status_changed_at = now()`, so the old row's savers get a notice for a status whose age we cannot know. Rare; left for the orchestrator.
Questions for the orchestrator: the neighbouring case above, whether to close it.
