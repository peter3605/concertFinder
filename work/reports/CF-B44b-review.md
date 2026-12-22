# CF-B44b review report

Verdict: CHANGES
Summary: On-sale reminders ride the hourly sweep, off by default, with delivery shared with status notices. The query's people, places,
switches and time limits are right, and the tests are strong. One bug in how a moved show's ledger row acts on its old night.
Reviewed by reading; I ran no scripts and did not reproduce the findings.

Findings:
- [Blocker] internal/db/on_sale.go:82-86: a show that moved away keeps silencing its old night. `MoveSaves` sets `superseded_by` on the old
  row but leaves its `event_key` and its `on_sale` ledger row, and the `NOT EXISTS` matches `o.event_key` without looking at
  `superseded_by`. So: X is reminded, X moves to April, the venue books Z on X's old day, the person saves Z: Z's reminder is never
  sent, with no error, until the row is pruned after the show. The spec's "any row with the same `event_key`" allows it literally, but
  its reason is "two acts of one bill", and the goal is a reminder for each saved show; `db/shows.go:46` already leaves replaced rows out
  of a night. Fix: add `tm_event_ids` to `due` and make the second branch
  `o.event_key = d.event_key AND (o.superseded_by IS NULL OR o.tm_event_ids && d.tm_event_ids)`, so an act of the same Ticketmaster event
  that has not moved yet stays covered. The same condition belongs in `MoveSaves` (show_status.go:127-134), comparing `o` with the
  old row ($1), or a move off that night carries X's ledger row to an unrelated show; keep the `n.dedup_key = $1` branch as it is.
  Tests: (1) the X/Z case through `MoveSaves` gives Z one reminder; (2) two acts sharing an event ID, one reminded and moved, the other
  still on the old day: none; (3) Z then moves too: one reminder in all if not yet sent, no second if sent.
- [Should fix] internal/db/show_status.go:285 (`RecordShowNotices`), called from jobs/show_notices.go:176 and :205: the repeat both
  reports mention. A move that commits between the send's question and its record leaves the row on the old key only, so the new key is
  owed again (CFI-7, once per channel). The window is one SMTP or APNs round, so rare, but it closes cheaply. Fix: for `on_sale` keys,
  record in one transaction that first runs `SELECT dedup_key FROM concerts WHERE dedup_key = ANY($1) ORDER BY dedup_key FOR SHARE`,
  then inserts each key and, where `ResolveSuperseded(ctx, tx, key)` differs, that key too. Either the record waits for the move and
  sees the new key, or `MoveSaves`' UPDATE waits for the record and its later INSERT copies it. Leave status kinds as they are. Test: a
  fake sender that calls `MoveSaves` inside `Send`; the next sweep queues nothing.
- [Note] internal/ticketmaster/events.go:138-152: a presale with one odd field (its end, say) is left out whole, rather than kept with that
  field unknown. Safe, and the comment says so.
- [Note] internal/jobs/on_sale.go:29: each send lists everyone's places to answer for one person. Fine at today's size.
- [Note] Tester's zone question: the runtime image is `distroless/static-debian12`, which as far as I know ships zoneinfo. I did not
  inspect the pinned image; the first real reminder will show it.

Invariants checked: CFI-1, 2, 3, 4, 5, 6, 8, 10, 11, 12 hold. CFI-7: opt-ins, no backlog and record-after-send hold; "once" has the
narrow gap in the Should fix.

For the orchestrator:
- `docs/specs/on-sale.md`, "Once": say that a replaced row counts for its old night only for shows sharing a Ticketmaster event ID.
  The implementer should bring the reminders bullet in `CLAUDE.md` and the paragraph in `docs/design.md` into line with it.
- Status notices have the same record-during-a-move gap from CF-B43, and send without `WithSendLock`. Out of scope here; worth a story.

## Round 2

Verdict: PASS
Summary: Both round 1 findings are fixed as worded, with tests, and nothing outside the fix changed. Reviewed by reading; I ran no scripts and
rely on the tester's full run (1173 passed, "== all checks passed").

Earlier findings:
- [Blocker] fixed. on_sale.go:88-91 and show_status.go:131-141 use the same condition: a replaced row covers its old night only for shows
  sharing an event ID, and the row's own key always counts. A row with no event IDs reads as not sharing. All three cases I listed have tests.
- [Should fix] fixed. `RecordShowNotices` locks the `on_sale` rows `FOR SHARE` in key order, then resolves each key in a later statement, so it
  sees a move it waited for; a move that waits for it copies the new ledger row. Status kinds take the old path, and a test pins that.
- The three round 1 notes stand; none needs action.

Findings:
- [Note] internal/db/show_status.go:314-331: the tester's deadlock reading is right. It needs one send holding both the old and the new row
  while `MoveSaves` updates both, in the opposite key order. Postgres ends one side: if it is the record, one repeat; if the move, the
  save stays on the old row until a later scan makes the move. Too narrow to act on.
- [Note] The order "record first, move waits" has no test. It follows from the row locks, by reading.
- [Note] internal/db/show_status.go:128: `arrayoverlap()` is used because a test counts SQL text. The comment says so, and no index is lost: the
  condition only filters rows already joined by key.

Invariants checked: CFI-1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 12 all hold.

For the orchestrator:
- `CLAUDE.md`, `docs/design.md` and the spec agree with the code.
- Still worth a story each: the same record-during-a-move gap in status notices (CF-B43), and the clock-dependent db.TestScanCachedConcerts.
