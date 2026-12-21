# CF-B43b review report

Verdict: PASS (on the code as read at 13:34 on 2026-12-21; not ready to commit, see "Before committing")
Summary: The labels, the canceled card, the single ordered lock, the target lookup in `MoveSaves` and the three removals match the brief and
spec. Both "## Changes" items are in the tree. The change is small and adds nothing out of scope. Read only; I ran no checks.

Before committing:
- The tester's latest verdict is PASS, but it is for the tree before fix round 1: `event-card.tsx` and `concert_cache_test.go` changed after
  that report, while I was reviewing. The implementer's round 1 report (13:35:07) quotes "== all checks passed" on its final full run. The
  tester has not checked round 1 yet and must. If the code changes again, this review does not cover the new version.

Fix round 1, by reading:
- An act whose status differs from the event's shows its own label, and a matching act shows none (event-card.tsx, act list): done.
- `TestScanCachedConcerts` uses `testdb.Isolated`, in package `db_test` to avoid an import cycle; its assertions are unchanged: done.

Findings:
- [Should fix] web/src/lib/types.ts, `Event.status` comment: it says the event has a status only when its acts agree, "otherwise each act
  carries its own". Both are wrong: the server sends the most alive status of the acts (postponed plus canceled gives postponed), and
  acts always carry their own. Fix: "The most alive status among the acts, absent when any act is normal. An act that differs shows its
  own label." Keep it to a comment change.
- [Note] internal/db/concerts.go, `UpsertConcerts`: `FOR UPDATE` locks only rows that exist. Two scans that both insert the same two new
  shows, one as listed and the other as fallback-only in opposite ways, can still deadlock on the primary key. The crossing test creates
  its rows first, so it does not cover this. Rare; one scan fails, nothing wrong is stored and river retries. By reading, not run. The
  brief asked for exactly this lock, so no action here.
- [Note] internal/db/show_status.go, `MoveSaves`: the target is read in the transaction but not locked, so a move of the target that commits
  just after the read can still leave the saves on a replaced row. Much narrower than before, and what the brief asked for.
- [Note] event-card.tsx: a bill of more than four acts is collapsed, so a canceled act past the fourth has no visible label until "Show more".
- [Note] event-card.tsx, `formatDay`: older code formats the event's day in the viewer's time zone, while the new label uses the venue day.
  A viewer far from the venue can see a shifted show day beside a correct "Rescheduled from". Not this task's change.

Invariants checked: CFI-3 (no API change; unknown and missing values show nothing), CFI-5 (saves move by key and keep their owner), CFI-7
(notice query only loses an unread column; no rule changed), CFI-8 (keys untouched), CFI-10 and CFI-11 (no migration, no setting): all hold.
For the orchestrator:
- The review was started while the implementer was still in fix round 1. Start it after the tester's re-run, so it reads a final tree.
- CF-B43c already states the amended label rule, so the app and the site will agree.
