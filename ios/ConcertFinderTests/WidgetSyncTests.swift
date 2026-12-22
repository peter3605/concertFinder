import Foundation
import Testing

@testable import ConcertFinder

/// A stand-in for the widget's file that records what the app asked of it.
@MainActor
final class RecordingWidget: WidgetSharing {
    var published: [(events: [Event], spotify: Bool)] = []
    var clears = 0
    var log: [String] = []
    /// A fake for a signed-in session: open, like the real one after sign-in.
    private(set) var isOpen = true
    private(set) var generation = 0
    func open() { isOpen = true }
    /// Drops what the real writer drops.
    func publish(events: [Event], spotify: Bool, generation: Int) {
        guard isOpen, generation == self.generation else { return }
        published.append((events, spotify))
        log.append("publish")
    }
    func clear() {
        clears += 1
        isOpen = false
        generation += 1
        log.append("clear")
    }
}

/// CF-B46: when the app writes and deletes the widget's file. In the serialized
/// session suite because these drive models through the shared URL stub.
extension SessionLifecycleTests {
    private static let widgetSavedJSON = """
    {"count": 1, "events": [{
      "event_key": "evt-1", "date": "2099-06-01T20:00:00Z", "local_date": "2099-06-01",
      "venue": "9:30 Club", "city": "Washington", "state": "DC",
      "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "d1", "saved": true}],
      "links": []
    }]}
    """

    @MainActor
    private static func widgetFile() throws -> (store: SharedShowsStore, share: WidgetShare, dir: URL) {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let store = SharedShowsStore(directory: dir)
        let share = WidgetShare(store: store, reload: {})
        share.open()
        return (store, share, dir)
    }

    @MainActor
    private static func authController(widget: any WidgetSharing, api: APIClient) -> AuthController {
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        auth.widget = widget
        return auth
    }

    @MainActor @Test func theFileIsWrittenAfterASavedLoad() async throws {
        let (store, share, dir) = try Self.widgetFile()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.widgetSavedJSON)]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = share
        saved.hasSpotify = { true }
        #expect(store.read() == nil)
        await saved.load()
        let file = try #require(store.read())
        #expect(file.shows.map(\.eventKey) == ["evt-1"])
        #expect(file.shows.first?.localDate == "2099-06-01")
        #expect(file.shows.first?.title == "Turnstile")
        #expect(file.spotify)
    }

    @MainActor @Test func aFailedLoadLeavesTheFileAlone() async throws {
        let widget = RecordingWidget()
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 500)]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = widget
        await saved.load()
        #expect(widget.log.isEmpty)
    }

    @MainActor @Test func theFileFollowsASaveAndAnUnsave() async throws {
        let (store, share, dir) = try Self.widgetFile()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.routes = [
            "/api/me/saved-concerts": .init(status: 200, json: Self.widgetSavedJSON),
            "/api/me/saved-concerts/d1": .init(status: 200),
        ]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = share
        await saved.load()
        #expect(store.read()?.shows.count == 1)

        let act = try #require(saved.events.first?.acts.first)
        await saved.toggleSave(act: act)
        #expect(store.read()?.shows.isEmpty == true, "unsave takes the show out of the file")

        let unsaved = try #require(saved.events.first?.acts.first)
        await saved.toggleSave(act: unsaved)
        #expect(store.read()?.shows.map(\.eventKey) == ["evt-1"], "save puts it back")
    }

    @MainActor @Test func aFailedUnsaveLeavesTheShowInTheFile() async throws {
        let (store, share, dir) = try Self.widgetFile()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.routes = [
            "/api/me/saved-concerts": .init(status: 200, json: Self.widgetSavedJSON),
            "/api/me/saved-concerts/d1": .init(status: 500),
        ]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = share
        await saved.load()
        await saved.toggleSave(act: try #require(saved.events.first?.acts.first))
        #expect(store.read()?.shows.map(\.eventKey) == ["evt-1"])
    }

    @MainActor @Test func aSaveMadeInTheFeedRereadsTheSavedList() async throws {
        let feedJSON = """
        {"location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50}, "count": 1, "events": [{
          "event_key": "evt-1", "date": "2099-06-01T20:00:00Z", "venue": "9:30 Club", "city": "Washington",
          "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "d1"}], "links": []}],
          "facets": {"genres": [], "venues": []}, "computed_at": "2099-05-30T12:00:00Z",
          "refreshing": false, "complete": true}
        """
        StubURLProtocol.routes = [
            "/api/me/concerts": .init(status: 200, json: feedJSON),
            "/api/me/saved-concerts": .init(status: 200),
        ]
        let feed = FeedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        var told = 0
        feed.onSavesChanged = { told += 1 }
        await feed.load()
        await feed.toggleSave(act: try #require(feed.events.first?.acts.first))
        #expect(told == 1)
        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 500)
        await feed.toggleSave(act: try #require(feed.events.first?.acts.first))
        #expect(told == 1, "a refused save changes nothing for the widget")
    }

    @MainActor @Test func signOutDeletesTheFileBeforeAnythingElseRuns() async throws {
        let widget = RecordingWidget()
        StubURLProtocol.routes = [:]
        let auth = Self.authController(widget: widget, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        auth.onSignOut = { widget.log.append("onSignOut") }
        await auth.signOut()
        #expect(widget.log.first == "clear")
        #expect(widget.log.contains("onSignOut"))
        #expect(auth.state == .signedOut)
    }

    @MainActor @Test func anExpiredSessionDeletesTheFileSynchronously() async throws {
        let widget = RecordingWidget()
        let auth = Self.authController(widget: widget, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        try await Self.seedDisk()
        auth.handleSessionExpiry()
        #expect(widget.clears == 1, "before the first suspension, not in the follow-up task")
        try await Self.waitForExpiryCleanup()
    }

    @MainActor @Test func accountDeletionDeletesTheFile() async throws {
        let widget = RecordingWidget()
        StubURLProtocol.routes = [:]
        let auth = Self.authController(widget: widget, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await auth.accountDeleted()
        #expect(widget.log.first == "clear")
        #expect(widget.clears >= 1)
    }

    @MainActor @Test func signOutRemovesARealFile() async throws {
        let (store, share, dir) = try Self.widgetFile()
        defer { try? FileManager.default.removeItem(at: dir) }
        share.publish(events: [WidgetLogicTests.event("e1", day: "2099-06-01")], spotify: false, generation: share.generation)
        #expect(store.read() != nil)
        StubURLProtocol.routes = [:]
        let auth = Self.authController(widget: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await auth.signOut()
        #expect(store.read() == nil)

        share.open()
        share.publish(events: [WidgetLogicTests.event("e1", day: "2099-06-01")], spotify: false, generation: share.generation)
        try await Self.seedDisk()
        auth.handleSessionExpiry()
        #expect(store.read() == nil)
        try await Self.waitForExpiryCleanup()
    }

    /// `handleSessionExpiry()` clears the cached profile and then, one step later, the
    /// feed snapshot, in a task the test never awaits. Callers seed both first (`seedDisk`),
    /// so seeing both gone can only mean the whole clear ran and cannot delete a later
    /// test's seed.
    @MainActor static func waitForExpiryCleanup(_ limit: Duration = .seconds(20)) async throws {
        let clock = ContinuousClock()
        let end = clock.now + limit
        while clock.now < end {
            let profile = try? await CachedProfile.load()
            let snapshot = await SnapshotCache.shared.load()
            if profile == nil && snapshot == nil { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        Issue.record("the cached profile and feed snapshot were never both cleared")
    }

    /// Puts a profile and a feed snapshot on disk, leaving the stub routes as they were.
    @MainActor static func seedDisk() async throws {
        let routes = StubURLProtocol.routes
        let recorded = StubURLProtocol.recorded
        defer { StubURLProtocol.routes = routes; StubURLProtocol.recorded = recorded }
        StubURLProtocol.routes = ["/api/me/concerts": .init(status: 200, json: """
        {"location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50}, "count": 0, "events": [],
         "facets": {"genres": [], "venues": []}, "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true}
        """)]
        let response = try await StubURLProtocol.makeClient(tokens: StubTokenStore()).concerts(filters: .empty)
        await SnapshotCache.shared.store(response)
        try await CachedProfile.save(Me(id: "x", spotifyUserId: "", displayName: "X"))
    }
}
