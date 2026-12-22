# CF-B45b review report

Verdict: PASS
Summary: A small, well-placed change. `ShowShare` in `Core/Share/` builds `<base>/shows/<event_key>` and the title from the
event alone. `ShowShareLink` wraps `ShareLink`, with no message and a text-only preview. It is on the detail toolbar and
in context menus on `EventCard` (feed, Found so far, FirstRunView's discover list) and `SavedCard`. The base comes from
`container.baseURL` through one environment value. Both CF-B43c comments now use the wording the review asked for. No
API, server or migration change.

Findings:
- [Note] ios/ConcertFinder/Core/Share/ShowShare.swift:37: the accessible name uses the artist on a one-act card. That
  matches the site's card heading (event-card.tsx:99), but the iOS cards' visible headline is always the venue. The
  brief allows either ("the card's heading"; the spec says a button's name may name acts), the name never leaves the
  device, and keeping both clients the same is reasonable.
- [Note] ShowShare.swift:38: the day in the accessible name uses the device's time zone, as the card text beside it
  does. It is display only and reaches no key (CFI-8 holds). If the cards ever move to the venue's day, this should
  move with them.
- [Note] ShowShare.swift:30: a name that is only whitespace would be shared as the title. web/src/lib/share.ts does the
  same, so the two clients agree, and no artist leaks (the tester found this too).
- [Note] FirstRunView.swift:163: no list is shown signed out (LoginView has none). The "signed-out list" is the
  discover backdrop, which uses `EventCard` and so has the menu. The implementer and tester both say so.
- [Note] Tap, save and bell on the cards are unchanged by reading: only a `.contextMenu` was added after `.clipShape`.
  The UI tests that cover these skip without a session, and docs/checklists/after-merge.md now has the device check.

Invariants checked: CFI-1, CFI-2, CFI-5 (only the event key in the URL; the title is the promoter's name or the venue;
no message, no image; no user, query or token; the tests check all of this for one act, several acts and a key that
tries to add `?` or `#`), CFI-3 (no API change), CFI-6, CFI-8, CFI-11, CFI-12: all hold
For the orchestrator: none
