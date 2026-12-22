# CF-B42d: Card and /subscribe bells for picks store the wrong ID; onboarding race

Story: https://www.notion.so/438074d920fe81de8bd8cf115cf57dc1 (a fix found while building the site part)
Depends on: CF-B42b (done)
Checks: scripts/test.sh

## Goal
A bell pressed on a concert card or on /subscribe for a `tm:` artist is the same alert as the one in Settings, on and off,
and bells already stored under the wrong ID start working without announcing old shows.

## Context to read
- `work/reports/CF-B42b-test.md`, "Beyond the brief": the bug. The site sends `encodeURIComponent("tm:X")` = `tm%3AX`, chi passes it
  through undecoded, and the row stored matches no act. Turning a bell off that way deletes nothing.
- `internal/http/subscribed_artists.go` (Post, Delete), `internal/http/pick_bell_route_test.go`.
- `web/src/hooks/use-concerts.ts` near line 356, `web/src/pages/subscribe.tsx` near 126 and 150.
- `docs/specs/pick-alerts.md`; `migrations/0036_alert_known.up.sql` (its backfill, its foreign key).
- `work/reports/CF-B42b-review.md`, the Should fix: the race in `web/src/pages/welcome.tsx`, `PicksStep.finish`.

## What to build
- **Server:** Post and Delete decode the path parameter once (`url.PathUnescape`), so both spellings mean the same artist; a bad
  escape is a 400. Length and empty checks apply to the decoded value. This is the fix that also covers pages already open and
  cached bundles. The site calls may stay as they are.
- **Migration 0037** repairs stored rows: for each `user_subscribed_artists` row whose ID starts with `tm%3A` (either case of the
  hex), insert the `tm:` row for the same user with the same name and time, on conflict do nothing, then delete the old row. Do not
  update the key in place: 0036's baselines reference it. Write no baseline for the repaired rows: the next covering scan notes
  what is listed and announces nothing, which is what we want. The down file does nothing and says why.
- **Onboarding race:** Continue cannot run while an artist is being added or removed, and artists cannot be added or removed while
  Continue is working.
- Docs: "the next is 0038" in `docs/conventions.md`.

## Out of scope
The iOS app (it sends a literal colon). Other routes. Spotify IDs, which are plain letters and digits.

## Done when
- [ ] By test: `POST /api/me/subscribed-artists/tm%3AX` stores `tm:X`, `GET /picks` then shows its alert on, and
  `DELETE .../tm%3AX` turns off an alert set through `tm:X`. A literal colon still works. Another person's row is untouched.
- [ ] By test: a malformed escape does not store anything and is a 400 (or is refused earlier by the router).
- [ ] By test: 0037 on a database with 0036 applied, holding a `tm%3A` row alone, one beside its `tm:` twin, a lower-case one
  and a Spotify one, with baselines: the result is one `tm:` row each, no `tm%3A` row or baseline left, the Spotify row and its
  baselines unchanged, and running it twice changes nothing.
- [ ] By test, through the real step: a repaired bell's first complete scan announces nothing; its next new show is announced.
- [ ] The race is closed, by reading. A full `scripts/test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator).

## Tests this task may change or remove
None.

## Invariants
- CFI-3: no field or route changes; the decoded ID is what clients always meant. CFI-5: scoped by `user_id`. CFI-7: a repaired bell
  is one the person pressed, and it announces nothing already listed. CFI-10: the migration works under the release before it.
