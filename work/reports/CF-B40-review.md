# CF-B40 review report

Verdict: PASS
Summary: Songkick's client, gate, ledger source, caps, settings and log fields are gone, and stored links
keep their constant, priority and labels. Ticketmaster charging is untouched. Fix round 1's three items are
done. What is left is comments that still describe several clients or tiers where there is now one.
I read the whole diff and did not rerun the checks; the tester's last full run (840 passed) covers the final tree.

Findings:
- [Should fix] CLAUDE.md:775, internal/fallback/http.go:198 and :206, internal/fallback/retryafter_test.go:11:
  `parseRetryAfter` has one caller left, `mbSleepBackoff` in musicbrainz.go; Brave does not use it. The text
  says "one copy for MusicBrainz and the other clients in that package", "for every client in this package"
  and "the two clients here cap at different values". Fix: CLAUDE.md, "(used by MusicBrainz)"; http.go, "for
  MusicBrainz, the one client here that reads it" and "the caller's job (`mbMaxRetryAfter`)"; the test, "The
  clients in this package used to read".
- [Should fix] internal/fallback/fallback.go:23-25: the `Chain` comment says "Any tier returning ≥1 concert
  short-circuits later tiers. Errors from one tier ... don't halt the chain", but there is one path and no
  later tier; its first line is also unwrapped. Fix: "Chain runs the fallback (§5.4): resolve the artist's
  official URL, then read that site for JSON-LD events. A failed lookup is logged and yields no concerts."
  Same edit: `.env.example:86` "Tier A/B fallbacks" becomes "the fallback chain", and fallback.go:67 drops
  "Tier A.1 for".
- [Note] Unwrapped or ragged comment lines left by the edits: cmd/server/main.go:362, internal/jobs/workers.go:257-260,
  internal/rate/taken_test.go:10, internal/fallback/fetch_guard_test.go:181.
- [Note] `rate.AllowN` now has no caller outside its package. The brief keeps it, and CLAUDE.md names it as
  the tool for a multi-request lookup.
- [Note] internal/fallback/doc.go:13 and docs/design.md §5.4.2 still say `BRAVE_SEARCH_API_KEY` selects Brave.
  CLAUDE.md and main.go say it is inert. This predates the task, and Brave is out of scope.
- [Note] docs/checklists/after-merge.md:11 and :39 both ask for the SSM parameter to be deleted.

Invariants checked: CFI-3 (no response field changed; the `songkick` link value still decodes), CFI-4 (a refusal
is still incomplete with a retry time, and a refused artist does not escalate), CFI-6 (the only key in the diff
is a test placeholder), CFI-8 (`DedupKey` and `EventKey` untouched), CFI-10 (two deletes of retired daily
counters, which the brief asks for; no schema change, so the previous release runs on it; the down file is a
valid no-op), CFI-11 (leftover variables are ignored, by test), CFI-12 (stubbed transports only): all hold

For the orchestrator: two Should fix findings are under the limit of three, so this passes. Both are
comment-only and can go in before the commit or with CF-B41. The Brave text needs a decision or a small
story of its own.
