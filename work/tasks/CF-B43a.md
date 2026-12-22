# CF-B43a: Show status and notices: server and email

Story: https://www.notion.so/438074d920fe818b8792f9378aeba9b7 (part 1 of 3; site CF-B43b, app CF-B43c)
Depends on: none
Checks: scripts/test.sh

## Goal
The server knows when Ticketmaster marks a show canceled, postponed or rescheduled, says so in the API and in
email, never announces a canceled show as new, and tells people who saved it once.

## Context to read
- `docs/specs/show-status.md` (all but "Site, app and email cards", whose email half applies) and
  `docs/decisions/0002-notices-about-a-saved-show.md`: the contract.
- `CLAUDE.md`: the sent ledger, the shared `concerts` row, "Deduplication", "Event grouping", scheduled jobs.
- `internal/ticketmaster/events.go`, `genres.go`; `internal/concerts/{search,dedup,types,events,artist_refs,genres,
  discover}.go`; `internal/db/{concerts,saved_concerts,digest,janitor}.go`; `internal/jobs/{workers,push,schedule}.go`;
  `internal/email/{render,digest}.go`; `internal/http/{concerts,saved_concerts}.go`; `cmd/server/main.go` job setup.

## What to build
The spec's sections from "Status of a show" to "Janitor", plus labels in the digest and alert emails (text and HTML).
No new setting, no new Ticketmaster call.

Also: `statsTestPool` in `internal/concerts/fallback_stats_test.go` must call `db.Migrate`, as other packages' pools do
(`work/reports/CF-B42a-test.md`, Round 2): the package can fail on an empty database.

Docs: `docs/design.md` (tables, fields, job), one constraint in `CLAUDE.md`, and the privacy page if its list of
what is stored needs the notice record.

CF-B42a is blocked with its code in a git stash. Do not touch the stash. Keep edits to `notifyAlerts`' predecessor
`enqueueNotifications` and to `searchOne` small, so the stash still applies.

## Out of scope
Site and app screens. On-sale times (CF-B44). Asking Ticketmaster about a single event. Changing who may be emailed.

## Done when
Each by a named test.
- [ ] Each documented code, `cancelled`, mixed case, an unknown value and no value decode as the spec says; a
  cached listing without the field reads as normal.
- [ ] Merge rule, in every order of listings; a listing from another source does not vote. Event and act status.
- [ ] `DedupKey` and `EventKey` do not change with status.
- [ ] Feed and saved responses and their golden fixtures carry `status`, absent when normal; `as_of` and event IDs
  appear nowhere.
- [ ] An older answer does not overwrite a newer row, status included; a row with no `as_of` is overwritten.
- [ ] A moved show moves each person's save with its `moved_from`, handles the new one being already saved, is not
  moved back by an older listing, and does not mix two artists on one festival ID or a partial ID match.
  Saving or unsaving the old key acts on the new one. Other people's saves are untouched.
- [ ] A canceled show is in none of digest, email alert, push, including when canceled between queueing and
  sending; it is not recorded as sent, and is announced if it returns to normal.
- [ ] The notice: one per channel to each saver whose switch is on, for canceled and for postponed; none for a
  digest-only person, a save made after the change, a change older than 48 hours, a past show, someone who
  unsaved, or a repeat of the same change; a failed send is retried by the next sweep; postponed then
  canceled gives two.
- [ ] A notice is sent though the show was already announced to that person on that channel.
- [ ] Two sweeps in a row, and a sweep after a restart, send once. `HourlyAt` is tested on an injected clock.
- [ ] A disabled or dead device token is handled as in `SendPushWorker`.
- [ ] Discover leaves out canceled shows.
- [ ] Migration up and down work; rows written without the new columns still work. Janitor step tested.
- [ ] `internal/concerts` passes on an empty database. A full `scripts/test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator).

## Tests this task may change or remove
- Golden fixtures may gain fields or a show with a status. Tests that build `ConcertRow` may set new fields.
- Email render expectations may gain labels for shows with a status only. `statsTestPool` as above. None removed.

## Invariants
- CFI-1: event data only in the shared row. CFI-3: fields only added. CFI-4: no new calls.
- CFI-5: moving saves never shows one person another's data. CFI-7: opted-in channels only, once, recorded after
  sending. CFI-8: key inputs unchanged. CFI-10: nullable or defaulted columns.

## Changes
- Fix round 1 (`work/reports/CF-B43a-test.md`): the four failing tests, against the amended spec ("Status of a show",
  "Storing a scan", "API"). Keep the tester's tests as they are.
  - Merge and discover: reduce copies of an event ID to the newest before voting or dropping.
  - A move copies notice rows only for the kind that equals the new row's current status. Test both directions:
    still postponed on the new day (no second notice); normal on the new day, then postponed (one more).
  - Snapshot cache: one server process holds it, so a process-wide generation number that stored status changes and
    moves bump, checked on read, is enough. Don't clear it on every scan, or it stops being a cache.
  - An answer without a Ticketmaster listing keeps the stored status, IDs and replaced state. Add a test: a canceled show
    that only the fallback finds stays canceled.
- Left as it is: the tester's other low findings.
- Accepted: a fallback-only answer also keeps the stored `as_of` (spec amended).
- Allowed: `noticeEnv.setStatus` in `internal/jobs/canceled_test.go` gives its row an event ID.
- Fix round 2, the last (`work/reports/CF-B43a-test.md`, "Round 2", and `work/reports/CF-B43a-review.md`). Read the amended
  "Storing a scan" again. Build, in this round:
  - The tester's four failing tests. The generation bump is decided from what the write changed (status or
    `superseded_by` on an existing row), in one transaction covering both upserts, bumped after commit, as the
    review describes; it replaces `statusWillChange`.
  - Merging already merged shows (artist with genre results) keeps their per-event votes, so the result is the same as
    merging the raw listings once.
  - Both review blockers, with every test each names. All four "Should fix". The second Note (the loop).
  - A fallback-only row that is new stores a null `as_of`, so a Ticketmaster listing of any age can fill it. Test it.
- Not in this round: a show moved to another room or a renamed venue on the same day (logged for Peter); the first Note.
- Accepted: a row from before this release that moves to a day listed as postponed or canceled gives one notice. The move
  is new, even if the status may not be.
- Allowed: the test changes named in "Fix round 2" of the implementation report.
