import Foundation
import Testing

@testable import ConcertFinder

/// CF-B45b: what a shared show carries.
struct ShowShareTests {
    private static func act(_ name: String, _ n: Int) -> Act {
        Act(artist: Artist(id: "sp\(n)", name: name, genres: nil), dedupKey: "d\(n)")
    }

    private static func event(name: String?, acts: [Act]) -> Event {
        Event(
            eventKey: "abc123", date: Date(timeIntervalSince1970: 1_800_000_000),
            venue: "9:30 Club", city: "Washington", state: "DC", country: "US",
            latitude: nil, longitude: nil, acts: acts, links: [], name: name
        )
    }

    @Test func urlIsBaseShowsKeyWithOrWithoutTrailingSlash() {
        let e = Self.event(name: nil, acts: [Self.act("Phoebe", 1)])
        #expect(ShowShare.url(for: e, base: URL(string: "https://concertfinder.app")!)?.absoluteString
                == "https://concertfinder.app/shows/abc123")
        #expect(ShowShare.url(for: e, base: URL(string: "https://concertfinder.app/")!)?.absoluteString
                == "https://concertfinder.app/shows/abc123")
        #expect(ShowShare.url(for: e, base: URL(string: "http://127.0.0.1:3000/")!)?.absoluteString
                == "http://127.0.0.1:3000/shows/abc123")
    }

    @Test func urlCarriesNoQueryUserOrToken() {
        let e = Self.event(name: nil, acts: [Self.act("Phoebe", 1)])
        let base = URL(string: "https://user:pw@concertfinder.app/?token=x#frag")!
        let url = ShowShare.url(for: e, base: base)!
        #expect(url.absoluteString == "https://concertfinder.app/shows/abc123")
        #expect(url.query == nil && url.user() == nil && url.fragment == nil)
    }

    @Test func titleIsTheNameElseConcertAtVenue() {
        let acts = [Self.act("Phoebe", 1)]
        #expect(ShowShare.title(for: Self.event(name: "Summer Fest", acts: acts)) == "Summer Fest")
        #expect(ShowShare.title(for: Self.event(name: nil, acts: acts)) == "Concert at 9:30 Club")
        #expect(ShowShare.title(for: Self.event(name: "", acts: acts)) == "Concert at 9:30 Club")
    }

    @Test func noArtistNameIsShared() {
        let single = Self.event(name: nil, acts: [Self.act("Phoebe Bridgers", 1)])
        let bill = Self.event(name: nil, acts: [Self.act("Phoebe Bridgers", 1), Self.act("Waxahatchee", 2)])
        let base = URL(string: "https://concertfinder.app")!
        for e in [single, bill] {
            let shared = ShowShare.title(for: e) + (ShowShare.url(for: e, base: base)?.absoluteString ?? "")
            for a in e.acts { #expect(!shared.contains(a.artist.name)) }
        }
    }

    @Test func buttonNameStatesTheShow() {
        let single = Self.event(name: nil, acts: [Self.act("Phoebe", 1)])
        let bill = Self.event(name: nil, acts: [Self.act("A", 1), Self.act("B", 2)])
        #expect(ShowShare.accessibleName(for: single).hasPrefix("Share Phoebe, "))
        #expect(ShowShare.accessibleName(for: bill).hasPrefix("Share 9:30 Club, "))
    }
}
