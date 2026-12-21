# CF-B43b: Show status: site, and server cleanup from part 1

Story: https://www.notion.so/438074d920fe818b8792f9378aeba9b7 (part 2 of 3; app is CF-B43c)
Depends on: CF-B43a (done)
Checks: scripts/test.sh

## Goal
The site says when a show is canceled, postponed or rescheduled, and four small server findings from part 1 are fixed.

## Context to read
- `docs/specs/show-status.md`: "API" and "Site, app and email cards"; "Storing a scan" for the server items.
- `web/src/components/event-card.tsx`, `web/src/lib/types.ts`, `web/src/pages/{concerts,saved,discover}.tsx`.
- `work/reports/CF-B43a-review.md` (final section) and `CF-B43a-test.md` (Round 3): the server items.
- `internal/db/{concerts,show_status}.go`, `internal/concerts/moved.go`.

## What to build
Site, per the spec:
- `Event` and `Act` gain `status` and `rescheduled_from`. An unknown value shows nothing.
- One label component: "Canceled", "Postponed", "Rescheduled", or "Rescheduled from Mar 4" (a venue day: format it
  without shifting it through the viewer's time zone). On the event when the event has one; else on the act.
- Canceled event: no ticket buttons. Each link is a plain text link, "Event page", named by its source when there
  are several. On a mixed event the ticket buttons stay.
- A canceled show can still be saved and unsaved.

Server:
- `UpsertConcerts` locks listed and fallback-only keys in one ordered `FOR UPDATE`, so two scans can't deadlock.
- `MoveSaves` resolves the target with `ResolveSuperseded` inside its transaction, and does nothing if that is the
  old key.
- Remove the unused `now` of `RowOf`, `exceptKey` of `MoveCandidates`, and `OwedNotice.ArtistRef`.

## Out of scope
The app. Email. Any rule change on what is announced.

## Done when
- [ ] Each status, a mixed event, `rescheduled_from`, and an unknown status render as the spec says, on feed, saved and
  discover (by reading; the site has no test runner). The label has text, not only color.
- [ ] A canceled event has no ticket button.
- [ ] A test runs two upserts at once whose listed and fallback-only keys cross, repeatedly, without an error.
- [ ] A test: a move onto a replaced row lands on the live one, and one that resolves to the old key changes nothing.
- [ ] The three leftovers are gone. A full `scripts/test.sh` passes.

## After merge (Peter)
Already in `docs/checklists/after-merge.md` (one real event of each kind).

## Tests this task may change or remove
- Callers of the three changed signatures. None removed.

## Invariants
- CFI-3: no API change. CFI-5: a moved save stays with its person. CFI-7 and CFI-8: unchanged.

## Changes
- Fix round 1 (from `work/reports/CF-B43b-test.md`; both are gaps in the brief):
  - Site: an act whose status differs from the event's shows its own label (spec amended). An act that matches the event
    shows none.
  - `TestScanCachedConcerts` moves to `testdb.Isolated`: rows that other packages' tests write to the shared database
    break it at random. Its assertions stay.
