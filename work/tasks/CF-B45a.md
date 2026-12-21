# CF-B45a: Share a show: server page and site

Story: https://www.notion.so/438074d920fe81a08adecb414d1fa042 (part 1 of 2; app is CF-B45b)
Depends on: CF-B38b, CF-B43a (done)
Checks: scripts/test.sh

## Goal
Every show on the site can be shared as a concertfinder.app link that opens a public page about that show, signed
out, with nothing in it about the person who shared it.

## Context to read
- `docs/specs/share-page.md`: the contract. `docs/specs/show-status.md`: "Status of a show", "API", the label rules.
- `internal/concerts/{moved,events,dedup,discover}.go`, `internal/db/{concerts,show_status}.go`.
- `internal/http/{discover,unsubscribe}.go` (a public endpoint; a server-rendered page), `internal/http/app_store_link_test.go`,
  `cmd/server/main.go` (route order, limiters).
- `web/src/components/event-card.tsx`, `web/src/lib/{show-status,app-store}.ts`, `web/src/components/invite-request.tsx`.
- `CLAUDE.md`: "`GET /api/discover` is the one concert endpoint a stranger can call", the shared `concerts` row.

## What to build
The spec, all but the app's half. Update `docs/design.md` (route, column) and `CLAUDE.md`'s discover bullet, which says
discover is the only concert endpoint a stranger can call.

Left over from CF-B43:
- `event-card.tsx`: an act shows its own label also when its `rescheduled_from` differs from the event's.
- `web/src/lib/types.ts`, comment on `Event.status`: use the wording in `work/reports/CF-B43b-review.md`.
- Comments that say `TestScanCachedConcerts` uses the shared database (`CLAUDE.md`, `internal/testdb/testdb.go`, test files).

## Out of scope
The app. The app-site-association file. Share counts or analytics. A picture per show.

## Done when
Each by a named test unless it says by reading.
- [ ] A stored show renders: day, venue, artists, links, attribution, both ways in; a multi-artist bill lists each artist once.
- [ ] Every Open Graph and twitter tag, for one act, several, and a promoter's title.
- [ ] Artist, venue, title and link URL holding HTML, quotes and `javascript:` come out harmless, in the head too.
- [ ] Unknown key, malformed key, past show: 404 with the friendly page, not `index.html`.
- [ ] A canceled show has its label and no ticket button. A moved show redirects to the live one, once.
- [ ] A show only in discover's cached set renders.
- [ ] The body holds no artist ID, genre, reason, or the word Spotify, for a row a Spotify user's scan stored.
- [ ] No cookie is set, and the page is the same with and without a session.
- [ ] noindex in both places, cache headers, `HEAD`, and the 429.
- [ ] `event_key` is written by an upsert; the start-up fill handles old rows, runs twice harmlessly, and its failure does
  not stop the server. Migration up and down.
- [ ] Site: share button on every card with an accessible name naming the show; share, copy fallback, cancel and copy failure
  (by reading).
- [ ] The three leftovers. A full `scripts/test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator): paste a link into Messages and check the preview.

## Tests this task may change or remove
- Tests that build a `ConcertRow` may set the key. None removed.

## Invariants
- CFI-2, CFI-4, CFI-5: no Spotify data, no Ticketmaster call, nothing about a person. CFI-8: `EventKey` unchanged.
- CFI-10: a nullable column. CFI-11: no new setting; a failed fill never stops the start.

## Changes
- Fix round 1 (`work/reports/CF-B45a-test.md` and `work/reports/CF-B45a-review.md`). The spec is rewritten: read all of
  it again and build it as it now stands. It takes in S1 to S7 and the tester's failures. Also from the review:
  - The garbled comment in `internal/concerts/target_test.go`, the docs (`CLAUDE.md`, `docs/design.md`, the `ShowHandler`
    comment: whose names, the new column, 503, the slash), and the dead label code in `show.go`.
  - Tests for: the shared title (by reading); a stale "on sale" row beside a newer canceled one; a partly moved bill; a show moved
    twice; the title with and without a lineup, and unchanged by who is followed; a 40-act discover-only bill; the
    time with a one-name and a longer lineup; the fill's lock order, retry limit and cancelled wait; two requests in
    a row while discover's first load is failing.
- This task's own show tests may change where they assert stored artist names. The tester's stay.
- Fix round 2, the last (`work/reports/CF-B45a-test.md` "Round 2", `work/reports/CF-B45a-review.md` "Round 2"). The spec's "Whose
  names", "Finding the show", "Page" and "Share action" are amended again: build them as they stand. Work out the
  status, drop the rows the page may not use, then group once, so no rule is applied in two places. Also the review's
  items 2 and 3, its building notes, and a test for each new rule.
