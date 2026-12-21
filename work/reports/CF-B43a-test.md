# CF-B43a test report

Status: FAIL
Checks: scripts/test.sh before my tests: 889 passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/test.sh final, with my tests: 892 passed, 4 failed, 1 skipped, last line "== checks failed at: go test"
        (web and deploy config did not run in the final one). scripts/ios-test.sh: not needed, not run

Done when:
- Status decode, cache without the field: proven by TestEventStatusDecodesEveryCodeTheSpecNames, TestEventStatusInTheCachedBlob
- Merge rule, event/act status: proven by TestMergeVotesMostAliveInEveryOrder, TestEventAndActStatus. Keys: TestStatusIsNotPartOfTheKeysOrTheBody
- Feed, saved, goldens: proven with no feed cache (TestFeedAndSavedListCarryStatusAndNothingInternal, golden show-status); NOT MET with it, failure 2
- Older answer never overwrites: NOT MET inside one scan, failure 1. The upsert guard itself is proven (TestUpsert*)
- Moved show, other people's saves, replaced keys: proven by TestMovedShow*, TestMoveNeverMixes*, TestSavingOrUnsavingAReplacedKey*
- Canceled in no digest, alert or push; returns: proven by the four tests in canceled_test.go
- Notice rules: NOT MET for "a repeat of the same change" when the show moved, failure 3. The rest proven by show_notices_test.go
- Already announced, repeat sweeps, HourlyAt, dead tokens: proven by show_notices_test.go
- Discover leaves out canceled shows: NOT MET when an older cached copy exists, failure 4
- Migration, old rows, janitor: proven by show_status_test.go and my TestPreviousReleaseWorksOverRowsWithStatus
- internal/concerts on an empty database: proven by the first full run (it starts from one)
- Email labels: proven by notice_test.go. Privacy page: checked by reading privacy.tsx, and typecheck and build in the first full run

Tests added (4 fail, listed below; the others pass):
- internal/concerts/status_freshness_test.go: failures 1 and 4; cached listings carry their fetch time
- internal/http/snapshot_cache_status_test.go: failure 2. internal/db/show_status_rollout_test.go: the old release's SQL, then down/up
- internal/jobs/show_notices_moved_test.go: failure 3; notice after a move, opt-out after queueing

Failures:
1. TestAnOlderListingOfTheSameEventDoesNotUndoANewerStatus: one event ID, normal at t0 and canceled at t2, merges to normal stamped t2, and overwrites a row stored canceled at t1. Happens when an artist and a genre listing (cached separately, 12h) hold the same event. Cause: Merger.Add votes across ages; the newest copy of an ID should be the one that votes. The spec's merge wording needs that sentence too.
2. TestCachedFeedShowsAChangeAnotherPersonsScanStored: the feed shows a canceled show as normal and a replaced date as live. Cause: SnapshotCache is keyed on the reader's own computed_at. See Notes.
3. TestAMovedShowWithTheSameStatusIsNotAnnouncedTwice: postponed, notified, then listed on another day still postponed: 2 emails and 2 pushes, want 1 each. Cause: MoveSaves leaves user_show_notices on the old key.
4. TestDiscoverIsNotFooledByAnOlderCopyOfACanceledEvent: canceled in the newest cache row, still shown from a 3-day-old one (rows are read for 7 days). Cause: FromCachedTicketmaster drops the canceled copy before merging.

Beyond the brief:
- Medium (probed): a fallback-only result takes as_of now, as the spec says, so it turns a stored canceled show back to normal.
- Low (probed): tm_event_ids is a union over time, so a withdrawn VIP listing's ID blocks a later move and the save stays on the old day.
- Low (probed): a show moved away and back reads "Rescheduled from" its own date. An old date first stored after the new one stays live until the new one is stored again.
- Low (read, not run): a show with no set time starts at midnight UTC, so a cancellation on the day gives no notice. An address that always fails is retried 3 times an hour for 48 hours.
Notes: SnapshotCache limit: yes, stale status and replaced rows reach a person, on the feed only, after another person's scan. Their own scan ends it (tested). Normally that is up to 6h after their last scan plus the rescan (about 5 min at most); up to midnight UTC while out of quota; longer if scans fail or they were away, on the first read back. A restart clears it. Email, push and the saved list do not use it.

## Round 2 (after fix round 1)

Status: FAIL
Checks, in the order I ran them:
- scripts/test.sh --go on db, http, concerts, jobs, new and related tests: failed; my new test in concerts did not compile (missing import, fixed)
- scripts/test.sh: 901 passed, 5 failed, 1 skipped, last line "== checks failed at: go test"
- scripts/test.sh --web and --config: each "== partial run passed (not a full pass)"
- scripts/test.sh, final: 901 passed, 5 failed, 1 skipped, last line "== checks failed at: go test"
The 5 are the 4 tests below, one of them counted again for its subtest. scripts/ios-test.sh: not needed, not run.

Round 1's four failing tests now pass, unchanged. Asked for this round:
- A scan that changes no status leaves other caches alone: proven for the same status in a newer answer, for new shows and for
  fallback-only answers; NOT MET for an older answer the guard rejects, failure 1
- Generation read before the rows: proven by TestAStatusStoredWhileAFeedIsBeingAssembledIsNotCachedOver (a change lands between
  the row read and the Put). concerts.go is the only path that uses the cache (read)
- Fallback-only row for a new show: proven by TestAFallbackOnlyShowNobodyHasStoredIsInsertedNormally
Done when, where round 1 said NOT MET:
- Older answer never overwrites within one scan: proven for a single merge; NOT MET across the scan's second merge, failure 3
- Feed with its cache: proven by TestCachedFeedShowsAChangeAnotherPersonsScanStored, except failure 2
- Notice after a move: proven in both directions by the two show_notices_moved*_test.go files
- Discover: proven by TestDiscoverIsNotFooledByAnOlderCopyOfACanceledEvent
The other items stand as in round 1; their tests pass in the final run.

Tests added: internal/db/show_generation_test.go, internal/http/snapshot_cache_generation_test.go,
internal/jobs/genre_merge_status_test.go, and one test in internal/concerts/status_fallback_test.go

Failures:
1. TestShowGenerationMovesOnlyWhenAStoredStatusChanges, TestAScanThatChangesNoStatusLeavesOtherPeoplesFeedsCached: an older answer the
   guard rejects moves the generation, so everyone's cache misses, again on every scan that carries that cached listing (up to 12h).
   Cause: statusWillChange compares statuses before the upsert and ignores as_of.
2. TestShowGenerationMovesWhenTheStatusIsStoredButALaterWriteFails: listed rows commit, the fallback rows' write fails, UpsertConcerts
   returns before the bump, and the retry sees no change. Cached feeds stay stale. Rare. Cause: two statements, bump only after both.
3. TestAStatusSurvivesTheMergeOfArtistAndGenreResults: artist listing (5h old) has SHOW normal and VIP canceled; genre listing (1h old) has
   SHOW canceled. Want canceled, got normal. Cause: mergeGenreResults merges already merged shows, and Merger.Add drops their per-ID
   votes, so VIP votes with the merged "normal". The stored row then reads normal, stamped with the newer time.

Beyond the brief:
- Low (read, not run): statusWillChange reads before the write, so of two scans storing one show at once, the later write can change the
  status without a bump. Deciding from what the upsert really changed, in its own statement, would cover this and failures 1 and 2.
- Low (read, not run): a new fallback-only row is stored with as_of now, as the spec says, so a Ticketmaster listing cached earlier is refused
  until a fresher one comes (up to 12h). The implementer's note that such a row cannot block one holds only for rows already stored.
Notes: none flaky. Round 1's "Medium" on fallback-only answers is fixed.

## Round 3 (after fix round 2, the last)

Status: PASS
Checks, every run I made, in order:
- scripts/test.sh, before my tests: 915 passed, 0 failed, 1 skipped, last line "== all checks passed"
- scripts/test.sh --go on db, concerts, jobs, narrowed to my new tests and a throwaway probe: 5 passed, 1 failed, last line
  "== checks failed at: go test ./internal/db ./internal/concerts ./internal/jobs -run ...". The failure is the probe, written to always
  fail so it prints its counts (see "Beyond the brief"). Probe deleted
- scripts/test.sh, final: 920 passed, 0 failed, 1 skipped, last line "== all checks passed"
scripts/ios-test.sh: not needed, not run. I did not repeat the implementer's mutation checks: I may not change that code.

Fix round 2, item by item:
- Round 2's four failing tests: pass
- Generation from what the write changed, one transaction, bump after commit: proven by TestShowGenerationMoves* (3) and my
  TestShowGenerationSeesWhatAConcurrentScanStored; the order commit, then bump: checked by reading db/concerts.go
- Merging merged shows: proven by TestAStatusSurvivesTheMerge... and my TestMergingInGroupsIsTheSameAsMergingOnce
- Blocker 1, a move is not news: proven by TestMovingAShowThatWasAlreadyPostponedIsNotAChange (saved after; older than 48 h),
  TestAChangeStillOwedIsSentOnceAfterTheShowMoves, and my tests for an unknown time and for a new day with an earlier time of its own
- Blocker 2, no backlog after deploy: proven by status_marker_test.go, TestACancellationFirstSeenOverAnOldRow..., and my
  TestAnOldRowAndAnOldCachedListingThenCanceledIsNotAnnounced (real sweep, email and push)
- Should fix: one lookup per batch, TestApplyMovesLooksUpCandidatesOncePerBatch; newer checked in the UPDATE,
  TestMoveSavesLeavesAnOldRowAloneWhenItsAnswerIsNewer; a replaced row coming back, TestShowGenerationMovesWhenAReplacedRowComesBack;
  CLAUDE.md and design.md: read, both state the two rules
- Note, the loop: read, only one rebuild of sendKeys is left. New fallback-only row, null as_of:
  TestAFallbackOnlyShowNobodyHasStoredIsInsertedNormally
Done when: the items round 2 called NOT MET are now met. The others stand as in rounds 1 and 2; their tests pass in the final run.

Tests added (all pass): internal/concerts/status_regroup_test.go, internal/db/show_generation_race_test.go,
internal/jobs/show_notices_first_learned_test.go (3 tests)
Failures: none

Beyond the brief:
- Low, new in this round (probed): UpsertConcerts locks the listed rows, then the fallback-only ones. Two scans that cross (each has as
  listed what the other has as fallback-only) deadlock: 149 errors in 150 forced rounds. It needs two such shows and the same moment, so
  rare; Postgres fails one, that scan's write returns the error and river repeats the scan. Nothing wrong is stored. Fix: lock the keys of
  both kinds in the one FOR UPDATE.
- Low (read, not run): a move also takes two locks, old row then new, and a scan storing both locks in key order. 150 probe rounds: no error.
- Low (read, not run): for up to 12 h after deploy, a canceled VIP listing beside a live listing cached before it labels the show canceled,
  because the unmarked listing does not vote (as the spec says). It is not announced, and corrects itself when the listing is fetched again.
Notes: none flaky. Two of my shell commands, reading a saved tool output under ~/.claude/projects, were refused by the permission check;
I did not retry them and read the same code in the repository instead. No check was affected.
