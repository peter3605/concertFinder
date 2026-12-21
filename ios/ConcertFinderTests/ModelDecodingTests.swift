import Foundation
import Testing

@testable import ConcertFinder

/// Decoding tests against golden fixtures (plan §8).
///
/// **The fixtures in `Fixtures/` are generated, not hand-written.** They are
/// produced by `TestGoldenFixtures` in `internal/http`, which marshals the
/// real Go response structs. Do not edit them by hand — regenerate with:
///
///     go test ./internal/http -run TestGoldenFixtures -update
///
/// That is the whole contract check, and both halves are load-bearing:
/// renaming a `json` tag in Go fails the Go test, and regenerating without
/// updating these models fails the tests below. Two clients and no contract
/// test is how a field rename reaches the App Store.
///
/// This is not academic. The first run of the generator caught a fabricated
/// `is_default` on the feed's location object that the server never sends —
/// and a test here that asserted it was true, passing against the fabrication.
struct ModelDecodingTests {

    // The decoder configuration must match APIClient's exactly, or these
    // tests pass against rules the app does not use.
    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        let withFraction = ISO8601DateFormatter()
        withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        d.dateDecodingStrategy = .custom { decoder in
            let raw = try decoder.singleValueContainer().decode(String.self)
            if let date = withFraction.date(from: raw) ?? plain.date(from: raw) { return date }
            throw DecodingError.dataCorrupted(
                .init(codingPath: decoder.codingPath, debugDescription: "unparseable date: \(raw)")
            )
        }
        return d
    }()

    static func fixture(_ name: String) throws -> Data {
        let url = try #require(
            Bundle(for: BundleMarker.self).url(forResource: name, withExtension: "json"),
            "fixture \(name).json is not in the test bundle"
        )
        return try Data(contentsOf: url)
    }

    static func decode<T: Decodable>(_ type: T.Type, _ fixtureName: String) throws -> T {
        try decoder.decode(T.self, from: try fixture(fixtureName))
    }

    /// A festival with six acts is ONE card. This is the shape most likely to
    /// be got wrong, because the natural reading of "six matched artists" is
    /// six rows.
    @Test func decodesFestivalAsOneEventWithSixActs() throws {
        let response = try Self.decode(ConcertsResponse.self, "festival")

        #expect(response.count == 1)
        #expect(response.events.count == 1)

        let event = try #require(response.events.first)
        #expect(event.acts.count == 6)
        #expect(event.venue == "Merriweather Post Pavilion")
        #expect(event.location == "Columbia, MD")

        // Each act carries its own dedup key — they must all differ, or
        // save/unsave would act on the wrong artist.
        let keys = Set(event.acts.map(\.dedupKey))
        #expect(keys.count == 6)
    }

    /// Save and subscribe are per act even though the acts share a card.
    @Test func decodesPerActSavedAndSubscribedIndependently() throws {
        let response = try Self.decode(ConcertsResponse.self, "festival")
        let acts = try #require(response.events.first?.acts)

        let turnstile = try #require(acts.first { $0.artist.name == "Turnstile" })
        let snailMail = try #require(acts.first { $0.artist.name == "Snail Mail" })
        let beachHouse = try #require(acts.first { $0.artist.name == "Beach House" })

        #expect(turnstile.isSaved)
        #expect(!turnstile.isSubscribed)
        #expect(!snailMail.isSaved)
        #expect(snailMail.isSubscribed)
        // Absent flags decode as false, not nil-crash.
        #expect(!beachHouse.isSaved)
        #expect(!beachHouse.isSubscribed)
    }

    /// `computed_at` carries fractional seconds in this capture and does not
    /// in others. Both must parse — a single ISO8601 formatter handles only
    /// the variant it was configured for.
    @Test func decodesTimestampsWithAndWithoutFractionalSeconds() throws {
        let withFraction = try Self.decode(ConcertsResponse.self, "festival")
        #expect(withFraction.computedAt != nil)

        let withoutFraction = try Self.decode(ConcertsResponse.self, "empty-feed")
        #expect(withoutFraction.computedAt != nil)
    }

    @Test func decodesEmptyFeed() throws {
        let response = try Self.decode(ConcertsResponse.self, "empty-feed")

        #expect(response.events.isEmpty)
        #expect(response.count == 0)
        #expect(response.facets.genres.isEmpty)
        #expect(response.complete)
    }

    /// The feed's location object is a *narrower* struct than the one
    /// `GET /me/location` returns: no `display_name`, no `is_default`.
    ///
    /// Reading `isDefault` off the feed therefore yields nil — false — every
    /// time, so a "set your location" prompt driven from here would never
    /// appear and the user would be shown the deployment's fallback city as
    /// though they had chosen it. `FeedModel` asks `/me/location` instead.
    /// `TestFeedLocationHasNoDisplayFields` pins the Go side.
    @Test func feedLocationCarriesNoDisplayFields() throws {
        for fixture in ["festival", "empty-feed", "incomplete-scan"] {
            let response = try Self.decode(ConcertsResponse.self, fixture)
            #expect(response.location.isDefault == nil,
                    "\(fixture): the feed must not be a source of is_default")
            #expect(response.location.displayName == nil,
                    "\(fixture): the feed must not be a source of display_name")
            #expect(!response.location.usesFallback)
            // What it does carry, and what the scan actually used.
            #expect(response.location.radiusMiles > 0)
        }
    }

    /// Events carry venue coordinates, so the detail screen can drop an exact
    /// Maps pin rather than making Maps search a venue name. They are
    /// omitempty on the wire, so the client must treat them as optional.
    @Test func decodesEventCoordinates() throws {
        let response = try Self.decode(ConcertsResponse.self, "festival")
        let event = try #require(response.events.first)

        let latitude = try #require(event.latitude)
        let longitude = try #require(event.longitude)
        #expect(latitude != 0)
        #expect(longitude != 0)
    }

    /// `complete: false` and `retry_after` are the two states the UI has to
    /// tell apart from a quiet week.
    @Test func decodesIncompleteScanWithRetryAfter() throws {
        let response = try Self.decode(ConcertsResponse.self, "incomplete-scan")

        #expect(!response.complete)
        #expect(response.refreshing)
        #expect(response.retryAfter != nil)
    }

    @Test func decodesThrottledRefresh() throws {
        let throttled = try Self.decode(RefreshThrottled.self, "refresh-throttled")

        #expect(throttled.retryAfter != nil)
        // The reason is what distinguishes "you just refreshed" from
        // "today's allowance is gone", which are different messages.
        #expect(throttled.reason == "daily upstream quota exhausted")
    }

    /// Facet values go back to the server verbatim. A facet's count equals
    /// what clicking it returns, and the server matches venues under its own
    /// normalizer — so trimming or lowercasing here silently returns nothing.
    @Test func facetValuesSurviveVerbatimIntoQueryItems() throws {
        let response = try Self.decode(ConcertsResponse.self, "incomplete-scan")
        let venue = try #require(response.facets.venues.first)
        #expect(venue.value == "9:30 Club")

        var filters = Filters.empty
        filters.venue = venue.value
        let items = filters.queryItems
        let sent = try #require(items.first { $0.name == "venue" }?.value)
        #expect(sent == "9:30 Club", "the facet value must be sent unmodified")
    }

    /// `GET /api/discover` — the signed-out "popular shows near you" view.
    ///
    /// It reuses the feed's `Event` shape deliberately, so the real models
    /// and the real card decode and render it. What matters here is what it
    /// *lacks*: this response has no session behind it and knows nothing
    /// about who is asking.
    @Test func decodesDiscoverThroughTheFeedModels() throws {
        let response = try Self.decode(DiscoverResponse.self, "discover")

        #expect(response.count == 1)
        #expect(response.events.count == 1)

        let event = try #require(response.events.first)
        #expect(event.venue == "The Anthem")
        #expect(event.location == "Washington, DC")
        #expect(event.acts.count == 2)
        // Billing survives — it is a property of the show, not of the viewer.
        #expect(event.acts.first?.billingSlot == .headliner)

        // Every one of these absences is load-bearing rather than incidental.
        // An act with no artist id cannot be subscribed to, and nil
        // saved/subscribed is what lets the card render without claiming the
        // viewer has done something they have not.
        for act in event.acts {
            #expect(act.artist.id.isEmpty)
            #expect(act.saved == nil)
            #expect(act.subscribed == nil)
            #expect(act.reason == nil)
        }

        #expect(response.location.radiusMiles == 50)
        #expect(response.location.isDefault == nil)
    }

    /// `reason` is additive and must decode as absent in three situations
    /// that all happen: an artist the server has nothing honest to say about,
    /// a profile computed by a build that predates the field, and the
    /// signed-out discover response. A non-optional here would fail the whole
    /// feed rather than one line of one card.
    @Test func actReasonIsOptional() throws {
        let response = try Self.decode(ConcertsResponse.self, "festival")
        let acts = try #require(response.events.first?.acts)

        let turnstile = try #require(acts.first { $0.artist.name == "Turnstile" })
        #expect(turnstile.reason == "You follow them")
        let snailMail = try #require(acts.first { $0.artist.name == "Snail Mail" })
        #expect(snailMail.reason == "#7 in your top artists")

        // Absent in the fixture on purpose.
        let fooFighters = try #require(acts.first { $0.artist.name == "Foo Fighters" })
        #expect(fooFighters.reason == nil)
    }

    @Test func ticketLinkLabelsCoverRetiredSources() {
        // Rows written before Bandsintown was removed still carry its links
        // until the janitor ages them out; the label is what keeps them
        // rendering as a name rather than a raw slug.
        #expect(TicketLink(source: "bandsintown", url: nil).label == "Bandsintown")
        #expect(TicketLink(source: "songkick", url: nil).label == "Songkick")
        #expect(TicketLink(source: "ticketmaster", url: nil).label == "Ticketmaster")
        #expect(TicketLink(source: "official", url: nil).label == "Official site")
    }

    /// CF-B40 removed Songkick as a source, but stored rows still send its
    /// links, so the JSON itself has to keep decoding, not only the label.
    @Test func storedSongkickLinkStillDecodes() throws {
        let json = Data(#"{"source":"songkick","url":"https://www.songkick.com/concerts/1"}"#.utf8)
        let link = try JSONDecoder().decode(TicketLink.self, from: json)
        #expect(link.label == "Songkick")
        #expect(link.url?.host() == "www.songkick.com")
    }

    /// CF-42: rows subscribed from build 2 come back with `"name": ""`, and
    /// they stay that way until the user re-subscribes from a fixed build.
    /// The Artists screen renders `displayName`, so a blank row is impossible
    /// whatever the data says.
    @Test func aSubscriptionWithNoNameStillHasALabel() throws {
        let json = Data("""
        {"artists": [
          {"id": "a1", "name": ""},
          {"id": "a2", "name": "   "},
          {"id": "a3", "name": " Turnstile "}
        ]}
        """.utf8)
        let artists = try Self.decoder.decode(ArtistSearchResponse.self, from: json).artists

        #expect(artists.map(\.displayName) == [
            SubscribedArtist.unnamedFallback, SubscribedArtist.unnamedFallback, "Turnstile",
        ])
        #expect(!SubscribedArtist.unnamedFallback.isEmpty)
    }

    // MARK: - Show status (CF-B43)

    private func act(_ status: String?, from: String? = nil) -> Act {
        Act(artist: Artist(id: "a", name: "A", genres: nil), dedupKey: "k", status: status, rescheduledFrom: from)
    }

    private func event(_ status: String?, from: String? = nil, acts: [Act] = []) -> Event {
        Event(eventKey: "e", date: Date(), venue: "V", city: "C", state: nil, country: nil,
              latitude: nil, longitude: nil, acts: acts, links: [], status: status, rescheduledFrom: from)
    }

    @Test func decodesEachShowStatusAndNone() throws {
        let response = try Self.decode(ConcertsResponse.self, "show-status")
        let events = response.events
        #expect(events.map(\.showStatus) == [.canceled, .postponed, .rescheduled, nil])
        #expect(events[0].acts[0].showStatus == .canceled)
        #expect(events[2].rescheduledFrom == "2026-08-29")
        #expect(events[2].acts[0].rescheduledFrom == "2026-08-29")
        #expect(events[3].status == nil)
        #expect(events[3].statusLabel == nil)
    }

    @Test func anUnknownStatusDecodesAndShowsNothing() throws {
        let json = Data(#"{"event_key":"e","date":"2026-09-12T20:00:00Z","venue":"V","city":"C","acts":[{"artist":{"id":"a","name":"A"},"dedup_key":"k","status":"sold_out"}],"links":[],"status":"relocated"}"#.utf8)
        let e = try Self.decoder.decode(Event.self, from: json)
        #expect(e.status == "relocated")
        #expect(e.showStatus == nil)
        #expect(e.statusLabel == nil)
        #expect(e.acts[0].statusLabel(in: e) == nil)
        #expect(!e.isCanceled)
    }

    @Test func labelsGoWhereTheyBelong() {
        // normal
        let normal = event(nil, acts: [act(nil)])
        #expect(normal.statusLabel == nil)
        #expect(normal.acts[0].statusLabel(in: normal) == nil)
        // all canceled: on the event only
        let all = event("canceled", acts: [act("canceled"), act("canceled")])
        #expect(all.statusLabel == "Canceled")
        #expect(all.acts.allSatisfy { $0.statusLabel(in: all) == nil })
        // one canceled act on a normal night
        let one = event(nil, acts: [act("canceled"), act(nil)])
        #expect(one.statusLabel == nil)
        #expect(one.acts[0].statusLabel(in: one) == "Canceled")
        #expect(one.acts[1].statusLabel(in: one) == nil)
        // one canceled act on a postponed night
        let mixed = event("postponed", acts: [act("canceled"), act("postponed")])
        #expect(mixed.statusLabel == "Postponed")
        #expect(mixed.acts[0].statusLabel(in: mixed) == "Canceled")
        #expect(mixed.acts[1].statusLabel(in: mixed) == nil)
        // a moved save: event says it, acts do not repeat it
        let moved = event("rescheduled", from: "2027-03-04", acts: [act("rescheduled", from: "2027-03-04")])
        #expect(ShowStatus.label(status: "rescheduled", rescheduledFrom: "2027-03-04", locale: Locale(identifier: "en_US")) == "Rescheduled from Mar 4")
        #expect(moved.statusLabel?.hasPrefix("Rescheduled") == true)
        #expect(moved.acts[0].statusLabel(in: moved) == nil)
        // an act moved from a different day than its event is marked
        let other = event("rescheduled", from: "2027-03-04", acts: [act("rescheduled", from: "2027-03-05")])
        #expect(other.acts[0].statusLabel(in: other) != nil)
    }

    @Test func theVenueDayDoesNotShiftWithTheTimeZone() throws {
        let en = Locale(identifier: "en_US")
        for id in ["America/Los_Angeles", "Pacific/Auckland", "Europe/London", "Asia/Tokyo"] {
            let tz = try #require(TimeZone(identifier: id))
            #expect(ShowStatus.formatVenueDay("2027-03-04", timeZone: tz, locale: en) == "Mar 4", "\(id)")
        }
        #expect(ShowStatus.formatVenueDay("garbage") == nil)
        #expect(ShowStatus.formatVenueDay("2027-02-31") == nil)
    }

    @Test func aCanceledEventOffersNoTicketsAndNoCalendar() {
        let canceled = event("canceled")
        #expect(canceled.ticketsTitle == "Event page")
        #expect(!canceled.offersCalendar)
        for s in [nil, "postponed", "rescheduled", "mystery"] {
            let e = event(s)
            #expect(e.ticketsTitle == "Tickets")
            #expect(e.offersCalendar)
        }
    }

    /// A notice push carries the same event_key an alert does.
    @Test func aNoticePushOpensTheSameLinkAsAnAlert() {
        let notice: [AnyHashable: Any] = [
            "aps": ["alert": ["title": "Canceled", "body": "A at V, Mon, Sep 12"]],
            "event_key": "e1", "dedup_key": "k1",
        ]
        #expect(PushDeepLink(userInfo: notice) == PushDeepLink(userInfo: ["event_key": "e1"]))
        #expect(PushDeepLink(userInfo: notice)?.eventKey == "e1")
    }

    /// A feed cached by the previous build has no status keys.
    @Test func aCachedFeedFromThePreviousVersionStillLoads() throws {
        let old = Data(#"{"events":[{"eventKey":"e","date":"2026-09-12T20:00:00Z","venue":"V","city":"C","acts":[{"artist":{"id":"a","name":"A"},"dedupKey":"k"}],"links":[]}],"facets":{"genres":[],"venues":[]},"location":{"latitude":1,"longitude":2,"radiusMiles":50},"complete":true,"cachedAt":"2026-09-12T20:00:00Z"}"#.utf8)
        let d = JSONDecoder()
        d.dateDecodingStrategy = .iso8601
        let entry = try d.decode(SnapshotCache.Entry.self, from: old)
        #expect(entry.events[0].status == nil)
        #expect(entry.events[0].acts[0].status == nil)
    }

    /// CF-B47b, CFI-3: a `cities=all` feed carries `cities` and `city_ids`,
    /// which today's build knows nothing of. It must still decode as an
    /// ordinary feed: one card for the show two cities found.
    @Test func aCitiesFeedDecodesWithTodaysModels() throws {
        let response = try Self.decode(ConcertsResponse.self, "cities-feed")
        #expect(response.count == 2)
        #expect(response.events.count == 2)
        #expect(response.events[0].acts.count == 1)
        #expect(response.refreshing)
        #expect(response.complete)
        #expect(response.facets.venues.count == 2)
    }
}

/// Anchors `Bundle(for:)` to the test bundle so fixtures resolve.
private final class BundleMarker {}
