# CF-B44c test report

Status: FAIL
Checks: scripts/test.sh: full run, last line "== all checks passed"
        scripts/ios-test.sh: not needed

The site has no test runner. I ran the real `on-sale.ts` from a scratch script (27 cases, clock set per case, process in
Asia/Tokyo) and mounted the real `EventCard` with the built CSS in headless Chrome. Both are deleted; nothing is left in the repo.

Done when:
- Earliest start, public on a tie, words, nothing for canceled or postponed: checked by script. Includes unsorted presales, no name,
  a start exactly now (nothing) and 1 ms ahead, null and malformed values (nothing, no exception)
- Venue's zone, UTC fallback, year: checked by script. Includes missing, unknown and non-string zones, a clock change, midnight,
  and New Year's Eve in Los Angeles in both directions
- Timer rules: checked in Chrome. No timer with no sale; one timer for 3 far cards, delay 2147483647; none after unmount; a presale
  line changed to the public sale and then went, with the page open. The look again on tab return: by reading only
- Nothing overflows at 320 px with an 80-character presale name: NOT MET, see Failures
- Full `scripts/test.sh`: passes
- Also read: `sales` is optional (CFI-3); the Settings sentence says "can include"; the `toggleAlert` comment is the one the review asked for

Tests added: none (no site test runner; no Go or iOS change to cover)

Failures:
- web/src/components/event-card.tsx, the sale line: with an 80-character presale name that has no spaces ("W" x 80), expected the card
  to stay 288 px wide (320 px less the page padding), got 1117 px. Likely cause: `wrap-break-word` does not lower min-content width,
  and both lists that hold cards are `grid gap-3` with an auto column (concerts-list.tsx:134, discover.tsx:74), so the column grows
  to the word. In a flex column or plain block it does wrap, so the comment above the line is wrong for the real pages.
  A name with spaces (82 characters) and a single 30-letter word both stay at 288 px.
  Either fix measured 288 px: `overflow-wrap: anywhere` on the line, or `minmax(0, 1fr)` as the column of the two grids.

Beyond the brief:
- Moderate, there before this change: the same grids let a long `event.name` or artist name widen the card, because `truncate` never
  gets a limit: a 165-character event name gave 1213 px in 288, an 80-character one-word artist 1450 px. This can happen with ordinary
  event names on a phone. The grid column fix above cures these and the failure together (measured: all 288 px).
Notes: widths were measured in a 288 px box, not on a phone. Colors and dark mode still need a look after merging.

## Round 2

Status: PASS
Checks: scripts/test.sh: full run, 1173 passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

- Overflow at 320 px: MET. I loaded the real pages from the built site (feed, saved, signed-out login with discover) in headless Chrome,
  in a 320 px frame with made-up API answers. Every card is 288 px and every sale line 246 px, wrapped, with nothing past a card's edge:
  "W" x 80 presale on one-act and three-act cards, an 80-character name with spaces, a 171-character event name, a "W" x 80 artist, a
  "W" x 80 venue. Control: with the `grid-cols-1` rule removed from the CSS, the feed and saved cards grow to 1530 px.
- The comment above the sale line now matches what happens. An unknown zone showed as UTC on the page.
- Other items: `on-sale.ts` has not changed since round 1 (file time), so the round 1 checks stand; not run again.

Tests added: none (no site test runner). Scratch files were outside the repo.
Failures: none
Beyond the brief:
- Minor, there before this change (`layout.tsx`, not touched): signed in at 320 px, the phone nav is wider than the screen ("Settings"
  ends at 366 px), so the page scrolls sideways by 46 px. Not caused by cards or the sale line.
Notes: seen in dark mode only, not on a phone; light mode still needs a look after merging.
