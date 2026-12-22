# CF-B44c: The next on-sale time on the site

Story: https://www.notion.so/438074d920fe81259f2dd1ea98beebf9 (part 3 of 4)
Depends on: CF-B44a (done)
Checks: scripts/test.sh

## Goal
A show's card on the site says when its tickets next go on sale, in the venue's time, until that moment passes.

## Context to read
- `docs/specs/on-sale.md`, "API" and "Site and app: the next one" (rules and words).
- `web/src/lib/show-status.ts`, `web/src/components/event-card.tsx`, `web/src/lib/types.ts`; wherever else an event is drawn (saved,
  signed-out discover).
- `web/src/pages/settings.tsx`: the sentence by the email alerts switch.

## What to build
- `Event.sales` as optional, and one small typed module beside `show-status.ts` that takes the event and "now" and returns the line or
  nothing. Bad or missing values give nothing, never an exception (an unknown time zone makes `Intl` throw: fall back to UTC, labelled).
- The line on every event card, in ordinary text that a screen reader reads with the card. The site has no separate detail page.
- It goes away, or changes to the next one, when its moment passes with the page open: one timer for the page, not one per card, and
  none when nothing is upcoming. Browsers fire timers over about 24.8 days at once: guard that.
- The sentence by the alerts switch in Settings also says that alerts include a reminder before tickets go on sale for shows they saved and
  artists they get alerts for. Reminders may not be turned on yet when this ships, so write "can include".
- The stale comment in `toggleAlert` (`work/reports/CF-B42d-review.md`, Should fix).

## Out of scope
The share page, the app, emails, the ticket button.

## Done when (the site has no test runner: by reading, plus typecheck and build)
- [ ] The earliest start later than now among public and presales; public on a tie; the words of the spec; nothing for canceled or postponed.
- [ ] The venue's zone with its short name; UTC labelled when missing or unknown; the year only when it is not this year (in that zone).
- [ ] The timer rules above. Nothing overflows at 320 px with an 80-character presale name.
- [ ] A full `scripts/test.sh` passes.

## Tests this task may change or remove
None.

## Invariants
CFI-3: `sales` optional. CFI-1/2: Ticketmaster text only.

## Changes
- Fix round 1 (`work/reports/CF-B44c-test.md`): give the two card grids (`concerts-list.tsx`, `discover.tsx`, and the saved list if it has its
  own) a `minmax(0, 1fr)` column, which also cures long event and artist names. Correct the comment above the sale line.
