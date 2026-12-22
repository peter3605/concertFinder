# CF-B44c review report

Verdict: PASS
Summary: Cards in the feed, saved list and signed-out discover show the next on-sale time, from one small typed module with one
page timer. It matches the spec's rules and words. No blockers and nothing that should be fixed first.
I read the code and did not run the scripts again; the test report quotes a full passing run.

Findings:
- [Note] web/src/lib/on-sale.ts:46 (`formatSaleTime`): builds an `Intl.DateTimeFormat` on every render of a card with an upcoming
  sale. It is not worth a cache now; if a long feed ever feels slow while typing or polling, keep one formatter per zone.
- [Note] web/src/lib/on-sale.ts, `visibilitychange`: the look again when the tab returns was checked by reading only, by the
  tester and by me. The logic is right: `flush` drops what is due, redraws those cards and sets the timer again.
- [Note] web/src/pages/settings.tsx:137: the sentence says "artists you get alerts for" right after "an artist you subscribed to".
  They are the same thing in two wordings. The brief gives the second one, so no change is asked for.

Checked by reading:
- Next sale: strict `t > now` and `t < at` with the public start offered first gives the earliest, public on a tie. A malformed
  date is NaN and fails both. Canceled and postponed return nothing. Field names match the server's JSON (`internal/concerts/sales.go`).
- Zone: an unknown zone's exception is caught and falls to UTC, labelled. The year is compared in the venue's zone.
- Timer: a moment that passes between render and effect gets a zero delay; an early or capped firing finds nothing due and sets
  itself again; unmounting removes the card's entry, and the last one leaves no timer. The hook sits before the card's early return.
- Every use of `EventCard` is inside one of the two grids that changed. The saved list uses `ConcertsList`, so it has the fix.
- The line is plain text escaped by React, in the card's reading order. The ticket button is unchanged.
- The `toggleAlert` comment is the one the CF-B42d review asked for. No unreported deviation, nothing out of scope.

Invariants checked: CFI-1, CFI-2, CFI-3, CFI-7, CFI-11 all hold
For the orchestrator: the tester found an older fault outside this task: at 320 px, signed in, the phone nav (`layout.tsx`) is
46 px wider than the screen. It may deserve its own story. `CLAUDE.md` stays true as it is.
