# CF-B42a: Alerts for picks: server, and what counts as already known

Story: https://www.notion.so/438074d920fe81de8bd8cf115cf57dc1 (part 1 of 3; site CF-B42b, app CF-B42c)
Depends on: none
Checks: scripts/test.sh

## Goal
The API can turn alerts on for one pick or all of them, says which picks have them, and turning them on never
announces shows the person could already see.

## Context to read
- `docs/decisions/0001-what-an-alert-already-knows.md` and `docs/specs/pick-alerts.md` (all but "Site and
  app"): the contract.
- `CLAUDE.md`: "The already-sent ledger is keyed by channel", "Artist picks (CF-30)", "The shared `concerts`
  row holds no viewer's artist identity", "Partial scans must stay visible".
- `internal/jobs/workers.go`: `ScanConcertsWorker.Work`, `enqueueNotifications`, `LocationKey`, the janitor.
- `internal/db/subscribed_artists.go`, `artist_picks.go`, `digest.go`, `concert_snapshots.go`, `janitor.go`.
- `internal/http/subscribed_artists.go`, `artist_picks.go`, `golden_contract_test.go`.

## What to build
Everything in the spec's Tables, Turning an alert on, Scan, Routes and Janitor sections. No new settings, no
Ticketmaster calls.

Also the two comment-only "Should fix" items in `work/reports/CF-B40-review.md` (the `parseRetryAfter`
comments and the `Chain` comment with `.env.example` and "Tier A.1"). `CLAUDE.md`'s is already done.

Docs: `docs/design.md` (tables, routes, janitor), and in `CLAUDE.md` one constraint after the ledger bullet.

## Out of scope
The site and the app. Any opt-in changed by the server on its own. Searching for artists who are subscribed
but not picked. The digest. The Spotify path's scoring.

## Done when
Each by a named test; scan tests drive the real worker or `enqueueNotifications` with a stubbed River or an
equivalent already used in the package.
- [ ] A pick with an alert and a baseline: a new show enqueues one email and one push job for the channels
  that are on. The same pick without an alert enqueues none.
- [ ] Alerts turned on for a pick with shows in a complete snapshot: the next scan, finding the same shows
  plus one new one, announces only the new one.
- [ ] Alerts turned on straight after picking, before any scan: the first complete scan announces nothing,
  the next one's new show is announced.
- [ ] A pick older than a complete snapshot that lists no show by it: its first new show is announced. A
  pick made during that scan (inside the 5 minutes) is not treated as covered.
- [ ] An incomplete scan announces nothing for an artist with no baseline and writes none.
- [ ] A new location, or the same one with another radius, announces nothing on its first complete scan.
- [ ] Email on and push off for a while, then push on: no push for shows found meanwhile, one for the next
  new show. The reverse too.
- [ ] A show noted as known still appears in the weekly digest as new.
- [ ] A database error reading the known table announces nothing.
- [ ] `POST /picks/alerts` on and off; the cap case answers 409 and changes nothing; a missing `enabled` and
  a bad body are 400; no session is 401; another person's picks and alerts are untouched.
- [ ] `GET /picks` and `POST /picks` carry `alerts`, in the golden fixtures too if picks have one (add one if
  not).
- [ ] `DELETE /picks/{id}?alerts=off` removes both or neither; without the parameter the alert stays.
- [ ] A new pick clears an existing baseline for its ID; picking it again does not.
- [ ] Unsubscribing and account deletion remove the rows in both tables.
- [ ] The migration writes baselines for existing subscriptions, by test, and its down file works.
- [ ] The janitor keeps known and old sent rows while the show is in `concerts`, and removes them after.
- [ ] Both comment fixes and the docs are done. A full `scripts/test.sh` passes.

## After merge (Peter)
None for this part; the site and app parts list theirs.

## Tests this task may change or remove
- Existing tests that expect an alert from a subscription with no baseline may insert one in their setup.
  List each. Their assertions stay.
- Janitor tests for `user_digest_sent` may add a `concerts` row or its absence to match the new rule.
None removed.

## Invariants
- CFI-1: only IDs, dedup keys and times are stored; nothing else from Spotify.
- CFI-3: fields and routes are only added; `DELETE /picks/{id}` without the parameter is unchanged.
- CFI-5: every query is scoped by `user_id`. CFI-7: nothing is on by default, one notice per channel, and
  the sent ledger is still written after sending.
- CFI-10: the previous release ignores both tables; a subscription it adds has no baseline and gets one at the
  next scan.

## Changes
- Fix round 1 (`work/reports/CF-B42a-test.md`): in `notifyAlerts`, write the baselines before inserting any job,
  and insert nothing if that write fails. The job set is still decided from the baselines as read at the start of
  the step, so writing them first must not make an uncovered artist's shows announceable in the same scan.
- Decided: returning to an earlier place announces what was added there meanwhile (decision 0001). No change.
- The tester's move of the migration test to its own database is accepted.
- Fix round 2 (`work/reports/CF-B42a-review.md`). The spec was wrong on what counts as covered and has been amended:
  read its "Covered", "Turning an alert on" and "Scan" sections again. Build that, with:
  - `Search` reporting failed and partial target IDs through a goroutine-safe per-scan collector on `SearchDeps`;
    resolution failures count, a refused permit already makes the scan incomplete.
  - `failed_artists` added in 0033 (unshipped), written on every snapshot upsert, dropped in the down file.
  - `POST /picks`: a failed alert lookup is logged with the user ID and answers 500.
  - Both notes: the test comment and the bare block.
  - Tests, through the real worker: Ticketmaster answers 500 for a pick with a bell, then recovers: no job from the
    first good scan, one for the next new show; the same for a listing whose later page fails. A bell turned on after
    such a snapshot writes no baseline. A pick already seen in a genre feed, bell turned on: its later show found by
    the first full scan is not announced. A pick made during a scan whose genre listing holds it gets no baseline
    from that scan. An unpicked artist seen only in a genre listing still gets one.
  - Correct `docs/design.md` and the `CLAUDE.md` bullet where they describe coverage.

- Fix round 3, the last (Peter allowed it 2026-12-21, for the timeout rule only). The work was stashed at e0d0df4 and has been
  applied on top of CF-B43 to CF-B48; some files hold conflict markers. Do, in this order:
  1. **Merge.** Resolve every conflict, keeping both sides' behaviour: `rg -n '^(<<<<<<<|=======|>>>>>>>)'` must find none. Read
     `docs/specs/show-status.md`, `docs/specs/cities.md` ("Scans and jobs") and the two "With ..." paragraphs now in
     `docs/specs/pick-alerts.md`, "Scan". Check files that merged cleanly too: anything CF-B43/B47 added that reads or
     writes snapshots, subscriptions or the notify step must still agree with this task.
  2. **Renumber** the migration to 0036, both files, and every mention of 0033 that means this one (comments, tests, docs).
     CF-B43's 0033 stays. Set "the next is" in `docs/conventions.md` to 0037.
  3. **The timeout rule.** In `searchOne`, an error is the scan's own cleanup only when `ctx.Err() != nil`. Any other failed
     resolve or fetch, a client timeout included, logs and records the target as failed.
     `TestTimedOutLookupIsNotCoveredByACompleteScan` passes unchanged.
  4. **Tests for the merge**, through the real step: a canceled show by a baselined artist gives no job and is announced when it
     returns to normal; one seen before the baseline is noted and not announced on return; a new extra city's first complete
     scan announces nothing and its next new show is announced.
  Not in this round (Peter's scope): the genre listing whose later page fails, listings cut at a page cap, and the two
  notes under "Beyond the brief" in the test report. The orchestrator logs them.
