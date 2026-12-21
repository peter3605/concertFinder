# CF-B45b: Share a show: app

Story: https://www.notion.so/438074d920fe81a08adecb414d1fa042 (part 2 of 2)
Depends on: CF-B45a (done)
Checks: scripts/ios-test.sh

## Goal
Every show in the app can be shared as its public concertfinder.app link.

## Context to read
- `docs/specs/share-page.md`: "Link" and "Share action".
- `ios/ConcertFinder/Features/EventDetail/EventDetailView.swift`, `Features/Feed/{EventCard,FeedView}.swift`,
  `Features/Saved/SavedView.swift`, `Features/Auth/LoginView.swift` (the signed-out list), and where the app keeps the site's
  base URL. `web/src/lib/share.ts`: the site's version.

## What to build
- One place that builds the share URL and title from an `Event`: `<site base>/shows/<event_key>`, title `event.name` if there
  is one, else "Concert at <venue>". Never an artist's name, in the title, message or preview.
- `ShareLink` in the detail screen's toolbar, and "Share" in a context menu on feed, saved and signed-out cards.
  Accessible names state the show: the card's heading and the day.
- The base URL is the one the app already uses for the site, so a debug build shares its own server's link.
- Two comments from CF-B43c: `FeedModel.openEvent` and `RootView.swift:112`, with the wording in
  `work/reports/CF-B43c-review.md`.

## Out of scope
Opening shared links in the app; the app-site-association file; the version number.

## Done when
- [ ] Tests: the URL for an event, with a base with and without a trailing slash; both titles; no artist name in what is shared
  for a single-act and a multi-act event.
- [ ] A shared URL carries no query, user, or token.
- [ ] Share is on the detail screen and all three kinds of card (by reading, or a UI test if one is cheap).
- [ ] Taps, save and bell on the cards work as before.
- [ ] Both comments. A full `scripts/ios-test.sh` passes.

## After merge (Peter)
None beyond CF-B45a's line: the link needs the server live, and the app part ships with 1.3.0.

## Tests this task may change or remove
None.

## Invariants
- CFI-1, CFI-5: an artist name in the app can be Spotify's spelling and shows who the person follows; it is never shared.
