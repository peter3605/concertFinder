# CF-B44c implementation report

Status: DONE
Summary: Event cards (feed, saved, discover) say when tickets next go on sale, in the venue's zone, until that moment passes.
The alerts sentence in Settings mentions the reminder, and the stale `toggleAlert` comment is fixed.

Files changed:
- web/src/lib/on-sale.ts (new): `nextSale(event, now)`, the wording, and the one page timer behind `useSaleLine`
- web/src/lib/types.ts (changed): `Sales`, optional `Event.sales`
- web/src/components/event-card.tsx (changed): the line, full card width, wrapping
- web/src/pages/settings.tsx (changed): "Alerts can include a reminder ..." by the email alerts switch
- web/src/components/picks-editor.tsx (changed): comment only (CF-B42d review)

Done when (no site test runner: by reading, plus typecheck and build; not seen in a browser):
- Earliest later than now, public on a tie, spec words, nothing if canceled or postponed: `nextSale`
- Venue zone and short name, UTC labelled when missing or unknown (`Intl` throw caught), year only if not this year there: `formatSaleTime`
- One timer, none when nothing is upcoming, delay capped at 2^31-1: `watch`/`schedule`/`flush`; it also looks again when the tab
  becomes visible, since timers do not count sleep. 80-character names wrap (`wrap-break-word`, outside the button column)
- Full run passes: below

Checks: scripts/test.sh: last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: none
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- `web/src/components/concerts-list.tsx` (feed and saved), `web/src/pages/discover.tsx`: the card grid is now `grid-cols-1`
  (`minmax(0, 1fr)`), so an unbroken presale name, event name or artist name no longer widens the card.
- `web/src/components/event-card.tsx`: corrected the comment above the sale line.
- Not re-measured in a browser; this is the grid fix the test report measured at 288 px.

Checks: scripts/test.sh: full run, last line "== all checks passed"
Tests changed or removed: none
Deviations from the brief: none
