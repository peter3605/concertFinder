# CF-B45b test report

Status: PASS
Checks: scripts/test.sh: not needed (iOS only; brief names scripts/ios-test.sh)
        scripts/ios-test.sh: "158 tests passed", last line "== ios checks passed" (one full run, after one narrowed run of the
        share tests: 11 passed)

Done when:
- URL with/without trailing slash, both titles, no artist name for single and multi-act: proven by ShowShareTests
  (urlIsBaseShowsKeyWithOrWithoutTrailingSlash, titleIsTheNameElseConcertAtVenue, noArtistNameIsShared) and my
  ShowShareProbeTests (urlCarriesNoArtistIdentity, namedShowTitleAddsNoAct, severalTrailingSlashesAreDropped).
- No query, user or token in the URL: proven by urlCarriesNoQueryUserOrToken (base with user:pw, ?token, #frag) and my
  keyCannotAddQueryOrFragment (a key holding `?`/`#` stays one path segment under /shows/).
- No artist reaches the share sheet by any path: checked by reading ShowShare.swift. `ShareLink(item: url, subject: Text(title),
  preview: SharePreview(title))`: no `message:`, preview has no image, item is a bare `URL` (its own representation is the URL
  string). Title is `event.name` else "Concert at <venue>"; both come from the shared row. Only the button's accessibilityLabel
  names an act, which the spec allows and which never leaves the device.
- Base URL is the app's own: checked by reading. `container.baseURL` (CFAPIBaseURL, or the DEBUG override) is the site origin
  that APIClient appends `api/...` to, set once at the root as `\.siteBaseURL`; nil renders no control.
- Share on detail and all three card kinds: checked by reading. Detail toolbar (EventDetailView); EventCard's context menu,
  which FeedView, FirstRunView's "Found so far" and its signed-out "Popular shows near you" list draw; SavedCard. LoginView has
  no show list, so FirstRunView's discover list is the signed-out list (as the implementer says).
- Taps, save and bell unchanged: checked by reading. Only `.contextMenu` was appended after `.clipShape` on each card; the
  NavigationLink wrappers, ActRow controls and callbacks are untouched. SignedInUITests (testSaveTogglesAnAct,
  testOpensEventDetail) cover this but skip without a session token, so they did not run here. No bell UI test exists. Worth a
  device check after merge: long-press a card shows Share, a tap still opens detail, bookmark and bell still toggle.
- Both comments: checked by reading. FeedModel.openEvent and RootView.swift:112 match CF-B43c-review.md round 2.
- Full scripts/ios-test.sh passes: yes, above.

Tests added:
- ios/ConcertFinderTests/ShowShareProbeTests.swift: no artist name, Spotify ID or dedup key in the URL (two-act bill); a
  promoter title adds no act; a key with `?`/`#` cannot add a query or fragment; several trailing slashes; a hostless base
  shares nothing.

Failures: none

Beyond the brief:
- Low: a whitespace-only `event.name` would be shared as the title (`isEmpty`, not trimmed). The site's showTitle behaves the
  same, so the two clients agree; no artist leaks either way.
- Low: Messages may fetch the public page's own link preview; what that shows is CF-B45a's page, not this client's data.
Notes: none
