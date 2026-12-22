import Foundation
import Testing

@testable import ConcertFinder

/// CF-B47d: more than one city. The wire tests live inside the serialized
/// suite that owns `StubURLProtocol`'s process-wide route table, as
/// `InviteRequestWireTests` does.
struct CitiesDecodingTests {
    @Test func decodesTheCitiesList() throws {
        let list = try ModelDecodingTests.decode(CitiesResponse.self, "cities-list")
        #expect(list.available)
        #expect(list.max == 2)
        #expect(list.list.count == 2)
        #expect(list.list[0].id == "5b1f4e0a-8c1d-4f7e-9a53-0d2f6e7b1c41")
        #expect(list.list[0].label == "Chicago, Cook County, Illinois, United States")
        #expect(list.list[0].radiusMiles == 40)
        #expect(list.list[1].label == "Los Angeles")
    }

    @Test func decodesTheCitiesFeed() throws {
        let feed = try ModelDecodingTests.decode(ConcertsResponse.self, "cities-feed")
        let cities = try #require(feed.cities)
        #expect(cities.map(\.id) == ["home", "5b1f4e0a-8c1d-4f7e-9a53-0d2f6e7b1c41"])
        #expect(cities[0].label == nil)
        #expect(cities[1].label == "Chicago, Cook County, Illinois, United States")
        #expect(cities[1].refreshing)
        #expect(!cities[0].refreshing)
        #expect(cities[0].computedAt != nil)
        // The show two cities found carries both.
        #expect(feed.events[0].cityIds == ["home", "5b1f4e0a-8c1d-4f7e-9a53-0d2f6e7b1c41"])
        #expect(feed.events[1].cityIds == ["5b1f4e0a-8c1d-4f7e-9a53-0d2f6e7b1c41"])
    }

    /// Feeds with no city fields (every other request) still decode, with
    /// nothing in them.
    @Test func aFeedWithoutCitiesHasNone() throws {
        let feed = try ModelDecodingTests.decode(ConcertsResponse.self, "festival")
        #expect(feed.cities == nil)
        #expect(feed.events.allSatisfy { $0.cityIds == nil })
        #expect(feed.stamp.hasSuffix("|"))
    }

    @Test func theStampChangesWhenOnlyACitysTimeDoes() throws {
        let a = try ModelDecodingTests.decode(ConcertsResponse.self, "cities-feed")
        var raw = String(decoding: try ModelDecodingTests.fixture("cities-feed"), as: UTF8.self)
        // Only the second city's own time moves: the top-level one is the oldest
        // city's and stays where it is.
        raw = raw.replacingOccurrences(
            of: "\"computed_at\": \"2026-08-23T01:14:22Z\",\n      \"refreshing\": true",
            with: "\"computed_at\": \"2026-08-23T02:00:00Z\",\n      \"refreshing\": true")
        let b = try ModelDecodingTests.decoder.decode(ConcertsResponse.self, from: Data(raw.utf8))
        #expect(a.computedAt == b.computedAt)
        #expect(a.stamp != b.stamp)
    }

    @Test func eachSelectionAsksForItsOwnQuery() {
        #expect(CitySelection.all.queryItem == URLQueryItem(name: "cities", value: "all"))
        #expect(CitySelection.home.queryItem == URLQueryItem(name: "city", value: "home"))
        #expect(CitySelection.city("x").queryItem == URLQueryItem(name: "city", value: "x"))
    }

    @Test func eachRefusalHasItsWords() {
        let m: (APIError) -> String = { LocationModel.cityMessage(for: $0) }
        #expect(m(.server(status: 409, message: "too_many_cities"))
                == "You already have two other cities. Remove one to add another.")
        #expect(m(.server(status: 403, message: "cities_not_available"))
                == "Other cities are not available for this account.")
        #expect(m(.server(status: 404, message: "no match for that location"))
                == "We couldn't find that place. Try “City, State”.")
        #expect(m(.server(status: 502, message: "geocode failed"))
                == "Looking up that city failed. Try again in a moment.")
        #expect(m(.server(status: 500, message: nil))
                == "Something went wrong on our end. Try again in a moment.")
        #expect(m(.server(status: 400, message: "bad"))
                == "That didn't work. Check what you entered and try again.")
        #expect(m(.throttled(retryAfter: nil, reason: nil))
                == "You've used a lot of different locations today. Try again tomorrow.")
        let later = Date().addingTimeInterval(3600)
        #expect(m(.throttled(retryAfter: later, reason: nil)).hasPrefix(
            "You've used a lot of different locations today. You can add another city after "))
    }

    @Test func radiusIsHeldToTheServersRange() {
        #expect(LocationModel.clampRadius(0) == 1)
        #expect(LocationModel.clampRadius(9999) == 500)
        #expect(LocationModel.clampRadius(40) == 40)
    }
}

extension SessionLifecycleTests {
    struct CitiesWireTests {
        private static let chicago = "5b1f4e0a-8c1d-4f7e-9a53-0d2f6e7b1c41"
        private static let la = "c3a7d9b2-1e64-4a08-b5f3-7e92a1d04c68"

        private static func text(_ fixture: String) throws -> String {
            String(decoding: try ModelDecodingTests.fixture(fixture), as: UTF8.self)
        }

        /// A plain home-only feed, with no city fields.
        private static let plainFeed = """
        {"location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50}, "count": 0,
         "events": [], "facets": {"genres": [], "venues": []},
         "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true}
        """

        private static func routes(feed: String, cities: String) {
            StubURLProtocol.routes = [
                "/api/me/concerts": .init(status: 200, json: feed),
                "/api/me/cities": .init(status: 200, json: cities),
                "/api/me/location": .init(status: 200, json: #"{"latitude":38.9,"longitude":-77.0,"radius_miles":50,"display_name":"Washington","is_default":false}"#),
            ]
            StubURLProtocol.sequences = [:]
            StubURLProtocol.recorded = []
        }

        private static func feedQueries() -> [String] {
            StubURLProtocol.recorded.filter { $0.path == "/api/me/concerts" && $0.method == "GET" }.map(\.query)
        }

        @MainActor private static func feedModel(spotify: Bool) -> FeedModel {
            let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
            feed.hasSpotify = { spotify }
            return feed
        }

        // MARK: Requests

        @Test @MainActor func requestsCarryCitiesOnlyForAnAccountWithThem() async throws {
            Self.routes(feed: Self.plainFeed, cities: #"{"available":true,"max":2,"cities":[]}"#)
            defer { StubURLProtocol.sequences = [:] }
            let none = Self.feedModel(spotify: false)
            await none.start()
            #expect(Self.feedQueries() == [""], "no cities: exactly today's request")

            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            let some = Self.feedModel(spotify: false)
            await some.start()
            #expect(Self.feedQueries() == ["cities=all"])

            await some.select(.home)
            await some.select(.city(Self.chicago))
            #expect(Self.feedQueries() == ["cities=all", "city=home", "city=\(Self.chicago)"])
        }

        @Test @MainActor func aServerThatSaysNotAvailableSendsNothingExtra() async throws {
            Self.routes(feed: Self.plainFeed, cities: #"{"available":false,"max":2,"cities":[{"id":"a","label":"L","latitude":1,"longitude":2,"radius_miles":3}]}"#)
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            #expect(feed.cities.isEmpty)
            #expect(Self.feedQueries() == [""])
        }

        @Test @MainActor func aSpotifyAccountMakesNoCitiesRequest() async throws {
            Self.routes(feed: Self.plainFeed, cities: try Self.text("cities-list"))
            let feed = Self.feedModel(spotify: true)
            let location = LocationModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
            location.hasSpotify = { true }
            await feed.start()
            await location.load()
            await location.loadCities()
            #expect(!StubURLProtocol.recorded.contains { $0.path.hasPrefix("/api/me/cities") })
            #expect(Self.feedQueries() == [""])
            #expect(!location.showsCities)
        }

        @Test @MainActor func aRefreshCarriesTheSameSelection() async throws {
            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(status: 202, json: "{}")
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            await feed.select(.city(Self.la))
            StubURLProtocol.recorded = []
            await feed.requestRescan()
            let refresh = try #require(StubURLProtocol.recorded.first { $0.path == "/api/me/concerts/refresh" })
            #expect(refresh.query == "city=\(Self.la)")
        }

        // MARK: The choice

        @Test @MainActor func removingTheChosenCityGoesBackToAll() async throws {
            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            await feed.select(.city(Self.chicago))
            #expect(feed.citySelection == .city(Self.chicago))

            let remaining = [try #require(feed.cities.first { $0.id == Self.la })]
            StubURLProtocol.recorded = []
            await feed.citiesDidChange(remaining)

            #expect(feed.citySelection == .all)
            #expect(Self.feedQueries() == ["cities=all"], "refetched, for All")
        }

        @Test @MainActor func removingTheLastCityDropsEveryParameter() async throws {
            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            StubURLProtocol.recorded = []
            await feed.citiesDidChange([])
            #expect(Self.feedQueries() == [""])
            #expect(!feed.showsCityPicker)
        }

        @Test @MainActor func aChosenCityThatAnswers404GoesBackToAllQuietly() async throws {
            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            // The city was removed elsewhere: its read is a 404, then the list
            // (read again) holds one city and All answers.
            StubURLProtocol.sequences["/api/me/concerts"] = [.init(status: 404, json: "not found")]
            StubURLProtocol.routes["/api/me/cities"] = .init(
                status: 200, json: #"{"available":true,"max":2,"cities":[{"id":"\#(Self.la)","label":"Los Angeles","latitude":34.05,"longitude":-118.24,"radius_miles":25}]}"#)
            StubURLProtocol.recorded = []
            await feed.select(.city(Self.chicago))
            defer { StubURLProtocol.sequences = [:] }

            #expect(feed.citySelection == .all)
            #expect(feed.error == nil)
            #expect(feed.cities.map(\.id) == [Self.la])
            #expect(Self.feedQueries() == ["city=\(Self.chicago)", "cities=all"])
            #expect(!feed.events.isEmpty)
        }

        @Test @MainActor func aPollRedrawsWhenOnlyOneCitysTimeChanges() async throws {
            let first = try Self.text("cities-feed")
            Self.routes(feed: first, cities: try Self.text("cities-list"))
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            let before = try #require(feed.lastStamp)
            let beforeTime = try #require(feed.cityStates.last?.computedAt)

            // The second city's scan lands; the oldest stamp (top level) stays.
            let moved = first.replacingOccurrences(
                of: "\"computed_at\": \"2026-08-23T01:14:22Z\",\n      \"refreshing\": true",
                with: "\"computed_at\": \"2026-08-23T02:00:00Z\",\n      \"refreshing\": true")
            #expect(moved != first)
            StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: moved)
            let keepGoing = await feed.pollOnce()

            #expect(keepGoing, "still refreshing")
            #expect(feed.lastStamp != before)
            #expect(try #require(feed.cityStates.last?.computedAt) > beforeTime)
            feed.reset()
        }

        // MARK: Adding and removing

        @MainActor private static func location(feed: FeedModel) -> LocationModel {
            let location = LocationModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
            location.hasSpotify = { false }
            return location
        }

        @Test @MainActor func addingACityRefetchesTheFeed() async throws {
            Self.routes(feed: try Self.text("cities-feed"), cities: #"{"available":true,"max":2,"cities":[]}"#)
            StubURLProtocol.routes["POST /api/me/cities"] = .init(
                status: 201, json: #"{"id":"\#(Self.la)","label":"Los Angeles","latitude":34.05,"longitude":-118.24,"radius_miles":25}"#)
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            let location = Self.location(feed: feed)
            await location.loadCities()
            var changed: [City] = []
            location.onCitiesChanged = { changed = $0 }

            location.newCityQuery = "  Los Angeles, CA "
            location.cityRadius = 25
            StubURLProtocol.recorded = []
            await location.addCity()
            await feed.citiesDidChange(changed)

            let post = try #require(StubURLProtocol.recorded.first { $0.method == "POST" && $0.path == "/api/me/cities" })
            let bytes = try #require(post.body)
            let body = try #require(JSONSerialization.jsonObject(with: bytes) as? [String: Any])
            #expect(body["query"] as? String == "Los Angeles, CA")
            #expect(body["radius_miles"] as? Int == 25)
            #expect(location.cities.map(\.id) == [Self.la])
            #expect(location.newCityQuery.isEmpty)
            #expect(Self.feedQueries() == ["cities=all"], "refetched with the new city")
            #expect(feed.cities.map(\.id) == [Self.la])
        }

        @Test @MainActor func removingACityRefetchesTheFeed() async throws {
            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            StubURLProtocol.routes["DELETE /api/me/cities/\(Self.chicago)"] = .init(status: 204)
            StubURLProtocol.routes["/api/me/cities/\(Self.chicago)"] = .init(status: 204)
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            let location = Self.location(feed: feed)
            await location.loadCities()
            var changed: [City]?
            location.onCitiesChanged = { changed = $0 }

            StubURLProtocol.recorded = []
            await location.removeCity(id: Self.chicago)
            await feed.citiesDidChange(try #require(changed))

            #expect(StubURLProtocol.recorded.contains { $0.method == "DELETE" && $0.path == "/api/me/cities/\(Self.chicago)" })
            #expect(location.cities.map(\.id) == [Self.la])
            #expect(Self.feedQueries() == ["cities=all"])
        }

        @Test @MainActor func aCityAlreadyGoneCountsAsRemoved() async throws {
            Self.routes(feed: Self.plainFeed, cities: try Self.text("cities-list"))
            StubURLProtocol.routes["/api/me/cities/\(Self.chicago)"] = .init(status: 404, json: "404 page not found")
            StubURLProtocol.routes["GET /api/me/cities"] = .init(status: 200, json: try Self.text("cities-list"))
            let location = Self.location(feed: Self.feedModel(spotify: false))
            await location.loadCities()
            await location.removeCity(id: Self.chicago)
            #expect(location.cities.map(\.id) == [Self.la])
            #expect(location.cityError == nil)
        }

        @Test @MainActor func aRefusedAddShowsItsWordsAndChangesNothing() async throws {
            Self.routes(feed: Self.plainFeed, cities: #"{"available":true,"max":2,"cities":[]}"#)
            let location = Self.location(feed: Self.feedModel(spotify: false))
            await location.loadCities()
            var calls = 0
            location.onCitiesChanged = { _ in calls += 1 }
            location.newCityQuery = "Chicago"

            StubURLProtocol.routes["POST /api/me/cities"] = .init(status: 409, json: #"{"error":"too_many_cities"}"#)
            await location.addCity()
            #expect(location.cityError == "You already have two other cities. Remove one to add another.")

            StubURLProtocol.routes["POST /api/me/cities"] = .init(status: 403, json: #"{"error":"cities_not_available"}"#)
            await location.addCity()
            #expect(location.cityError == "Other cities are not available for this account.")

            StubURLProtocol.routes["POST /api/me/cities"] = .init(status: 404, json: "no match for that location")
            await location.addCity()
            #expect(location.cityError == "We couldn't find that place. Try “City, State”.")

            StubURLProtocol.routes["POST /api/me/cities"] = .init(status: 502, json: "geocode failed")
            await location.addCity()
            #expect(location.cityError == "Looking up that city failed. Try again in a moment.")

            // The plain-text 429 says when it lifts in its header only.
            StubURLProtocol.routes["POST /api/me/cities"] = .init(
                status: 429, json: "too many different locations today", headers: ["Retry-After": "7200"])
            await location.addCity()
            #expect(try #require(location.cityError).hasPrefix(
                "You've used a lot of different locations today. You can add another city after "))

            location.newCityQuery = "   "
            await location.addCity()
            #expect(location.cityError == "Type a city to add.")
            #expect(calls == 0)
            #expect(location.cities.isEmpty)
        }

        @Test @MainActor func theSectionIsHiddenWhenNotAvailable() async throws {
            Self.routes(feed: Self.plainFeed, cities: #"{"available":false,"max":2,"cities":[]}"#)
            let location = Self.location(feed: Self.feedModel(spotify: false))
            await location.loadCities()
            #expect(!location.showsCities)
            #expect(!location.canAddCity)
        }

        // MARK: Sign-out

        @Test @MainActor func nothingCityRelatedSurvivesSignOut() async throws {
            await SnapshotCache.shared.clear()
            defer { StubURLProtocol.sequences = [:] }
            Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
            let feed = Self.feedModel(spotify: false)
            let location = Self.location(feed: feed)
            await feed.start()
            await location.loadCities()
            await feed.select(.city(Self.chicago))
            #expect(feed.showsCityPicker && location.showsCities)

            // An answer still in flight when the session ends must not land.
            StubURLProtocol.routes["/api/me/cities"] = .init(
                status: 200, json: try Self.text("cities-list"), delay: 0.3)
            let late = Task { await feed.loadCities() }
            let lateLocation = Task { await location.loadCities() }
            try await Task.sleep(for: .milliseconds(50))
            feed.reset()
            location.reset()
            await late.value
            await lateLocation.value

            #expect(feed.cities.isEmpty)
            #expect(feed.citySelection == .all)
            #expect(feed.cityStates.isEmpty)
            #expect(feed.lastStamp == nil)
            #expect(!feed.showsCityPicker)
            #expect(location.cityInfo == nil)
            #expect(!location.showsCities)
            #expect(location.newCityQuery.isEmpty)

            // The next account's first feed read asks the plain question.
            Self.routes(feed: Self.plainFeed, cities: #"{"available":true,"max":2,"cities":[]}"#)
            await feed.load()
            #expect(Self.feedQueries() == [""])
            await SnapshotCache.shared.clear()
        }

        @Test @MainActor func aFeedOnDiskIsShownOnlyToTheSelectionItAnswered() async throws {
            await SnapshotCache.shared.clear()
            defer { StubURLProtocol.sequences = [:] }
            let response = try ModelDecodingTests.decode(ConcertsResponse.self, "cities-feed")
            await SnapshotCache.shared.store(response, selection: .city(Self.chicago))

            #expect(await SnapshotCache.shared.load() == nil, "not the plain request's")
            #expect(await SnapshotCache.shared.load(selection: .all) == nil)
            #expect(await SnapshotCache.shared.load(selection: .city(Self.la)) == nil)
            #expect(await SnapshotCache.shared.load(selection: .city(Self.chicago)) != nil)

            // And through the model: offline at launch, the restored feed is the
            // selection's, so with another selection nothing is restored.
            Self.routes(feed: Self.plainFeed, cities: try Self.text("cities-list"))
            StubURLProtocol.routes["/api/me/concerts"] = .init(status: 500)
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            #expect(feed.events.isEmpty, "selection All has no entry")
            #expect(!feed.isShowingCachedData)

            await SnapshotCache.shared.store(response, selection: .all)
            let again = Self.feedModel(spotify: false)
            await again.start()
            #expect(again.events.count == 2)
            #expect(again.isShowingCachedData)
            await SnapshotCache.shared.clear()
        }
    }
}

// MARK: - Tester's probes (CF-B47d test round)

extension SessionLifecycleTests.CitiesWireTests {
    /// A feed with shows, for the disk cache.
    private static func storedFeed() throws -> ConcertsResponse {
        try ModelDecodingTests.decode(ConcertsResponse.self, "cities-feed")
    }

    /// A Spotify account with a stored feed is shown it before any network
    /// answer, offline, and asks nothing about cities: exactly as before cities.
    @Test @MainActor func aSpotifyAccountRestoresItsFeedAtOnceOffline() async throws {
        await SnapshotCache.shared.clear()
        await SnapshotCache.shared.store(try Self.storedFeed())
        Self.routes(feed: Self.plainFeed, cities: try Self.text("cities-list"))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 503, json: "{}")
        StubURLProtocol.routes["/api/me/location"] = .init(status: 503, json: "{}", delay: 0.6)
        let feed = Self.feedModel(spotify: true)
        let started = Task { await feed.start() }
        try await Task.sleep(for: .milliseconds(200))
        #expect(feed.events.count == 2, "restored before the first network answer")
        await started.value
        #expect(feed.events.count == 2)
        #expect(!StubURLProtocol.recorded.contains { $0.path.hasPrefix("/api/me/cities") })
        #expect(Self.feedQueries() == [""])
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// An account without cities is not held up by the cities read either.
    @Test @MainActor func anAccountWithoutCitiesRestoresBeforeTheCitiesRead() async throws {
        await SnapshotCache.shared.clear()
        await SnapshotCache.shared.store(try Self.storedFeed())
        Self.routes(feed: Self.plainFeed, cities: #"{"available":true,"max":2,"cities":[]}"#)
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: #"{"available":true,"max":2,"cities":[]}"#, delay: 0.6)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 503, json: "{}")
        let feed = Self.feedModel(spotify: false)
        let started = Task { await feed.start() }
        try await Task.sleep(for: .milliseconds(200))
        #expect(feed.events.count == 2, "restored before the cities read answered")
        await started.value
        #expect(Self.feedQueries() == [""])
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The cities read fails while the disk holds an All feed (other cities'
    /// shows). The plain request is home only, so that feed must not appear.
    @Test @MainActor func aFailedCitiesReadNeverShowsTheStoredAllFeed() async throws {
        await SnapshotCache.shared.clear()
        await SnapshotCache.shared.store(try Self.storedFeed(), selection: .all)
        Self.routes(feed: Self.plainFeed, cities: "{}")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 500, json: "{}")
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 503, json: "{}")
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        #expect(feed.events.isEmpty)
        #expect(!feed.showsCityPicker)
        #expect(Self.feedQueries() == [""], "falls back to the plain request")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Without cities a refresh asks the plain question.
    @Test @MainActor func aRefreshWithoutCitiesCarriesNothing() async throws {
        Self.routes(feed: Self.plainFeed, cities: #"{"available":true,"max":2,"cities":[]}"#)
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(status: 202, json: "{}")
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        StubURLProtocol.recorded = []
        await feed.requestRescan()
        let refresh = try #require(StubURLProtocol.recorded.first { $0.path == "/api/me/concerts/refresh" })
        #expect(refresh.query == "")
        feed.reset()
    }

    /// An answer for a choice the user already left is neither shown nor
    /// filed on disk under the new one.
    @Test @MainActor func anAnswerForALeftChoiceIsNotStored() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 0.4)
        let home = Task { await feed.select(.home) }
        try await Task.sleep(for: .milliseconds(100))
        await feed.select(.city(Self.chicago))
        await home.value
        #expect(feed.citySelection == .city(Self.chicago))
        #expect(await SnapshotCache.shared.load(selection: .home) == nil)
        #expect(await SnapshotCache.shared.load(selection: .city(Self.chicago)) != nil)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// A chosen city's 404 that lands after sign-out reads nothing more.
    @Test @MainActor func aLate404AfterSignOutMakesNoCityRequest() async throws {
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        defer { StubURLProtocol.sequences = [:] }
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        StubURLProtocol.sequences["/api/me/concerts"] = [.init(status: 404, json: "not found", delay: 0.4)]
        let pending = Task { await feed.select(.city(Self.chicago)) }
        try await Task.sleep(for: .milliseconds(100))
        feed.reset()
        StubURLProtocol.recorded = []
        await pending.value
        try await Task.sleep(for: .milliseconds(200))
        #expect(StubURLProtocol.recorded.isEmpty, "no cities or feed read after sign-out")
        #expect(feed.citySelection == .all)
        #expect(feed.cities.isEmpty)
        #expect(feed.error == nil)
    }

    /// Removing the chosen city while a poll is in flight must not end polling
    /// for good: the All feed is still refreshing and must keep being read.
    /// Slow (two poll intervals) because the poll interval is fixed at 10s.
    @Test @MainActor func pollingSurvivesARemovalDuringAPoll() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))   // polling restarts now
        #expect(feed.isRefreshing)
        // The next poll is slow, so it is in flight when the city goes.
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 2.0)
        try await Task.sleep(for: .seconds(10.5))
        let remaining = [try #require(feed.cities.first { $0.id == Self.la })]
        await feed.citiesDidChange(remaining)
        #expect(feed.citySelection == .all)
        #expect(feed.isRefreshing, "All is still refreshing")
        // Let the stale poll finish, then wait one interval for the next poll.
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        try await Task.sleep(for: .seconds(1))
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        #expect(Self.feedQueries().contains("cities=all"), "a poll ran for All")
        feed.reset()
        await SnapshotCache.shared.clear()
    }
}

// MARK: Retest after fix round 1: polling and its neighbours

extension SessionLifecycleTests.CitiesWireTests {
    private static let laOnly = #"{"available":true,"max":2,"cities":[{"id":"c3a7d9b2-1e64-4a08-b5f3-7e92a1d04c68","label":"Los Angeles","latitude":34.05,"longitude":-118.24,"radius_miles":25}]}"#

    /// Chicago chosen, polling live, and the next poll (at ~10s) answers only
    /// after 3s. Returns once that poll is in flight; the feed route is fast
    /// again, so whatever the test does next answers at once.
    @MainActor private static func feedWithAPollInFlight() async throws -> FeedModel {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(status: 202, json: "{}")
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        #expect(feed.isRefreshing)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 3.0)
        try await Task.sleep(for: .seconds(10.5))
        #expect(StubURLProtocol.recorded.last { $0.path == "/api/me/concerts" }?.query == "city=\(Self.chicago)",
                "the poll is in flight")
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        return feed
    }

    /// Waits out the in-flight poll, then one poll interval, and returns the
    /// feed queries sent in that interval.
    @MainActor private static func queriesOfTheNextInterval() async throws -> [String] {
        try await Task.sleep(for: .seconds(3))
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        return Self.feedQueries()
    }

    /// The order the fix-round test did not cover: the refetch after a removal
    /// answers before the stale poll does.
    @Test @MainActor func pollingSurvivesARemovalWhoseRefetchAnswersFirst() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        await feed.citiesDidChange([try #require(feed.cities.first { $0.id == Self.la })])
        #expect(feed.citySelection == .all)
        #expect(feed.isRefreshing, "All is still refreshing")
        #expect(try await Self.queriesOfTheNextInterval().contains("cities=all"), "a poll ran for All")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Two picker changes while one poll is in flight: the last choice is polled.
    @Test @MainActor func pollingFollowsTwoChoicesMadeDuringOnePoll() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        await feed.select(.home)
        await feed.select(.city(Self.la))
        #expect(feed.isRefreshing)
        let queries = try await Self.queriesOfTheNextInterval()
        #expect(queries.contains("city=\(Self.la)"), "a poll ran for the last choice")
        #expect(!queries.contains("city=\(Self.chicago)"))
        #expect(!queries.contains("city=home") && !queries.contains("home=1"))
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Sign-out while a poll is in flight: no more reads, nothing applied, and
    /// the next sign-in on the same model polls again.
    @Test @MainActor func signOutDuringAPollStopsItAndTheNextSessionPolls() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        feed.reset()
        #expect(try await Self.queriesOfTheNextInterval().isEmpty, "nothing read after sign-out")
        #expect(feed.events.isEmpty)
        #expect(!feed.isRefreshing)
        #expect(feed.cities.isEmpty)
        await feed.start()
        #expect(feed.isRefreshing)
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        #expect(Self.feedQueries().contains("cities=all"), "the next session polls")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The in-flight poll itself answers 404: back to All, and All is polled.
    @Test @MainActor func aPollThatAnswers404GoesToAllAndKeepsPolling() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        defer { StubURLProtocol.sequences = [:] }
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        StubURLProtocol.sequences["/api/me/concerts"] = [.init(status: 404, json: "not found", delay: 1.0)]
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: Self.laOnly)
        try await Task.sleep(for: .seconds(12))
        #expect(feed.citySelection == .all)
        #expect(feed.error == nil)
        #expect(feed.cities.map(\.id) == [Self.la])
        #expect(feed.isRefreshing)
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        #expect(Self.feedQueries().contains("cities=all"), "a poll ran for All")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// A refresh while a poll is in flight for the same choice: polling goes on.
    @Test @MainActor func aRefreshDuringAPollKeepsPolling() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        await feed.requestRescan()
        #expect(feed.isRefreshing)
        #expect(try await Self.queriesOfTheNextInterval().contains("city=\(Self.chicago)"), "polling went on")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// A refresh whose city answers 404 while a poll is in flight: back to
    /// All, and All is polled.
    @Test @MainActor func aRefresh404DuringAPollGoesToAllAndKeepsPolling() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(status: 404, json: "not found")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: Self.laOnly)
        await feed.requestRescan()
        #expect(feed.citySelection == .all)
        #expect(feed.error == nil)
        #expect(feed.isRefreshing, "All is still refreshing")
        #expect(try await Self.queriesOfTheNextInterval().contains("cities=all"), "a poll ran for All")
        feed.reset()
        await SnapshotCache.shared.clear()
    }
}

// MARK: Retest after fix round 2: the request's selection moving without the
// picker moving, other answer orders, and real errors still shown

extension SessionLifecycleTests.CitiesWireTests {
    private static var refreshingPlain: String {
        Self.plainFeed.replacingOccurrences(of: #""refreshing": false"#, with: #""refreshing": true"#)
    }
    private static let laCity = City(id: "c3a7d9b2-1e64-4a08-b5f3-7e92a1d04c68", label: "Los Angeles",
                                     latitude: 34.05, longitude: -118.24, radiusMiles: 25)

    /// No cities, a plain poll in flight, and the first city is added. The
    /// picker stays on All but the request moves from plain to `cities=all`.
    /// The refetch answers before the stale plain poll.
    @Test @MainActor func addingTheFirstCityDuringAPollKeepsPolling() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: Self.refreshingPlain, cities: #"{"available":true,"max":2,"cities":[]}"#)
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        #expect(feed.cities.isEmpty)
        #expect(feed.isRefreshing)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.refreshingPlain, delay: 3.0)
        try await Task.sleep(for: .seconds(10.5))
        #expect(StubURLProtocol.recorded.last { $0.path == "/api/me/concerts" }?.query == "", "the plain poll is in flight")
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        await feed.citiesDidChange([Self.laCity])
        #expect(feed.citySelection == .all)
        #expect(feed.isRefreshing, "All is refreshing")
        #expect(try await Self.queriesOfTheNextInterval().contains("cities=all"), "a poll ran for All")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// All chosen, a `cities=all` poll in flight, and the last city is
    /// removed. The request moves from `cities=all` to plain.
    @Test @MainActor func removingTheLastCityWhileOnAllDuringAPollKeepsPolling() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: Self.laOnly)
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        #expect(feed.citySelection == .all)
        #expect(feed.isRefreshing)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 3.0)
        try await Task.sleep(for: .seconds(10.5))
        #expect(StubURLProtocol.recorded.last { $0.path == "/api/me/concerts" }?.query == "cities=all", "the poll is in flight")
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.refreshingPlain)
        await feed.citiesDidChange([])
        #expect(feed.isRefreshing, "the plain feed is refreshing")
        #expect(try await Self.queriesOfTheNextInterval().contains(""), "a plain poll ran")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The other order: the new read is slower than the stale poll.
    @Test @MainActor func aChoiceWhoseReadAnswersAfterTheOldPollIsPolled() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 5.0)
        await feed.select(.city(Self.la))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        #expect(feed.citySelection == .city(Self.la))
        #expect(feed.isRefreshing)
        #expect(feed.error == nil)
        let queries = try await Self.queriesOfTheNextInterval()
        #expect(queries.contains("city=\(Self.la)"), "a poll ran for the new choice")
        #expect(!queries.contains("city=\(Self.chicago)"))
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The old poll answers with an error after the choice moved: no error
    /// shown, and the new choice is still polled.
    @Test @MainActor func anErrorFromTheOldPollIsIgnored() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 400, json: "bad", delay: 3.0)
        try await Task.sleep(for: .seconds(10.5))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        await feed.select(.city(Self.la))
        #expect(feed.error == nil)
        #expect(feed.isRefreshing)
        #expect(try await Self.queriesOfTheNextInterval().contains("city=\(Self.la)"), "a poll ran for the new choice")
        #expect(feed.error == nil)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// A load cancelled by navigation shows no error and leaves the poll alone.
    @Test @MainActor func aCancelledLoadLeavesThePollRunning() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        #expect(feed.isRefreshing)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 2.0)
        let task = Task { await feed.load() }
        try await Task.sleep(for: .seconds(0.3))
        task.cancel()
        await task.value
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        #expect(feed.error == nil)
        #expect(feed.isRefreshing)
        #expect(try await Self.queriesOfTheNextInterval().contains("city=\(Self.chicago)"), "polling went on")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Sign-out while a change of choice is reading: nothing lands, nothing polls.
    @Test @MainActor func signOutDuringAChangeOfChoiceLeavesNothing() async throws {
        let feed = try await Self.feedWithAPollInFlight()
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 2.0)
        let task = Task { await feed.select(.city(Self.la)) }
        try await Task.sleep(for: .seconds(0.5))
        feed.reset()
        await task.value
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        #expect(feed.events.isEmpty)
        #expect(feed.cities.isEmpty)
        #expect(feed.citySelection == .all)
        #expect(feed.cityStates.isEmpty)
        #expect(!feed.isRefreshing)
        #expect(try await Self.queriesOfTheNextInterval().isEmpty, "nothing read after sign-out")
        await SnapshotCache.shared.clear()
    }

    /// A real failure of the current choice's read is still shown and stops polling.
    @Test @MainActor func aRealErrorForTheCurrentChoiceIsShown() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 400, json: "bad")
        await feed.select(.city(Self.la))
        #expect(feed.error != nil, "the failure is shown")
        #expect(!feed.isRefreshing)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// A non-transient poll failure for the current choice ends polling; a
    /// transient one does not.
    @Test @MainActor func aPollFailureForTheCurrentChoiceIsNotHidden() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: try Self.text("cities-feed"), cities: try Self.text("cities-list"))
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 503, json: "busy")
        #expect(await feed.pollOnce(), "a transient failure keeps polling")
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 400, json: "bad")
        #expect(await feed.pollOnce() == false)
        #expect(!feed.isRefreshing, "a real failure stops polling")
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        #expect(Self.feedQueries().isEmpty, "no more polls")
        feed.reset()
        await SnapshotCache.shared.clear()
    }
}

// MARK: Retest after fix round 3: the cities read itself moving the request,
// and what a launch does with a plain feed on disk

extension SessionLifecycleTests.CitiesWireTests {
    /// The feed's own cities read (it runs again each time the feed appears)
    /// can move the request with no tap at all: a city added on the site, or
    /// the list turning unavailable. One test for three moves, because each
    /// costs a real poll interval.
    @Test @MainActor func aCitiesReadThatMovesTheRequestKeepsPolling() async throws {
        let unavailable = Self.laOnly.replacingOccurrences(of: #""available":true"#, with: #""available":false"#)
        await SnapshotCache.shared.clear()
        Self.routes(feed: Self.refreshingPlain, cities: #"{"available":true,"max":2,"cities":[]}"#)
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        #expect(feed.requestSelection == nil)

        // Plain poll in flight, and the read finds a city: plain -> All.
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.refreshingPlain, delay: 3.0)
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(10.5))
        #expect(Self.feedQueries() == [""], "the plain poll is in flight")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: Self.laOnly)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        await feed.start()
        #expect(feed.requestSelection == .all)
        #expect(feed.isRefreshing)

        // All is polled; with that poll in flight the list turns unavailable.
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"), delay: 3.0)
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(10.5))
        #expect(Self.feedQueries() == ["cities=all"], "one poll ran for All, and none for the old request")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: unavailable)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.refreshingPlain)
        await feed.start()
        #expect(feed.requestSelection == nil)
        #expect(feed.events.isEmpty, "nothing of the All feed is left")
        #expect(feed.isRefreshing)
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        #expect(Self.feedQueries() == [""], "one plain poll ran")

        // A chosen city answers 404 and the list read after it is unavailable:
        // the request moves twice (city -> All -> plain).
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: Self.laOnly)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.text("cities-feed"))
        await feed.start()
        await feed.select(.city(Self.la))
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(status: 404, json: "not found")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: unavailable)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.refreshingPlain)
        await feed.requestRescan()
        #expect(feed.requestSelection == nil)
        #expect(feed.error == nil)
        #expect(feed.isRefreshing)
        StubURLProtocol.recorded = []
        try await Task.sleep(for: .seconds(11))
        #expect(Self.feedQueries() == [""], "one plain poll ran")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Launch with a plain (home-only) feed on disk for an account that has
    /// cities: shown until the cities answer, then dropped, and if the feed
    /// read then fails the screen says so instead of claiming an empty city.
    @Test @MainActor func aPlainFeedOnDiskGoesOnceTheCitiesAreKnown() async throws {
        await SnapshotCache.shared.clear()
        await SnapshotCache.shared.store(try Self.storedFeed())
        Self.routes(feed: Self.plainFeed, cities: try Self.text("cities-list"))
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: try Self.text("cities-list"), delay: 0.6)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 503, json: "{}")
        let feed = Self.feedModel(spotify: false)
        let started = Task { await feed.start() }
        try await Task.sleep(for: .milliseconds(300))
        #expect(feed.events.count == 2, "shown while the cities read is out")
        await started.value
        #expect(feed.requestSelection == .all)
        #expect(feed.events.isEmpty, "home's shows are not shown as All")
        #expect(feed.isEmpty && feed.error != nil, "the failure is on screen")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The same launch with the cities read failing: nothing moved, so the
    /// plain feed stays.
    @Test @MainActor func aFailedCitiesReadKeepsThePlainFeedOnDisk() async throws {
        await SnapshotCache.shared.clear()
        await SnapshotCache.shared.store(try Self.storedFeed())
        Self.routes(feed: Self.plainFeed, cities: "{}")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 503, json: "{}")
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 503, json: "{}")
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        #expect(feed.events.count == 2)
        #expect(feed.isShowingCachedData)
        #expect(Self.feedQueries() == [""])
        feed.reset()
        await SnapshotCache.shared.clear()
    }
}

// MARK: Fix round 4: a tapped alert, and a 404 under a cancelled pull
// Every feed here answers `refreshing: false`, so nothing waits on the poll.

extension SessionLifecycleTests.CitiesWireTests {
    /// In the `cities=all` feed only; `homeToo` stands for any other show in it.
    private static let onlyAll = "1b2c3d4e5f60718293a4b5c6d7e8f900"
    private static let another = "0a1b2c3d4e5f60718293a4b5c6d7e8f9"

    private static func settledCitiesFeed() throws -> String {
        try text("cities-feed").replacingOccurrences(of: #""refreshing": true"#, with: #""refreshing": false"#)
    }

    /// Home and each city alone answer an empty feed; only All holds shows.
    private static func alertRoutes(allDelay: TimeInterval = 0) async throws {
        await SnapshotCache.shared.clear()
        routes(feed: plainFeed, cities: try text("cities-list"))
        StubURLProtocol.routes["/api/me/concerts?cities=all"] = .init(
            status: 200, json: try settledCitiesFeed(), delay: allDelay)
    }

    private static func sent(_ path: String) -> Int {
        StubURLProtocol.recorded.filter { $0.path == path }.count
    }

    @MainActor private static func wait(for done: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(5)
        while !done() {
            try #require(ContinuousClock.now < deadline, "condition not reached")
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    @MainActor private static func expectOpened(_ feed: FeedModel) {
        #expect(feed.path.count == 1)
        #expect(!feed.missingDeepLinkEvent)
        #expect(feed.citySelection == .all)
    }

    @Test @MainActor func aColdLaunchTapOpensAShowOnlyAllHolds() async throws {
        try await Self.alertRoutes()
        let feed = Self.feedModel(spotify: false)
        await feed.openEvent(withKey: Self.onlyAll)
        Self.expectOpened(feed)
        #expect(Self.feedQueries() == ["cities=all"], "the cities were read before the feed")
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// `start()` beside the tap, its cities answer landing before and after the
    /// tap's own. The tap's request is the first in both.
    @Test @MainActor func aColdLaunchTapOpensBesideStartInEitherOrder() async throws {
        let list = try Self.text("cities-list")
        for (tapDelay, startDelay) in [(0.4, 0.0), (0.0, 0.4)] {
            try await Self.alertRoutes()
            StubURLProtocol.sequences["/api/me/cities"] = [
                .init(status: 200, json: list, delay: tapDelay),
                .init(status: 200, json: list, delay: startDelay),
            ]
            let feed = Self.feedModel(spotify: false)
            let opening = Task { await feed.openEvent(withKey: Self.onlyAll) }
            try await Self.wait { Self.sent("/api/me/cities") == 1 }
            await feed.start()
            await opening.value
            Self.expectOpened(feed)
            feed.reset()
        }
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    /// The tap's cities read fails and `start()`'s answers while the tap's home
    /// read is out: that read is dropped, so it is made again for All.
    @MainActor private static func feedWhoseSelectionMovesUnderTheTap() async throws -> (FeedModel, Task<Void, Never>, Task<Void, Never>) {
        try await alertRoutes(allDelay: 1.0)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: plainFeed, delay: 0.5)
        StubURLProtocol.sequences["/api/me/cities"] = [.init(status: 500)]
        let feed = feedModel(spotify: false)
        let opening = Task { await feed.openEvent(withKey: onlyAll) }
        try await wait { feedQueries() == [""] }
        let starting = Task { await feed.start() }
        return (feed, opening, starting)
    }

    @Test @MainActor func aReadDroppedByAMovedSelectionIsMadeAgain() async throws {
        let (feed, opening, starting) = try await Self.feedWhoseSelectionMovesUnderTheTap()
        await opening.value
        await starting.value
        Self.expectOpened(feed)
        #expect(Self.feedQueries() == ["", "cities=all", "cities=all"])
        feed.reset()
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func aSignOutDuringTheSecondReadEndsTheTap() async throws {
        let (feed, opening, starting) = try await Self.feedWhoseSelectionMovesUnderTheTap()
        try await Self.wait { Self.feedQueries().count == 3 }
        feed.reset()
        StubURLProtocol.recorded = []
        await opening.value
        await starting.value
        #expect(feed.path.count == 0)
        #expect(!feed.missingDeepLinkEvent)
        #expect(StubURLProtocol.recorded.isEmpty)
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func aTapFromHomeOrOneCityMovesThePickerToAll() async throws {
        for choice in [CitySelection.home, .city(Self.la)] {
            try await Self.alertRoutes()
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            await feed.select(choice)
            #expect(feed.events.isEmpty)
            await feed.openEvent(withKey: Self.onlyAll)
            Self.expectOpened(feed)
            feed.reset()
        }
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func anOfflineTapKeepsTheFeedAndTheChoice() async throws {
        try await Self.alertRoutes()
        let cityRoute = "/api/me/concerts?city=\(Self.chicago)"
        StubURLProtocol.routes[cityRoute] = .init(status: 200, json: try Self.settledCitiesFeed())
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        StubURLProtocol.routes[cityRoute] = .init(status: 503, json: "{}")
        StubURLProtocol.recorded = []
        await feed.openEvent(withKey: "evt-not-held")
        #expect(feed.citySelection == .city(Self.chicago))
        #expect(feed.events.count == 2)
        #expect(feed.missingDeepLinkEvent)
        #expect(Self.feedQueries() == ["city=\(Self.chicago)"])
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func aShowInNoFeedStillEndsInTheBanner() async throws {
        try await Self.alertRoutes()
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.home)
        await feed.openEvent(withKey: "evt-nowhere")
        #expect(feed.missingDeepLinkEvent)
        #expect(feed.path.count == 0)
        #expect(feed.citySelection == .all)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The first tap names a show no feed has, so it would raise the banner if
    /// it carried on after being replaced.
    @Test @MainActor func aNewerTapOrSignOutDuringTheCitiesReadEndsTheTap() async throws {
        let list = try Self.text("cities-list")
        for signsOut in [true, false] {
            try await Self.alertRoutes()
            StubURLProtocol.sequences["/api/me/cities"] = [.init(status: 200, json: list, delay: 0.4)]
            let feed = Self.feedModel(spotify: false)
            let first = Task { await feed.openEvent(withKey: "evt-nowhere") }
            try await Self.wait { Self.sent("/api/me/cities") == 1 }
            if signsOut {
                feed.reset()
                StubURLProtocol.recorded = []
            } else {
                await feed.openEvent(withKey: Self.onlyAll)
            }
            await first.value
            #expect(!feed.missingDeepLinkEvent)
            #expect(feed.path.count == (signsOut ? 0 : 1))
            if signsOut { #expect(StubURLProtocol.recorded.isEmpty) }
            feed.reset()
        }
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func aNewerTapOrSignOutDuringTheReadOfAllEndsTheTap() async throws {
        for signsOut in [true, false] {
            try await Self.alertRoutes(allDelay: 0.4)
            let feed = Self.feedModel(spotify: false)
            await feed.start()
            await feed.select(.home)
            StubURLProtocol.recorded = []
            let first = Task { await feed.openEvent(withKey: Self.onlyAll) }
            try await Self.wait { Self.feedQueries().contains("cities=all") }
            if signsOut {
                feed.reset()
                StubURLProtocol.recorded = []
            } else {
                await feed.openEvent(withKey: Self.another)
            }
            await first.value
            #expect(!feed.missingDeepLinkEvent)
            #expect(feed.path.count == (signsOut ? 0 : 1), "only the newer tap's show")
            #expect(feed.citySelection == .all)
            if signsOut { #expect(StubURLProtocol.recorded.isEmpty) }
            feed.reset()
        }
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func aSpotifyTapAsksNothingAboutCities() async throws {
        try await Self.alertRoutes()
        let feed = Self.feedModel(spotify: true)
        await feed.openEvent(withKey: Self.onlyAll)
        #expect(Self.sent("/api/me/cities") == 0)
        #expect(Self.feedQueries() == [""])
        #expect(feed.missingDeepLinkEvent)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Chicago chosen, then removed elsewhere: the next read of it is a 404,
    /// and the list read that follows is slow enough to act during.
    @MainActor private static func feedWhoseCityIsGone() async throws -> (FeedModel, Task<Void, Never>) {
        try await alertRoutes()
        let feed = feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(chicago))
        StubURLProtocol.sequences["/api/me/concerts"] = [.init(status: 404, json: "not found")]
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: laOnly, delay: 0.4)
        StubURLProtocol.recorded = []
        let pull = Task { await feed.load() }
        try await wait { sent("/api/me/cities") == 1 }
        return (feed, pull)
    }

    @Test @MainActor func aCancelledPullStillEndsOnAllAfterA404() async throws {
        let (feed, pull) = try await Self.feedWhoseCityIsGone()
        pull.cancel()
        await pull.value
        #expect(feed.citySelection == .all)
        #expect(feed.cities.map(\.id) == [Self.la])
        #expect(feed.events.count == 2)
        #expect(feed.error == nil)
        feed.reset()
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    @Test @MainActor func aSignOutDuringThe404sReadsSendsNothingMore() async throws {
        let (feed, pull) = try await Self.feedWhoseCityIsGone()
        feed.reset()
        StubURLProtocol.recorded = []
        await pull.value
        #expect(StubURLProtocol.recorded.isEmpty)
        #expect(feed.events.isEmpty)
        #expect(feed.cities.isEmpty)
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }
}

// MARK: Tester, round 5: the paths of fix round 4 its own tests leave open
// Same rule: `refreshing: false` everywhere, so nothing waits on the poll.

extension SessionLifecycleTests.CitiesWireTests {
    /// The first tap names a show no feed has, so carrying on past its second
    /// read would raise the banner over the newer tap's show.
    @Test @MainActor func aNewerTapDuringTheSecondReadEndsTheFirst() async throws {
        try await Self.alertRoutes(allDelay: 0.6)
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.plainFeed, delay: 0.3)
        StubURLProtocol.sequences["/api/me/cities"] = [.init(status: 500)]
        let feed = Self.feedModel(spotify: false)
        let first = Task { await feed.openEvent(withKey: "evt-nowhere") }
        try await Self.wait { Self.feedQueries() == [""] }
        await feed.loadCities()
        #expect(feed.requestSelection == .all)
        try await Self.wait { Self.feedQueries() == ["", "cities=all"] }
        await feed.openEvent(withKey: Self.onlyAll)
        await first.value
        Self.expectOpened(feed)
        #expect(Self.feedQueries() == ["", "cities=all", "cities=all"], "the first tap reads nothing more")
        feed.reset()
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    /// Both items at once: the chosen city was removed elsewhere, and the tap's
    /// own read is the one that finds out.
    @Test @MainActor func aTapWhoseChosenCityIsGoneOpensTheShowFromAll() async throws {
        try await Self.alertRoutes()
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        StubURLProtocol.routes["/api/me/concerts?city=\(Self.chicago)"] = .init(status: 404, json: "not found")
        StubURLProtocol.routes["/api/me/cities"] = .init(status: 200, json: Self.laOnly)
        await feed.openEvent(withKey: Self.onlyAll)
        Self.expectOpened(feed)
        #expect(feed.cities.map(\.id) == [Self.la])
        #expect(feed.error == nil)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// The new cities read must not make a show already on screen wait, nor
    /// open it a second time when the cities move the feed to All.
    @Test @MainActor func aHeldShowOpensBeforeTheCitiesAreRead() async throws {
        try await Self.alertRoutes()
        let list = try Self.text("cities-list")
        // The first cities read fails, so the feed on screen is the plain one.
        StubURLProtocol.sequences["/api/me/cities"] = [
            .init(status: 500), .init(status: 200, json: list, delay: 0.4),
        ]
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: try Self.settledCitiesFeed())
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        #expect(feed.requestSelection == nil)
        StubURLProtocol.recorded = []
        let opening = Task { await feed.openEvent(withKey: Self.onlyAll) }
        try await Self.wait { Self.sent("/api/me/cities") == 1 }
        #expect(feed.path.count == 1)
        #expect(Self.feedQueries().isEmpty)
        await opening.value
        Self.expectOpened(feed)
        #expect(Self.feedQueries() == ["cities=all"])
        feed.reset()
        StubURLProtocol.sequences = [:]
        await SnapshotCache.shared.clear()
    }

    /// An account that may have cities and has none: one plain feed read, as
    /// before cities, and the banner for a show nobody holds.
    @Test @MainActor func aTapOnAnAccountWithoutCitiesReadsThePlainFeedOnce() async throws {
        await SnapshotCache.shared.clear()
        Self.routes(feed: Self.plainFeed, cities: #"{"available":true,"max":2,"cities":[]}"#)
        let feed = Self.feedModel(spotify: false)
        await feed.openEvent(withKey: "evt-nowhere")
        #expect(Self.feedQueries() == [""])
        #expect(feed.missingDeepLinkEvent)
        #expect(feed.path.count == 0)
        feed.reset()
        await SnapshotCache.shared.clear()
    }

    /// Sign-out while the last of the 404's reads, All's, is out: its shows
    /// must not land on the signed-out screen or on disk.
    @Test @MainActor func aSignOutDuringThe404sLastReadLeavesNothing() async throws {
        try await Self.alertRoutes()
        let feed = Self.feedModel(spotify: false)
        await feed.start()
        await feed.select(.city(Self.chicago))
        await SnapshotCache.shared.clear()
        StubURLProtocol.routes["/api/me/concerts?city=\(Self.chicago)"] = .init(status: 404, json: "not found")
        StubURLProtocol.routes["/api/me/concerts?cities=all"] = .init(
            status: 200, json: try Self.settledCitiesFeed(), delay: 0.4)
        StubURLProtocol.recorded = []
        let pull = Task { await feed.load() }
        try await Self.wait { Self.feedQueries().contains("cities=all") }
        feed.reset()
        StubURLProtocol.recorded = []
        await pull.value
        #expect(StubURLProtocol.recorded.isEmpty)
        #expect(feed.events.isEmpty)
        #expect(await SnapshotCache.shared.load(selection: .all) == nil)
        await SnapshotCache.shared.clear()
    }
}
