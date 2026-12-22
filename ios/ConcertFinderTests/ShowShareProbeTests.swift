import Foundation
import Testing

@testable import ConcertFinder

/// CF-B45b, tester's probes: what a shared show carries at the edges.
struct ShowShareProbeTests {
    private static func act(_ name: String, _ id: String, _ key: String) -> Act {
        Act(artist: Artist(id: id, name: name, genres: ["indie"]), dedupKey: key)
    }

    private static func event(key: String = "abc123", name: String?, acts: [Act]) -> Event {
        Event(
            eventKey: key, date: Date(timeIntervalSince1970: 1_800_000_000),
            venue: "The Anthem", city: "Washington", state: "DC", country: "US",
            latitude: 38.88, longitude: -77.02, acts: acts, links: [], name: name
        )
    }

    private static let base = URL(string: "https://concertfinder.app")!

    /// Nothing that identifies the viewer's artists leaves in the link: not the
    /// name, not the Spotify ID, not the per-act dedup key.
    @Test func urlCarriesNoArtistIdentity() {
        let acts = [Self.act("Phoebe Bridgers", "4tZwfgrHOc3mvqYlEYSvVi", "dk-one"),
                    Self.act("Waxahatchee", "5ZKMPRDHc7qElVJFh3uRqB", "dk-two")]
        let e = Self.event(name: nil, acts: acts)
        let url = ShowShare.url(for: e, base: Self.base)!.absoluteString
        #expect(url == "https://concertfinder.app/shows/abc123")
        for a in acts {
            #expect(!url.contains(a.artist.name))
            #expect(!url.contains(a.artist.id))
            #expect(!url.contains(a.dedupKey))
        }
    }

    /// A promoter's title is shared as given, and adds no act from the card.
    @Test func namedShowTitleAddsNoAct() {
        let acts = [Self.act("Phoebe Bridgers", "sp1", "d1"), Self.act("Waxahatchee", "sp2", "d2")]
        let title = ShowShare.title(for: Self.event(name: "Summer Nights", acts: acts))
        #expect(title == "Summer Nights")
        for a in acts { #expect(!title.contains(a.artist.name)) }
    }

    /// The key is a path segment whatever it holds: it cannot open a query or
    /// a fragment, or climb out of /shows/.
    @Test func keyCannotAddQueryOrFragment() {
        let e = Self.event(key: "a?b=c#d", name: nil, acts: [Self.act("X", "sp1", "d1")])
        let url = ShowShare.url(for: e, base: Self.base)!
        #expect(url.query == nil)
        #expect(url.fragment == nil)
        #expect(url.path.hasPrefix("/shows/"))
    }

    @Test func severalTrailingSlashesAreDropped() {
        let e = Self.event(name: nil, acts: [Self.act("X", "sp1", "d1")])
        #expect(ShowShare.url(for: e, base: URL(string: "https://concertfinder.app///")!)?.absoluteString
                == "https://concertfinder.app/shows/abc123")
    }

    @Test func baseWithNoHostSharesNothing() {
        let e = Self.event(name: nil, acts: [Self.act("X", "sp1", "d1")])
        #expect(ShowShare.url(for: e, base: URL(string: "concertfinder.app")!) == nil)
    }
}
