import Foundation
import Testing

@testable import ConcertFinder

/// A canned HTTP layer, injected through `APIClient`'s existing `session`
/// parameter so no production call site changes.
///
/// `nonisolated(unsafe)` on the route table: `URLProtocol` is registered as a
/// class, so there is no instance to hang configuration off. The suite below
/// is `.serialized` for exactly this reason — the table is process-wide and
/// two tests rewriting it concurrently would be a flake with no obvious cause.
final class StubURLProtocol: URLProtocol {
    struct Route: Sendable {
        let status: Int
        let body: Data

        init(status: Int, json: String = "") {
            self.status = status
            self.body = Data(json.utf8)
        }
    }

    nonisolated(unsafe) static var routes: [String: Route] = [:]

    /// Every request this stub answered, in order, with its body. A test that
    /// asserts on what was *sent* resets this first.
    struct Recorded: Sendable {
        let method: String
        let path: String
        let body: Data?
        let authorization: String?
    }

    nonisolated(unsafe) static var recorded: [Recorded] = []

    /// `URLSession` moves `httpBody` into `httpBodyStream` before a protocol
    /// sees the request, so reading `httpBody` alone sees no body for every
    /// request — which would make a "the body is missing" test pass on a
    /// client that sends one.
    private static func bodyData(of request: URLRequest) -> Data? {
        if let body = request.httpBody { return body }
        guard let stream = request.httpBodyStream else { return nil }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let read = stream.read(&buffer, maxLength: buffer.count)
            if read <= 0 { break }
            data.append(buffer, count: read)
        }
        return data
    }

    /// A session wired to this stub and nothing else. Ephemeral so no response
    /// is cached between tests.
    static func session() -> URLSession {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [StubURLProtocol.self]
        return URLSession(configuration: configuration)
    }

    /// Not named `client`: `URLProtocol` already has an instance property by
    /// that name, and `startLoading` below depends on resolving to it.
    static func makeClient(tokens: any TokenStore) -> APIClient {
        APIClient(
            baseURL: URL(string: "https://stub.invalid")!,
            tokens: tokens,
            session: session()
        )
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let url = request.url ?? URL(string: "https://stub.invalid")!
        // An unrouted path answers 500 rather than hanging: a test that
        // forgot a route should fail, not time out.
        let route = Self.routes[url.path] ?? Route(status: 500)
        Self.recorded.append(Recorded(
            method: request.httpMethod ?? "GET",
            path: url.path,
            body: Self.bodyData(of: request),
            authorization: request.value(forHTTPHeaderField: "Authorization")
        ))
        let response = HTTPURLResponse(
            url: url,
            statusCode: route.status,
            httpVersion: "HTTP/1.1",
            headerFields: ["Content-Type": "application/json"]
        )!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: route.body)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

actor StubTokenStore: TokenStore {
    private var token: String?
    private(set) var didClear = false

    init(token: String? = "session-token") {
        self.token = token
    }

    func currentToken() async -> String? { token }

    func clear() async {
        token = nil
        didClear = true
    }
}

/// Records that the handler fired, separately from the handler itself, so a
/// test can drop every reference to the handler and still observe it.
final class ExpiryFlag: @unchecked Sendable {
    private let lock = NSLock()
    private var value = false

    var didFire: Bool {
        lock.lock()
        defer { lock.unlock() }
        return value
    }

    func fire() {
        lock.lock()
        value = true
        lock.unlock()
    }
}

/// A counter a `@MainActor` callback can bump. A captured local `var` would
/// work too, but a box keeps the closure's isolation the only thing under test.
@MainActor
final class CallCounter {
    var value = 0
}

final class RecordingInvalidationHandler: SessionInvalidationHandler, @unchecked Sendable {
    private let flag: ExpiryFlag

    init(flag: ExpiryFlag) { self.flag = flag }

    func sessionDidExpire() async { flag.fire() }
}

@Suite(.serialized)
struct SessionLifecycleTests {

    // MARK: - Fixtures

    private static let concertsJSON = """
    {
      "location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50, "is_default": true},
      "count": 1,
      "events": [{
        "event_key": "evt-1",
        "date": "2099-06-01T20:00:00Z",
        "venue": "9:30 Club",
        "city": "Washington",
        "state": "DC",
        "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "d1"}],
        "links": []
      }],
      "facets": {"genres": [], "venues": []},
      "computed_at": "2099-05-30T12:00:00Z",
      "refreshing": false,
      "complete": true
    }
    """

    private static let savedJSON = """
    {
      "count": 1,
      "events": [{
        "event_key": "evt-1",
        "date": "2099-06-01T20:00:00Z",
        "venue": "9:30 Club",
        "city": "Washington",
        "state": "DC",
        "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "d1", "saved": true}],
        "links": []
      }]
    }
    """

    /// A saved show the feed does not contain — the ordinary case, not an edge
    /// one: the feed is a filtered window on the next few months near one
    /// location, and a save outlives all three of those. This is the shape
    /// CF-B4 was about, so the fixture keeps its key deliberately distinct
    /// from `concertsJSON`'s `evt-1`.
    private static let savedOnlyJSON = """
    {
      "count": 1,
      "events": [{
        "event_key": "evt-saved-only",
        "date": "2099-07-04T20:00:00Z",
        "venue": "Black Cat",
        "city": "Washington",
        "state": "DC",
        "acts": [{"artist": {"id": "a9", "name": "Bikini Kill"}, "dedup_key": "d9", "saved": true}],
        "links": []
      }]
    }
    """

    private static let artistsJSON = """
    {"artists": [{"id": "a1", "name": "Turnstile", "genres": ["hardcore punk"]}]}
    """

    private static let locationJSON = """
    {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50,
     "display_name": "Washington, DC", "is_default": false}
    """

    /// What `GET /me/location` answers for someone who has never chosen one:
    /// the deployment's fallback city, flagged as such.
    private static let defaultLocationJSON = """
    {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50, "is_default": true}
    """

    private static func signedInRoutes() {
        StubURLProtocol.routes = [
            "/api/me/concerts": .init(status: 200, json: concertsJSON),
            "/api/me/saved-concerts": .init(status: 200, json: savedJSON),
            "/api/me/subscribed-artists": .init(status: 200, json: artistsJSON),
            "/api/me/location": .init(status: 200, json: locationJSON),
        ]
    }

    // MARK: - P1-1

    /// The bug: `invalidationHandler` was `weak` and the only object holding
    /// the bridge was the `setInvalidationHandler` call itself, so it was
    /// deallocated before the first request. A 401 then cleared the Keychain
    /// and left `auth.state` on `.signedIn` forever.
    ///
    /// The handler here is constructed inline on purpose — nothing but the
    /// client retains it, which is exactly the arrangement that used to fail.
    @Test func aRejectedSessionReachesTheInvalidationHandler() async {
        StubURLProtocol.routes = ["/api/auth/me": .init(status: 401)]
        let flag = ExpiryFlag()
        let tokens = StubTokenStore()
        let api = StubURLProtocol.makeClient(tokens: tokens)
        await api.setInvalidationHandler(RecordingInvalidationHandler(flag: flag))

        do {
            _ = try await api.me()
            Issue.record("a 401 should have thrown")
        } catch {
            #expect(error as? APIError == .unauthorized)
        }

        #expect(flag.didFire)
        let cleared = await tokens.didClear
        #expect(cleared)
    }

    // MARK: - P1-2

    @Test @MainActor func signOutEmptiesEveryModel() async {
        Self.signedInRoutes()
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())

        let feed = FeedModel(api: api)
        let saved = SavedModel(api: api)
        let artists = ArtistsModel(api: api)
        let location = LocationModel(api: api)

        await feed.load()
        await feed.refreshLocationState()
        await saved.load()
        await artists.load()
        await location.load()

        #expect(!feed.events.isEmpty)
        #expect(feed.computedAt != nil)
        #expect(!saved.events.isEmpty)
        #expect(!artists.subscribed.isEmpty)
        #expect(location.location != nil)
        #expect(!location.cityQuery.isEmpty)

        feed.reset()
        saved.reset()
        artists.reset()
        location.reset()

        #expect(feed.events.isEmpty)
        #expect(feed.computedAt == nil)
        #expect(feed.error == nil)
        #expect(!feed.isUsingFallbackLocation)
        #expect(saved.events.isEmpty)
        #expect(artists.subscribed.isEmpty)
        #expect(artists.results.isEmpty)
        #expect(location.location == nil)
        #expect(location.cityQuery.isEmpty)
    }

    /// Filters are one account's view of another account's facets, so the
    /// persisted blob has to go with everything else — otherwise the next
    /// person to sign in on this device opens an empty feed they did not
    /// filter.
    @Test @MainActor func resettingTheFeedClearsThePersistedFilters() async {
        Self.signedInRoutes()
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        var filters = Filters.empty
        filters.genre = "hardcore punk"
        FilterStore.save(filters)
        #expect(FilterStore.load() == filters)

        feed.reset()

        #expect(feed.filters == .empty)
        #expect(FilterStore.load() == .empty)
    }

    // MARK: - P1-5

    @Test @MainActor func aDeepLinkPushesTheEventItNames() async {
        Self.signedInRoutes()
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await feed.load()

        await feed.openEvent(withKey: "evt-1")

        #expect(feed.path.count == 1)
        #expect(!feed.missingDeepLinkEvent)
    }

    /// A key the feed cannot produce even after a fetch is the case that used
    /// to land the user on an unchanged feed with no explanation at all.
    @Test @MainActor func anUnresolvableDeepLinkSaysSoInsteadOfPushingNothing() async {
        Self.signedInRoutes()
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await feed.load()

        await feed.openEvent(withKey: "evt-does-not-exist")

        #expect(feed.path.isEmpty)
        #expect(feed.missingDeepLinkEvent)
    }

    // MARK: - P1-6

    @Test @MainActor func savingACityNotifiesTheFeed() async {
        Self.signedInRoutes()
        let location = LocationModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let calls = CallCounter()
        location.onLocationChanged = { calls.value += 1 }

        location.cityQuery = "Washington, DC"
        await location.saveCity()

        #expect(calls.value == 1)
    }

    // MARK: - P1-7

    /// A 429 is the server's answer, not a failure: it says when the throttle
    /// lifts and which limit was hit. It used to be stored in `error` and
    /// never rendered anywhere.
    @Test @MainActor func aRefusedRescanKeepsItsReasonOutOfTheErrorSlot() async {
        Self.signedInRoutes()
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(
            status: 429,
            json: #"{"retry_after": "2099-01-01T00:00:00Z", "reason": "daily upstream quota exhausted"}"#
        )
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.requestRescan()

        #expect(feed.rescanRefusal?.reason == "daily upstream quota exhausted")
        #expect(feed.rescanRefusal?.until != nil)
        #expect(feed.error == nil)
        // `retryAfter` outranks everything: a scan asked for before it lifts
        // comes back capped by construction.
        #expect(!feed.canRescan)
    }

    @Test @MainActor func anAcceptedRescanRereadsTheSnapshot() async {
        Self.signedInRoutes()
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(status: 200, json: "{}")
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.requestRescan()

        #expect(feed.rescanRefusal == nil)
        #expect(!feed.events.isEmpty)
    }

    /// The bug: `canRescan` compares `retryAfter` against `Date()` inside a
    /// computed property, and a clock reaching an instant is not a change
    /// Observation can see. Nothing was published, so the view was never
    /// asked to redraw and the button sat disabled past its own deadline
    /// until a tab switch or a relaunch happened along — the user waited out
    /// the window and was told to keep waiting.
    ///
    /// Asserted the way SwiftUI reads it: inside `withObservationTracking`,
    /// waiting to be *told*. Polling `feed.canRescan` in a loop passes
    /// against the bug — a direct read re-evaluates `Date()` every time, so
    /// the model's answer was always right and only the screen was wrong.
    @Test @MainActor func theRescanButtonReEnablesWhenTheThrottleLifts() async throws {
        Self.signedInRoutes()
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let until = formatter.string(from: Date().addingTimeInterval(0.3))
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(
            status: 429,
            json: #"{"retry_after": "\#(until)", "reason": "you just refreshed"}"#
        )
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.requestRescan()
        #expect(!feed.canRescan)
        #expect(feed.rescanRefusal != nil)

        // Nothing below touches the model: no request, no property set. The
        // timer is the only thing that can redraw the button.
        let redrawn = ExpiryFlag()
        withObservationTracking { _ = feed.canRescan } onChange: { redrawn.fire() }

        let deadline = Date().addingTimeInterval(5)
        while !redrawn.didFire, Date() < deadline {
            try await Task.sleep(for: .milliseconds(20))
        }

        #expect(redrawn.didFire)
        #expect(feed.canRescan)
        // Retired, not merely stepped over: a past instant guards nothing, and
        // holding one keeps "Daily limit reached" over a feed that has reset.
        #expect(feed.retryAfter == nil)
        // The banner named the same instant, so it goes when the instant does
        // rather than contradicting the button above it.
        #expect(feed.rescanRefusal == nil)
    }

    /// The other half, and the one that must not regress: the guard may wake
    /// late, never early. A rescan asked for before the window lifts is
    /// capped by construction and comes back as another 429.
    @Test @MainActor func anUnexpiredThrottleStillBlocksTheRescan() async throws {
        Self.signedInRoutes()
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let until = formatter.string(from: Date().addingTimeInterval(3))
        StubURLProtocol.routes["/api/me/concerts/refresh"] = .init(
            status: 429,
            json: #"{"retry_after": "\#(until)", "reason": "daily upstream quota exhausted"}"#
        )
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.requestRescan()
        try await Task.sleep(for: .milliseconds(300))

        #expect(!feed.canRescan)
        #expect(feed.retryAfter != nil)
    }

    // MARK: - P3-1

    /// Nothing may sit waiting on a scan of a city the user never named.
    ///
    /// Login no longer pre-warms a snapshot for a user with no location of
    /// their own, so the *feed read* is what enqueues the scan — and a scan
    /// is up to five minutes and a chunk of a 250-call daily allowance, all
    /// of it thrown away the moment they set their real city, which produces
    /// a fresh `location_key` with no snapshot and a second full scan.
    @Test @MainActor func aFirstRunAsksWhereYouAreBeforeItReadsTheFeed() async {
        await SnapshotCache.shared.clear()
        FirstRunTracker.reset()
        StubURLProtocol.routes = [
            "/api/me/concerts": .init(status: 200, json: Self.concertsJSON),
            "/api/me/location": .init(status: 200, json: Self.defaultLocationJSON),
        ]
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.start()

        #expect(feed.isAwaitingLocation)
        #expect(feed.isFirstRun, "the first-run screen has to render the question it is asking")
        #expect(feed.events.isEmpty, "the feed must not be read, because reading it starts the scan")
        // The question is asked, but the fallback coordinates are still known
        // — the signed-out backdrop has somewhere to search in the meantime.
        #expect(feed.searchOrigin != nil)

        await feed.continueWithoutLocation()

        #expect(!feed.isAwaitingLocation)
        #expect(!feed.events.isEmpty, "declining the question must not be a dead end")

        FirstRunTracker.reset()
        await SnapshotCache.shared.clear()
    }

    /// The gate is first-run only. Someone who has been using the app for
    /// months and never set a location still has a feed, and withholding it
    /// until they answer a question would be a worse bug than the one above.
    @Test @MainActor func anEstablishedUserWithNoLocationStillGetsTheirFeed() async {
        await SnapshotCache.shared.clear()
        FirstRunTracker.reset()
        FirstRunTracker.markCompleted()
        StubURLProtocol.routes = [
            "/api/me/concerts": .init(status: 200, json: Self.concertsJSON),
            "/api/me/location": .init(status: 200, json: Self.defaultLocationJSON),
        ]
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.start()

        #expect(!feed.isAwaitingLocation)
        #expect(!feed.isFirstRun)
        #expect(!feed.events.isEmpty)
        #expect(feed.isUsingFallbackLocation, "the banner asking them to set one still applies")

        FirstRunTracker.reset()
        await SnapshotCache.shared.clear()
    }

    // MARK: - P3-4

    /// Raised on the first settled scan with results in it, and never again —
    /// the system dialog behind it is a one-shot, so "once ever" is the whole
    /// contract.
    @Test @MainActor func theSoftPushPromptIsRaisedOnceEver() async {
        await SnapshotCache.shared.clear()
        FirstRunTracker.reset()
        Self.signedInRoutes()
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await feed.load()
        #expect(feed.isShowingPushPrompt)
        #expect(FirstRunTracker.hasOfferedPushPrompt)

        // Dismissed without accepting. A second load must not ask again:
        // silence is an answer.
        feed.isShowingPushPrompt = false
        await feed.load()
        #expect(!feed.isShowingPushPrompt)

        FirstRunTracker.reset()
        await SnapshotCache.shared.clear()
    }

    // MARK: - P3-5

    /// A hint the user dismissed was postponed rather than dismissed if it
    /// comes back on the next launch, and the user has no way to tell the
    /// difference except by dismissing it again.
    @Test func theSaveVersusSubscribeHintStaysDismissed() {
        HintStore.reset()
        #expect(!HintStore.isDismissed(.saveVersusSubscribe))

        HintStore.dismiss(.saveVersusSubscribe)
        #expect(HintStore.isDismissed(.saveVersusSubscribe))

        // Sign-out clears it, so the next account on this device is
        // introduced to the pair too.
        HintStore.reset()
        #expect(!HintStore.isDismissed(.saveVersusSubscribe))
    }

    // MARK: - CF-B4: the detail screen reads and writes the same list

    /// Both models loaded, holding different shows — the arrangement the whole
    /// bug lived in.
    @MainActor
    private static func loadedModels() async -> (feed: FeedModel, saved: SavedModel) {
        signedInRoutes()
        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: savedOnlyJSON)
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await feed.load()
        await saved.load()
        return (feed, saved)
    }

    /// The resolution rule itself. `EventDetailView` used to read `FeedModel`
    /// unconditionally, so a card pushed from Saved for a show the feed does
    /// not carry resolved to nothing and rendered the immutable copy the list
    /// had handed it.
    @Test @MainActor func aShowOnlyTheSavedListHoldsResolvesToTheSavedList() async {
        let (feed, saved) = await Self.loadedModels()

        let owner = EventStores.owner(of: "evt-saved-only", among: [feed, saved])

        #expect(owner === saved)
        // And the feed still wins for its own, so this did not simply move the
        // bug to the other screen.
        #expect(EventStores.owner(of: "evt-1", among: [feed, saved]) === feed)
        // An event no loaded list holds resolves to nothing rather than being
        // quietly handed to one of them.
        #expect(EventStores.owner(of: "evt-nowhere", among: [feed, saved]) == nil)
    }

    /// The bug itself, kept as a test rather than as prose.
    ///
    /// This is exactly what the detail screen used to do — write the save into
    /// `FeedModel` because that is the only model it held — and it is silent
    /// from every angle: the request goes out, the server agrees, `FeedModel`
    /// reports no error, and the one list that could have shown the user
    /// anything never hears about it. Nothing here fails; that was the problem.
    @Test @MainActor func writingASavedOnlyShowIntoTheFeedMovesNothing() async throws {
        let (feed, saved) = await Self.loadedModels()
        StubURLProtocol.routes["/api/me/saved-concerts/d9"] = .init(status: 200)
        let act = try #require(saved.event(withKey: "evt-saved-only")?.acts.first)

        await feed.toggleSave(act: act)

        #expect(feed.event(withKey: "evt-saved-only") == nil)
        #expect(feed.error == nil)
        // Still filled. A screen reading the feed renders this, so the
        // bookmark sat still through a save that was succeeding.
        #expect(saved.event(withKey: "evt-saved-only")?.acts.first?.isSaved == true)
    }

    /// The Done-when, checked the way the screen actually reads: resolve the
    /// store, toggle through it, read the bookmark back out of it.
    ///
    /// Asserting on `saved.events` directly would pass even with the bug
    /// restored — the bug was never that `SavedModel` could not flip a flag,
    /// it was that the screen was looking at `FeedModel` while it did.
    @Test @MainActor func unsavingFromASavedOnlyShowFlipsItsBookmark() async throws {
        let (feed, saved) = await Self.loadedModels()
        StubURLProtocol.routes["/api/me/saved-concerts/d9"] = .init(status: 200)

        let store = EventStores.owner(of: "evt-saved-only", among: [feed, saved])
        let act = try #require(store?.event(withKey: "evt-saved-only")?.acts.first)
        #expect(act.isSaved)

        await store?.toggleSave(act: act)

        let after = store?.event(withKey: "evt-saved-only")?.acts.first
        #expect(after?.isSaved == false)
        // The card has to survive its own unsave. Clearing the flag used to be
        // spelled as removing the act, which on a single-act show takes the
        // event with it — and a detail screen whose event vanishes falls back
        // to the pushed copy, whose bookmark is still filled.
        #expect(saved.events.contains { $0.eventKey == "evt-saved-only" })
        #expect(saved.error == nil)
    }

    /// The other half of optimism: a flip the server refuses has to come back.
    /// A control that says it saved something it did not is worse than a slow
    /// one, and this path had no rollback at all because it had no flip.
    @Test @MainActor func aRefusedUnsavePutsTheBookmarkBack() async throws {
        let (feed, saved) = await Self.loadedModels()
        StubURLProtocol.routes["/api/me/saved-concerts/d9"] = .init(status: 500)

        let store = EventStores.owner(of: "evt-saved-only", among: [feed, saved])
        let act = try #require(store?.event(withKey: "evt-saved-only")?.acts.first)

        await store?.toggleSave(act: act)

        #expect(store?.event(withKey: "evt-saved-only")?.acts.first?.isSaved == true)
        // Silent rollback is the failure mode the banner exists for: without
        // an error the bookmark springing back is the only thing the user sees.
        #expect(saved.error != nil)
    }

    /// The bell sits on the same row and had the identical fault. Fixing only
    /// the bookmark would leave one of the two controls writing into a list
    /// the screen is not reading.
    @Test @MainActor func subscribingFromASavedOnlyShowFlipsItsBell() async throws {
        let (feed, saved) = await Self.loadedModels()
        StubURLProtocol.routes["/api/me/subscribed-artists/a9"] = .init(status: 200)

        let store = EventStores.owner(of: "evt-saved-only", among: [feed, saved])
        let act = try #require(store?.event(withKey: "evt-saved-only")?.acts.first)
        #expect(!act.isSubscribed)

        await store?.toggleSubscribe(act: act)

        #expect(store?.event(withKey: "evt-saved-only")?.acts.first?.isSubscribed == true)
        #expect(saved.error == nil)
    }

    // MARK: - CF-42: a subscription carries the artist's name

    /// The `display_name` of every subscribe POST, in order. Failing to decode
    /// one counts as no name, so a POST without a body reads as `nil`.
    private static func subscribedNames() -> [String?] {
        struct Body: Decodable { let display_name: String? }
        return StubURLProtocol.recorded
            .filter { $0.method == "POST" && $0.path.hasPrefix("/api/me/subscribed-artists/") }
            .map { record in
                record.body.flatMap { try? JSONDecoder().decode(Body.self, from: $0) }?.display_name
            }
    }

    /// The feed card and the event detail screen both subscribe through
    /// `FeedModel`. Build 2 sent no body here, and the Artists screen then
    /// listed the subscription with no name.
    @Test @MainActor func subscribingFromTheFeedSendsTheArtistsName() async throws {
        Self.signedInRoutes()
        StubURLProtocol.routes["/api/me/subscribed-artists/a1"] = .init(status: 200)
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await feed.load()
        let act = try #require(feed.event(withKey: "evt-1")?.acts.first)
        StubURLProtocol.recorded = []

        await feed.toggleSubscribe(act: act)

        #expect(Self.subscribedNames() == ["Turnstile"])
        #expect(feed.error == nil)
    }

    @Test @MainActor func subscribingFromSavedSendsTheArtistsName() async throws {
        let (_, saved) = await Self.loadedModels()
        StubURLProtocol.routes["/api/me/subscribed-artists/a9"] = .init(status: 200)
        let act = try #require(saved.event(withKey: "evt-saved-only")?.acts.first)
        StubURLProtocol.recorded = []

        await saved.toggleSubscribe(act: act)

        #expect(Self.subscribedNames() == ["Bikini Kill"])
    }

    /// The trap path. The Artists screen *looked* fixed on build 2, because
    /// `toggle` appends the search result (which has the name) to its own
    /// list. The POST was as bare as the feed's, so the next `load()` read a
    /// blank row back. Asserting on `model.subscribed` right after the tap
    /// passes on the broken build; what was sent is what survives a reload.
    @Test @MainActor func subscribingFromArtistsSearchSendsTheArtistsName() async {
        Self.signedInRoutes()
        StubURLProtocol.routes["/api/me/subscribed-artists/tm:K8vZ9171"] = .init(status: 200)
        let model = ArtistsModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        StubURLProtocol.recorded = []

        await model.toggle(SubscribedArtist(id: "tm:K8vZ9171", name: "Fugazi", genres: nil))

        #expect(Self.subscribedNames() == ["Fugazi"])
        #expect(model.error == nil)
    }
}
