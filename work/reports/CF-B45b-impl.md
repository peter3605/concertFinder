# CF-B45b implementation report

Status: DONE
Summary: One helper (`ShowShare`) builds the link `<base>/shows/<event_key>` and the title from an Event. A `ShowShareLink` view wraps a `ShareLink`. It is in the detail toolbar and in a context menu on feed, saved and signed-out cards. The base is the app's own API base URL, passed down as an environment value. The two CF-B43c comments are reworded.

Files changed:
- ios/ConcertFinder/Core/Share/ShowShare.swift (new): URL, title, accessible name, `siteBaseURL` environment key, `ShowShareLink`
- ios/ConcertFinder/App/ConcertFinderApp.swift (changed): sets `siteBaseURL` from container.baseURL
- ios/ConcertFinder/Features/Feed/EventCard.swift (changed): context menu (covers feed, found-so-far, signed-out list)
- ios/ConcertFinder/Features/Saved/SavedView.swift (changed): context menu on SavedCard
- ios/ConcertFinder/Features/EventDetail/EventDetailView.swift (changed): toolbar ShareLink
- ios/ConcertFinder/Features/Feed/FeedModel.swift, App/RootView.swift (changed): the two comments
- ios/ConcertFinderTests/ShowShareTests.swift (new): 5 tests

Done when:
- URL with/without trailing slash, both titles, no artist name (single and multi-act): ShowShareTests
- No query/user/token: urlCarriesNoQueryUserOrToken
- Share on detail and the three card kinds: by reading (EventCard serves feed and signed-out list; SavedCard; detail toolbar)
- Taps, save, bell: the card's actions are untouched; only `.contextMenu` was added
- Comments and full run: done

Checks: scripts/test.sh: not run (iOS only)
        scripts/ios-test.sh: last line "== ios checks passed" (153 tests passed); one earlier narrowed run, 6 passed
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: none. The signed-out list is `FirstRunView`'s "Popular shows near you", which uses EventCard.
Questions for the orchestrator: none
