# CF-B44d: The next on-sale time in the app

Story: https://www.notion.so/438074d920fe81259f2dd1ea98beebf9 (part 4 of 4)
Depends on: CF-B44a, CF-B44c (done)
Checks: scripts/ios-test.sh

## Goal
A show in the app says when its tickets next go on sale, in the venue's time, on the card and in the detail, until that moment passes.

## Context to read
- `docs/specs/on-sale.md`, "API" and "Site and app: the next one". The site's twin: `web/src/lib/on-sale.ts`; match its rules and words.
- `ios/ConcertFinder/Core/Models/Models.swift` (`Event`, `ShowStatus`), `Features/Feed/EventCard.swift`,
  `Features/EventDetail/EventDetailView.swift`, `Features/Saved/SavedView.swift`, wherever a signed-out discover card is drawn.
- `CLAUDE.md`, "An optimistic control must read and write the same list": `EventStores.owner` and `labelled`. The line comes from the
  owner's event, but is hidden when the status settled by `labelled` is canceled or postponed.
- Fixture `ios/ConcertFinderTests/Fixtures/show-status.json` (carries `sales`). Files stored by an older build have no `sales`.
- `Features/Settings/SettingsView.swift`, the notifications footer.

## What to build
- `Event.sales`, optional, decoded leniently: a malformed value inside it means no line, never a feed that fails to decode.
- One pure function: event, status and now in, line and the moment it expires out. Fixed `en_US_POSIX`-style output matching the site, in the
  venue's zone with its short name ("EST", not "GMT-5"; where iOS has no short name, as the site shows). UTC labelled when missing or unknown.
- The line under the date on the card (feed, saved, discover) and in the detail header, inside the same VoiceOver element.
- It updates when its moment passes with the screen open, and when the app comes back to the front, without a timer per card and without
  a repeating one.
- The notifications footer says that alerts can include a reminder before tickets go on sale for shows they saved and artists they get
  alerts for; keep it true for the case without an email address too.

## Out of scope
The widget, the shared link, calendar, version and store text (CF-B48b). Cities (stashed). Feed loading or polling.

## Done when
Each by a named test with an injected now:
- [ ] The fixture decodes; no `sales`, null members and wrong types all decode with no line; an event round-trips through the disk feed.
- [ ] Earliest later start; public on a tie; presale with and without a name; a passed one gives way to the next, then nothing.
- [ ] Nothing for canceled and postponed, also when only another list knows that status.
- [ ] Zone: New York in winter and summer, Los Angeles, Phoenix; missing and unknown zones read UTC; another year adds the year; the phone's
  own zone and 24-hour setting change nothing.
- [ ] The next refresh moment is the line's own expiry, and nil when nothing is upcoming.
- [ ] Existing tests unchanged. A full `scripts/ios-test.sh` passes.

## Tests this task may change or remove
None.

## Invariants
CFI-3: works against a server without `sales`. CFI-1/2: Ticketmaster text only.
