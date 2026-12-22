import Foundation
import Network
import SwiftUI
import UIKit
import Vision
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
        /// Seconds to wait before answering, for a test that needs a request
        /// genuinely in flight.
        let delay: TimeInterval
        let headers: [String: String]

        init(status: Int, json: String = "", delay: TimeInterval = 0, headers: [String: String] = [:]) {
            self.headers = headers
            self.status = status
            self.body = Data(json.utf8)
            self.delay = delay
        }
    }

    nonisolated(unsafe) static var routes: [String: Route] = [:]

    /// Answers used once, in order, ahead of `routes`, for a test whose second
    /// request to a path must differ from its first (CF-B47: a 404, then a 200).
    nonisolated(unsafe) static var sequences: [String: [Route]] = [:]

    /// Every request this stub answered, in order, with its body. A test that
    /// asserts on what was *sent* resets this first.
    struct Recorded: Sendable {
        let method: String
        let path: String
        /// The raw query string, "" when there is none.
        let query: String
        let body: Data?
        let authorization: String?
        /// The path as sent, percent-encoding and all, with any query.
        let target: String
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
        // "METHOD /path" wins over "/path", for a route that answers a GET and
        // a POST differently (CF-B47: /me/cities).
        // "/path?query" wins over both, for a read whose answer depends on
        // what it asks (CF-B47: the home feed and the `cities=all` one).
        var route = url.query.flatMap { Self.routes["\(url.path)?\($0)"] }
            ?? Self.routes["\(request.httpMethod ?? "GET") \(url.path)"] ?? Self.routes[url.path] ?? Route(status: 500)
        if var queued = Self.sequences[url.path], !queued.isEmpty {
            route = queued.removeFirst()
            Self.sequences[url.path] = queued
        }
        Self.recorded.append(Recorded(
            method: request.httpMethod ?? "GET",
            path: url.path,
            query: url.query ?? "",
            body: Self.bodyData(of: request),
            authorization: request.value(forHTTPHeaderField: "Authorization"),
            target: url.path(percentEncoded: true) + (url.query().map { "?\($0)" } ?? "")
        ))
        let response = HTTPURLResponse(
            url: url,
            statusCode: route.status,
            httpVersion: "HTTP/1.1",
            headerFields: ["Content-Type": "application/json"].merging(route.headers) { _, new in new }
        )!
        nonisolated(unsafe) let me = self
        let answer = {
            guard !me.stopped.value else { return }
            me.client?.urlProtocol(me, didReceive: response, cacheStoragePolicy: .notAllowed)
            me.client?.urlProtocol(me, didLoad: route.body)
            me.client?.urlProtocolDidFinishLoading(me)
        }
        if route.delay > 0 {
            DispatchQueue.global().asyncAfter(deadline: .now() + route.delay, execute: answer)
        } else {
            answer()
        }
    }

    final class Flag: @unchecked Sendable {
        private let lock = NSLock()
        private var flag = false
        var value: Bool { get { lock.withLock { flag } } set { lock.withLock { flag = newValue } } }
    }
    let stopped = Flag()

    override func stopLoading() { stopped.value = true }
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
        saved.widget = RecordingWidget()  // an open gate, as in a signed-in session (CF-B46)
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
        saved.widget = RecordingWidget()  // an open gate, as in a signed-in session (CF-B46)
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

    // MARK: - CF-B43: show status on the screens a tap opens

    private static func oneShow(
        key: String = "evt-1", dedupKey: String = "d1", status: String? = nil, from: String? = nil
    ) -> String {
        let extra = (status.map { ", \"status\": \"\($0)\"" } ?? "")
            + (from.map { ", \"rescheduled_from\": \"\($0)\"" } ?? "")
        return """
        {
          "location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50},
          "count": 1,
          "events": [{
            "event_key": "\(key)", "date": "2099-06-01T20:00:00Z",
            "venue": "Black Cat", "city": "Washington", "state": "DC",
            "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "\(dedupKey)", "saved": true\(extra)}],
            "links": [{"source": "ticketmaster", "url": "https://www.ticketmaster.com/event/x"}]\(extra)
          }],
          "facets": {"genres": [], "venues": []},
          "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true
        }
        """
    }

    /// Both lists loaded with the given bodies.
    @MainActor
    private static func models(feed feedJSON: String, saved savedJSON: String) async -> (FeedModel, SavedModel, APIClient) {
        signedInRoutes()
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: feedJSON)
        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: savedJSON)
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let feed = FeedModel(api: api)
        let saved = SavedModel(api: api)
        saved.widget = RecordingWidget()  // an open gate, as in a signed-in session (CF-B46)
        await feed.load()
        await saved.load()
        return (feed, saved, api)
    }

    /// The words the real detail screen draws, read back off its pixels. The
    /// screen picks its copy of the event in a private property, so asserting
    /// on a model would miss which copy it shows.
    @MainActor
    private static func detailText(_ event: Event, feed: FeedModel, saved: SavedModel, api: APIClient) throws -> String {
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        return try drawnText(of: EventDetailView(event: event)
            .environment(auth).environment(feed).environment(saved))
    }

    @MainActor
    private static func drawnText<V: View>(of content: V) throws -> String {
        let root = content.environment(\.colorScheme, .light)
        let size = CGSize(width: 400, height: 900)
        let controller = UIHostingController(rootView: root)
        let window = UIWindow(frame: CGRect(origin: .zero, size: size))
        window.rootViewController = controller
        window.isHidden = false
        defer { window.isHidden = true }
        controller.view.frame = window.bounds
        controller.view.layoutIfNeeded()
        let format = UIGraphicsImageRendererFormat()
        format.scale = 3
        let image = UIGraphicsImageRenderer(size: size, format: format).image { _ in
            controller.view.drawHierarchy(in: window.bounds, afterScreenUpdates: true)
        }
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.recognitionLanguages = ["en-US"]
        try VNImageRequestHandler(cgImage: try #require(image.cgImage)).perform([request])
        return (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: "\n")
    }

    /// The control for the tests below: a normal show offers both.
    @Test @MainActor func theDetailScreenOfANormalShowOffersTicketsAndCalendar() async throws {
        let (feed, saved, api) = await Self.models(feed: Self.oneShow(), saved: Self.oneShow())
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Tickets"), "\(text)")
        #expect(text.contains("Add to Calendar"), "\(text)")
        #expect(!text.contains("Canceled"), "\(text)")
    }

    @Test @MainActor func aCanceledShowOnlySavedHoldsOpensWithItsLabelAndNoTickets() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.concertsJSON, saved: Self.oneShow(key: "evt-saved-only", dedupKey: "d9", status: "canceled"))
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Canceled"), "\(text)")
        #expect(text.contains("Event page"), "\(text)")
        #expect(text.contains("Directions"), "\(text)")
        #expect(!text.contains("Tickets"), "\(text)")
        #expect(!text.contains("Add to Calendar"), "\(text)")
    }

    /// `rescheduled_from` is sent on the saved list only, so when the feed
    /// holds the show too its copy has no label to give.
    @Test @MainActor func aMovedSaveTheFeedAlsoHoldsOpensFromSavedWithItsLabel() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.oneShow(), saved: Self.oneShow(status: "rescheduled", from: "2099-05-04"))
        let pushed = try #require(saved.events.first)
        #expect(pushed.statusLabel?.hasPrefix("Rescheduled") == true)
        let text = try Self.detailText(pushed, feed: feed, saved: saved, api: api)
        #expect(text.contains("Rescheduled"), "\(text)")
    }

    /// A notice exists because the status changed after the feed was last
    /// read, and the key does not change with it: the loaded copy is stale.
    @Test @MainActor func aNoticeTapOnAnAlreadyLoadedShowShowsItsNewStatus() async throws {
        let (feed, saved, api) = await Self.models(feed: Self.oneShow(), saved: Self.oneShow())
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.oneShow(status: "canceled"))
        let link = try #require(PushDeepLink(userInfo: ["event_key": "evt-1"]))

        await feed.openEvent(withKey: link.eventKey)

        #expect(feed.path.count == 1)
        let text = try Self.detailText(try #require(feed.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Canceled"), "\(text)")
        #expect(!text.contains("Add to Calendar"), "\(text)")
    }

    /// A notice whose show has since moved names a key no list holds.
    @Test @MainActor func aNoticeTapOnAShowThatMovedSaysSo() async throws {
        let (feed, _, _) = await Self.models(
            feed: Self.oneShow(key: "evt-new-day"), saved: Self.oneShow(key: "evt-new-day"))

        await feed.openEvent(withKey: "evt-old-day")

        #expect(feed.path.count == 0)
        #expect(feed.missingDeepLinkEvent)
    }

    /// A notice for a saved show the feed does not hold opens it from Saved,
    /// with the label Saved knows.
    @Test @MainActor func aNoticeForASavedShowOutsideTheFeedOpensItFromSaved() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.concertsJSON, saved: Self.oneShow(key: "evt-saved-only", dedupKey: "d9", status: "canceled"))

        await feed.openEvent(withKey: "evt-saved-only", saved: saved)

        #expect(!feed.missingDeepLinkEvent)
        #expect(feed.path.count == 1)
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Canceled"), "\(text)")
    }

    @Test @MainActor func aNoticeTapWhoseReloadFailsOpensWhatIsLoaded() async throws {
        let (feed, saved, _) = await Self.models(feed: Self.oneShow(), saved: Self.oneShow())
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 500)

        await feed.openEvent(withKey: "evt-1", saved: saved)

        #expect(feed.path.count == 1)
        #expect(!feed.missingDeepLinkEvent)
    }

    /// Neither list has it, and the feed is empty: the banner must still show.
    @Test @MainActor func theMissingShowBannerShowsOnAnEmptyFeed() async throws {
        FirstRunTracker.markCompleted()
        defer { FirstRunTracker.reset() }
        let empty = Self.oneShow().replacingOccurrences(of: "\"count\": 1", with: "\"count\": 0")
        let (feed, saved, api) = await Self.models(feed: Self.emptyFeedJSON(from: empty), saved: Self.emptyFeedJSON(from: empty))
        await feed.openEvent(withKey: "nope", saved: saved)
        #expect(feed.events.isEmpty)
        #expect(feed.missingDeepLinkEvent)
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        let text = try Self.drawnText(of: FeedView()
            .environment(auth).environment(feed).environment(saved)
            .environment(AppContainer()).environment(PushRegistrar(api: api)))
        #expect(text.contains("Show not in your feed"), "\(text)")
    }

    private static func emptyFeedJSON(from _: String) -> String {
        """
        {"location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50}, "count": 0, "events": [],
         "facets": {"genres": [], "venues": []}, "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true}
        """
    }

    /// A tap that launches the app can reach the delegate before the scene has
    /// given it the container.
    @Test @MainActor func aTapBeforeTheContainerExistsIsDeliveredWhenItDoes() async throws {
        let delegate = AppDelegate()
        delegate.deliver(eventKey: "evt-1")
        let container = AppContainer()
        delegate.container = container
        #expect(container.pendingEventKey == "evt-1")
    }

    // MARK: - CF-B43 round 1: copies that disagree, and a held push key

    /// Saved was read later than the feed, and the person tapped the Saved card.
    @Test @MainActor func aShowSavedKnowsIsCanceledDoesNotOpenWithTheFeedsOlderPostponed() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.oneShow(status: "postponed"), saved: Self.oneShow(status: "canceled"))
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Canceled"), "\(text)")
        #expect(!text.contains("Postponed"), "\(text)")
        #expect(!text.contains("Add to Calendar"), "\(text)")
    }

    /// Back on sale: Saved's newer copy is normal, the feed's is not.
    @Test @MainActor func aShowBackToNormalInSavedDoesNotOpenAsCanceled() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.oneShow(status: "canceled"), saved: Self.oneShow())
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(!text.contains("Canceled"), "\(text)")
        #expect(text.contains("Tickets"), "\(text)")
    }

    /// The tap has just reloaded the feed, which says normal. The older copy in
    /// Saved must not put its label back.
    @Test @MainActor func aPushTapOnAShowBackToNormalDoesNotShowSavedsOldLabel() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.oneShow(status: "canceled"), saved: Self.oneShow(status: "canceled"))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.oneShow())
        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: Self.oneShow())

        await feed.openEvent(withKey: "evt-1", saved: saved)

        #expect(feed.path.count == 1)
        let text = try Self.detailText(try #require(feed.events.first), feed: feed, saved: saved, api: api)
        #expect(!text.contains("Canceled"), "\(text)")
        #expect(text.contains("Tickets"), "\(text)")
    }

    /// The feed sends the status of a rescheduled show, never the day it moved
    /// from, so both copies have a status and only Saved has the whole label.
    @Test @MainActor func aMovedSaveKeepsItsOldDayWhenTheFeedSaysRescheduledToo() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.oneShow(status: "rescheduled"), saved: Self.oneShow(status: "rescheduled", from: "2099-05-04"))
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Rescheduled from"), "\(text)")
    }

    /// A real container whose API is a closed port on this machine.
    @MainActor
    private static func offlineContainer() throws -> AppContainer {
        setenv("CF_UI_TEST_API_BASE_URL", "https://127.0.0.1:1", 1)
        defer { unsetenv("CF_UI_TEST_API_BASE_URL") }
        let container = AppContainer()
        try #require(container.baseURL.port == 1)
        return container
    }

    /// `onSignOut` is what signing out and an expired session both run, so it
    /// is also what stands between two accounts on one phone.
    @Test @MainActor func signingOutDropsAHeldPushKey() async throws {
        let container = try Self.offlineContainer()
        await container.start()
        container.pendingEventKey = "evt-of-the-first-account"
        container.selectedTab = .settings

        let signOut = try #require(container.auth.onSignOut)
        await signOut()

        #expect(container.selectedTab == .feed, "the control: the teardown ran")
        #expect(container.pendingEventKey == nil)
    }

    /// The session ends while a tap is being opened: the next account must not
    /// be told that the first one's show is missing.
    @Test @MainActor func aTapInterruptedBySignOutLeavesNoBanner() async throws {
        let (feed, saved, _) = await Self.models(feed: Self.concertsJSON, saved: Self.savedJSON)
        let opening = Task { @MainActor in await feed.openEvent(withKey: "evt-gone", saved: saved) }
        await Task.yield()
        opening.cancel()
        feed.reset()
        saved.reset()
        await opening.value

        #expect(!feed.missingDeepLinkEvent)
        #expect(feed.path.count == 0)
    }

    // MARK: - CF-B43 round 2: which copy counts as newer, and taps in a row

    /// One night with the given acts as `(dedup key, name, status)`, in either
    /// list's response shape.
    private static func night(
        _ acts: [(String, String, String?)], key: String = "evt-1", status: String? = nil, saved: Bool = true
    ) -> String {
        let actJSON = acts.map { dedup, name, st in
            "{\"artist\": {\"id\": \"id-\(dedup)\", \"name\": \"\(name)\"}, \"dedup_key\": \"\(dedup)\", \"saved\": \(saved)"
                + (st.map { ", \"status\": \"\($0)\"" } ?? "") + "}"
        }.joined(separator: ",")
        return """
        {
          "location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50},
          "count": 1,
          "events": [{
            "event_key": "\(key)", "date": "2099-06-01T20:00:00Z",
            "venue": "Black Cat", "city": "Washington", "state": "DC",
            "acts": [\(actJSON)],
            "links": [{"source": "ticketmaster", "url": "https://www.ticketmaster.com/event/x"}]\(status.map { ", \"status\": \"\($0)\"" } ?? "")
          }],
          "facets": {"genres": [], "venues": []},
          "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true
        }
        """
    }

    /// The feed holds the whole night (one act canceled, one on, so the event
    /// is normal); Saved holds only the canceled act, so its event says
    /// "canceled". Saved is the newer list.
    @Test @MainActor func aCanceledActBesideALiveOneKeepsTheTicketsFromEitherTab() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.night([("dA", "Band A", "canceled"), ("dB", "Band B", nil)]),
            saved: Self.night([("dA", "Band A", "canceled")], status: "canceled"))
        for opened in [try #require(saved.events.first), try #require(feed.events.first)] {
            let text = try Self.detailText(opened, feed: feed, saved: saved, api: api)
            #expect(text.contains("Tickets"), "\(text)")
            #expect(text.contains("Add to Calendar"), "\(text)")
            #expect(text.contains("Canceled"), "the canceled act is marked: \(text)")
            #expect(!text.contains("Event page"), "\(text)")
        }
    }

    /// The same night with both acts canceled is canceled.
    @Test @MainActor func everyActCanceledMakesTheEventCanceledAcrossTheLists() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.night([("dA", "Band A", "canceled"), ("dB", "Band B", "canceled")], status: "canceled"),
            saved: Self.night([("dA", "Band A", "canceled")], status: "canceled"))
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Event page"), "\(text)")
        #expect(!text.contains("Add to Calendar"), "\(text)")
    }

    /// A bookmark tap reads nothing, so it must not make its list the newer.
    @Test @MainActor func aBookmarkTapDoesNotChangeWhichCopyIsNewer() async throws {
        let (feed, saved, api) = await Self.models(
            feed: Self.oneShow(status: "postponed"), saved: Self.oneShow(status: "canceled"))
        StubURLProtocol.routes["/api/me/saved-concerts/d1"] = .init(status: 200)
        let before = feed.readAt
        #expect(before != nil)
        #expect(saved.readAt != nil)
        #expect(try #require(saved.readAt) > #require(before))

        await feed.toggleSave(act: try #require(feed.events.first?.acts.first))

        #expect(feed.readAt == before)
        let text = try Self.detailText(try #require(saved.events.first), feed: feed, saved: saved, api: api)
        #expect(text.contains("Canceled"), "\(text)")
        #expect(!text.contains("Postponed"), "\(text)")
    }

    /// `rescheduled_from` comes from Saved however old its copy is.
    @Test @MainActor func theMovedDayComesFromSavedEvenWhenTheFeedIsNewer() async throws {
        let (feed, saved, _) = await Self.models(
            feed: Self.oneShow(), saved: Self.oneShow(status: "rescheduled", from: "2099-05-04"))
        // The feed is read again after Saved and says nothing about the show.
        await feed.load()
        let own = try #require(feed.events.first)
        let copies = [ListCopy(event: own, readAt: feed.readAt, sendsMovedDay: false),
                      ListCopy(event: try #require(saved.events.first), readAt: saved.readAt, sendsMovedDay: true)]
        let shown = EventStores.labelled(own, among: copies)
        #expect(shown.statusLabel?.hasPrefix("Rescheduled from") == true, "\(String(describing: shown.statusLabel))")
        #expect(shown.acts.first?.status == "rescheduled")

        // A cancellation in the newest copy outranks the moved day.
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.oneShow(status: "canceled"))
        await feed.load()
        let canceled = EventStores.labelled(
            try #require(feed.events.first),
            among: [ListCopy(event: try #require(feed.events.first), readAt: feed.readAt, sendsMovedDay: false), copies[1]])
        #expect(canceled.statusLabel == "Canceled")
    }

    /// No list holds the show: the copy the screen was pushed with is all there is.
    @Test @MainActor func aShowNoListHoldsKeepsThePushedLabel() async throws {
        let (feed, _, _) = await Self.models(feed: Self.oneShow(status: "postponed"), saved: Self.oneShow())
        let pushed = try #require(feed.events.first)
        #expect(EventStores.labelled(pushed, among: []).statusLabel == "Postponed")
    }

    private static let twoShowsFeed = """
    {
      "location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50},
      "count": 2,
      "events": [
        {"event_key": "evt-1", "date": "2099-06-01T20:00:00Z", "venue": "Black Cat", "city": "Washington", "state": "DC",
         "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "d1"}], "links": []},
        {"event_key": "evt-2", "date": "2099-06-02T20:00:00Z", "venue": "9:30 Club", "city": "Washington", "state": "DC",
         "acts": [{"artist": {"id": "a2", "name": "Bikini Kill"}, "dedup_key": "d2"}], "links": []}
      ],
      "facets": {"genres": [], "venues": []},
      "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true
    }
    """

    @MainActor private static func pathHolds(_ feed: FeedModel, _ key: String) throws -> Bool {
        let data = try JSONEncoder().encode(try #require(feed.path.codable))
        return String(decoding: data, as: UTF8.self).contains(key)
    }

    /// A show the feed holds opens at once; the reload comes after.
    @Test @MainActor func aTapOnALoadedShowOpensBeforeTheReloadLands() async throws {
        let (feed, saved, _) = await Self.models(feed: Self.twoShowsFeed, saved: Self.oneShow())
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.twoShowsFeed, delay: 0.6)
        let opening = Task { @MainActor in await feed.openEvent(withKey: "evt-1", saved: saved) }
        try await Task.sleep(for: .milliseconds(150))
        #expect(feed.path.count == 1, "opened while the reload is still in flight")
        await opening.value
        #expect(feed.path.count == 1)
        #expect(!feed.missingDeepLinkEvent)
    }

    /// The reload drops the show from the feed: Saved is read too, and no banner.
    @Test @MainActor func aReloadThatDropsTheShowReadsSavedAndShowsNoBanner() async throws {
        let (feed, saved, _) = await Self.models(feed: Self.twoShowsFeed, saved: Self.oneShow())
        let before = try #require(saved.readAt)
        StubURLProtocol.routes["/api/me/concerts"] = .init(
            status: 200, json: Self.night([("d2", "Bikini Kill", nil)], key: "evt-2"))

        await feed.openEvent(withKey: "evt-1", saved: saved)

        #expect(feed.path.count == 1)
        #expect(!feed.missingDeepLinkEvent)
        #expect(try #require(saved.readAt) > before, "Saved was read again")
    }

    /// Two taps in a row: only the second show is open.
    @Test @MainActor func twoTapsInARowOpenOnlyTheSecond() async throws {
        let (feed, saved, _) = await Self.models(feed: Self.twoShowsFeed, saved: Self.oneShow())
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.twoShowsFeed, delay: 0.5)
        let first = Task { @MainActor in await feed.openEvent(withKey: "evt-1", saved: saved) }
        try await Task.sleep(for: .milliseconds(100))
        let second = Task { @MainActor in await feed.openEvent(withKey: "evt-2", saved: saved) }
        await first.value
        await second.value

        #expect(feed.path.count == 1)
        #expect(try Self.pathHolds(feed, "evt-2"))
        #expect(!(try Self.pathHolds(feed, "evt-1")))
        #expect(!feed.missingDeepLinkEvent)
    }

    /// The first tap names a show nothing holds and is still reloading when the
    /// second arrives: it must not push anything or raise the banner after.
    @Test @MainActor func aFirstTapForAMissingShowRaisesNoBannerUnderTheSecond() async throws {
        let (feed, saved, _) = await Self.models(feed: Self.twoShowsFeed, saved: Self.oneShow())
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.twoShowsFeed, delay: 0.5)
        let first = Task { @MainActor in await feed.openEvent(withKey: "evt-gone", saved: saved) }
        try await Task.sleep(for: .milliseconds(100))
        let second = Task { @MainActor in await feed.openEvent(withKey: "evt-2", saved: saved) }
        await first.value
        await second.value

        #expect(feed.path.count == 1)
        #expect(try Self.pathHolds(feed, "evt-2"))
        #expect(!feed.missingDeepLinkEvent)
    }

    /// A Saved read cancelled by a tap taking over is not an error.
    @Test @MainActor func anInterruptedSavedLoadLeavesNoError() async throws {
        let (_, saved, _) = await Self.models(feed: Self.concertsJSON, saved: Self.savedJSON)
        saved.reset()
        let loading = Task { @MainActor in await saved.load() }
        loading.cancel()
        await loading.value
        #expect(saved.error == nil)
        #expect(!saved.isLoading)
    }

    /// The view half of a tap that launches the app: the key is there before
    /// the tabs are. It is opened once, and the tabs coming back do not open
    /// it again. Nothing can load here, so "opened" shows as the banner.
    @Test @MainActor func aKeySetBeforeTheTabsAppearIsOpenedOnce() async throws {
        // The feed starts from the snapshot on disk, which every test that loads
        // a feed writes and some leave behind. With `evt-1` in it the show is
        // held, opens at once and no banner is raised.
        await SnapshotCache.shared.clear()
        let container = try Self.offlineContainer()
        container.pendingEventKey = "evt-1"

        func showTabs(for limit: Duration, until done: () -> Bool) async throws {
            let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 900))
            window.rootViewController = UIHostingController(rootView: MainTabView(api: container.api, baseURL: container.baseURL)
                .environment(container.theme).environment(container.auth).environment(container.feed)
                .environment(container.saved).environment(container.artists).environment(container.location)
                .environment(container.discover).environment(container.push).environment(container.picks)
                .environment(container.onboarding).environment(container))
            window.isHidden = false
            let clock = ContinuousClock()
            let end = clock.now + limit
            while !done(), clock.now < end { try await Task.sleep(for: .milliseconds(20)) }
            window.isHidden = true
            window.rootViewController = nil
        }

        try await showTabs(for: .seconds(20)) { container.pendingEventKey == nil && container.feed.missingDeepLinkEvent }
        #expect(container.pendingEventKey == nil)
        #expect(container.feed.missingDeepLinkEvent, "the tap was tried")

        container.feed.dismissMissingDeepLink()
        try await showTabs(for: .seconds(1)) { container.feed.missingDeepLinkEvent }
        #expect(!container.feed.missingDeepLinkEvent, "the same tap was opened again")
    }

    // MARK: - CF-B43 round 3: the same rules through the real tabs and the disk feed

    /// A server on this machine that accepts a connection and never answers,
    /// or hangs up after `closeAfter`: a request that is really in flight.
    private final class SilentServer: @unchecked Sendable {
        private let queue = DispatchQueue(label: "silent-server")
        private let listener: NWListener
        private var held: [NWConnection] = []

        init(closeAfter: TimeInterval? = nil) throws {
            let parameters = NWParameters.tcp
            parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
            listener = try NWListener(using: parameters)
            listener.newConnectionHandler = { [weak self] connection in
                guard let self else { return }
                self.held.append(connection)
                connection.start(queue: self.queue)
                if let closeAfter {
                    self.queue.asyncAfter(deadline: .now() + closeAfter) { connection.cancel() }
                }
            }
            listener.start(queue: queue)
        }

        func port() async throws -> UInt16 {
            for _ in 0..<200 {
                if let port = listener.port?.rawValue, port != 0 { return port }
                try await Task.sleep(for: .milliseconds(10))
            }
            throw CocoaError(.featureUnsupported)
        }

        func stop() {
            queue.sync { held.forEach { $0.cancel() } }
            listener.cancel()
        }
    }

    @MainActor private static func container(on server: SilentServer) async throws -> AppContainer {
        let port = try await server.port()
        setenv("CF_UI_TEST_API_BASE_URL", "https://127.0.0.1:\(port)", 1)
        defer { unsetenv("CF_UI_TEST_API_BASE_URL") }
        let container = AppContainer()
        try #require(container.baseURL.port == Int(port))
        return container
    }

    @MainActor private static func storeOnDisk(_ json: String) async throws {
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: json)
        let response = try await StubURLProtocol.makeClient(tokens: StubTokenStore()).concerts(filters: .empty)
        await SnapshotCache.shared.store(response)
    }

    @MainActor private static func tabs(_ container: AppContainer) -> UIWindow {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 900))
        window.rootViewController = UIHostingController(rootView: MainTabView(api: container.api, baseURL: container.baseURL)
            .environment(container.theme).environment(container.auth).environment(container.feed)
            .environment(container.saved).environment(container.artists).environment(container.location)
            .environment(container.discover).environment(container.push).environment(container.picks)
            .environment(container.onboarding).environment(container))
        window.isHidden = false
        return window
    }

    @MainActor private static func waitUntil(_ limit: Duration = .seconds(20), _ done: () -> Bool) async throws {
        let clock = ContinuousClock()
        let end = clock.now + limit
        while !done(), clock.now < end { try await Task.sleep(for: .milliseconds(20)) }
    }

    /// A tap that launched the app: the key is set before the tabs, the feed
    /// comes from disk and the reload fails. The show itself must open.
    @Test @MainActor func aTapThatLaunchesTheAppOpensTheShowItNames() async throws {
        try await Self.storeOnDisk(Self.twoShowsFeed)
        let server = try SilentServer(closeAfter: 1)
        defer { server.stop() }
        let container = try await Self.container(on: server)
        container.pendingEventKey = "evt-2"

        let window = Self.tabs(container)
        try await Self.waitUntil { container.pendingEventKey == nil && (container.feed.path.count == 1 || container.feed.missingDeepLinkEvent) }
        window.isHidden = true
        window.rootViewController = nil
        await SnapshotCache.shared.clear()

        #expect(container.pendingEventKey == nil)
        #expect(container.feed.path.count == 1)
        #expect(try Self.pathHolds(container.feed, "evt-2"))
        #expect(!container.feed.missingDeepLinkEvent)
    }

    /// Two taps the way the app gets them: SwiftUI cancels the first one's task
    /// and starts the second's, in whatever order it does that.
    @Test @MainActor func twoTapsThroughTheTabsLeaveOnlyTheSecondShow() async throws {
        try await Self.storeOnDisk(Self.twoShowsFeed)
        let server = try SilentServer()
        defer { server.stop() }
        let container = try await Self.container(on: server)
        let window = Self.tabs(container)
        try await Self.waitUntil { !container.feed.events.isEmpty }
        try #require(container.feed.events.count == 2)

        container.pendingEventKey = "evt-1"
        try await Self.waitUntil { container.feed.path.count == 1 }
        #expect(try Self.pathHolds(container.feed, "evt-1"), "the control: the first show opened")
        container.pendingEventKey = "evt-2"
        try await Self.waitUntil(.seconds(5)) { (try? Self.pathHolds(container.feed, "evt-2")) == true }
        try await Task.sleep(for: .milliseconds(300))

        #expect(container.feed.path.count == 1)
        #expect(try Self.pathHolds(container.feed, "evt-2"))
        #expect(!(try Self.pathHolds(container.feed, "evt-1")))
        #expect(!container.feed.missingDeepLinkEvent)
        window.isHidden = true
        window.rootViewController = nil
        await SnapshotCache.shared.clear()
    }

    /// The feed shown from disk is as old as its entry, and a failed read does
    /// not make it newer: a Saved list read since wins.
    @Test @MainActor func theDiskFeedDoesNotOutrankASavedListReadSince() async throws {
        Self.signedInRoutes()
        try await Self.storeOnDisk(Self.oneShow(status: "canceled"))
        try await Task.sleep(for: .milliseconds(50))
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 500)
        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: Self.oneShow())
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let feed = FeedModel(api: api)
        let saved = SavedModel(api: api)
        saved.widget = RecordingWidget()  // an open gate, as in a signed-in session (CF-B46)
        await saved.load()
        await feed.start()
        await SnapshotCache.shared.clear()

        #expect(feed.events.first?.showStatus == .canceled, "the control: the disk copy is what loaded")
        #expect(try #require(feed.readAt) < #require(saved.readAt))
        let text = try Self.detailText(try #require(feed.events.first), feed: feed, saved: saved, api: api)
        #expect(!text.contains("Canceled"), "\(text)")
        #expect(text.contains("Tickets"), "\(text)")

        feed.reset()
        saved.reset()
        #expect(feed.readAt == nil)
        #expect(saved.readAt == nil)
    }
}
