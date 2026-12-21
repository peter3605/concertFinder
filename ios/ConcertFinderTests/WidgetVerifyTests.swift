import Foundation
import Testing

@testable import ConcertFinder

/// CF-B46, added by the tester: the paths the implementation's own tests do not
/// drive. In the serialized session suite because they use the shared URL stub.
extension SessionLifecycleTests {
    private static let verifySavedJSON = """
    {"count": 1, "events": [{
      "event_key": "evt-prev", "date": "2099-06-01T20:00:00Z", "local_date": "2099-06-01",
      "venue": "9:30 Club", "city": "Washington", "state": "DC",
      "acts": [{"artist": {"id": "a1", "name": "Turnstile"}, "dedup_key": "d1", "saved": true}],
      "links": []
    }]}
    """

    /// CFI-5: a Saved read already in flight when the person signs out (the
    /// Saved tab opening, or the re-read a feed save triggers) must not write
    /// the previous account's next show back after the file was deleted.
    @MainActor @Test func aSavedLoadInFlightAtSignOutDoesNotRewriteTheFile() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        let share = WidgetShare(store: store, reload: {})
        share.open()

        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON, delay: 0.8)]
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let saved = SavedModel(api: api)
        saved.widget = share
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        auth.widget = share
        auth.onSignOut = { saved.reset() }

        StubURLProtocol.recorded = []
        let load = Task { await saved.load() }
        // Let the request leave before the sign-out starts.
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.contains { $0.path == "/api/me/saved-concerts" } }
        await auth.signOut()
        #expect(store.read() == nil, "deleted at sign-out")
        await load.value
        #expect(store.read() == nil, "the previous account's show was written back after sign-out")
    }

    /// The app wires the Spotify flag from the signed-in account, so a Spotify
    /// account's small and Lock Screen widgets drop artist names.
    @MainActor @Test func theContainerPublishesTheAccountsSpotifyFlag() async throws {
        let container = AppContainer()
        #expect(container.saved.hasSpotify() == false, "signed out: no Spotify")
        container.auth.updateProfile(Me(id: "u1", spotifyUserId: "sp1", displayName: "A"))
        #expect(container.saved.hasSpotify())
        // One cache write outstanding at a time, so u1's cannot land after u2's.
        try await Self.waitForCachedProfile(id: "u1")
        container.auth.updateProfile(Me(id: "u2", spotifyUserId: "", displayName: "B"))
        #expect(container.saved.hasSpotify() == false)
        // updateProfile caches the profile on disk; leave none for later tests.
        try await Self.waitForCachedProfile(id: "u2")
        try? await CachedProfile.clear()
    }

    /// A widget URL that names no show, or an empty one, is ignored rather
    /// than opening a show with an empty key.
    @MainActor @Test func aMalformedWidgetURLIsIgnored() throws {
        let container = AppContainer()
        for text in ["concertfinder://show", "concertfinder://show?event_key=", "concertfinder://show?other=1",
                     "concertfinder://", "concertfinder:"] {
            container.pendingEventKey = nil
            container.handle(url: try #require(URL(string: text)))
            #expect(container.pendingEventKey == nil, "\(text) set pendingEventKey to \(container.pendingEventKey ?? "nil")")
        }
    }

    /// The tap URL percent-encodes keys, and the app reads the same key back
    /// through `handle(url:)`, including characters a query would mangle.
    @MainActor @Test func aTapURLWithAwkwardCharactersOpensTheExactKey() throws {
        let container = AppContainer()
        for key in ["a+b", "a&event_key=evil", "k=v", "ü/?#"] {
            container.pendingEventKey = nil
            container.handle(url: try #require(WidgetLink.url(eventKey: key)))
            #expect(container.pendingEventKey == key)
        }
    }

    @MainActor private static func widgetWaitUntil(_ limit: Duration = .seconds(20), _ done: () -> Bool) async throws {
        let clock = ContinuousClock()
        let end = clock.now + limit
        while !done(), clock.now < end { try await Task.sleep(for: .milliseconds(20)) }
    }

    /// Waits until the fire-and-forget `CachedProfile.save` has written the profile `id`.
    @MainActor private static func waitForCachedProfile(id: String, _ limit: Duration = .seconds(20)) async throws {
        let clock = ContinuousClock()
        let end = clock.now + limit
        while clock.now < end {
            if let me = try? await CachedProfile.load(), me.id == id { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        Issue.record("the cached profile \(id) was never written")
    }

    private static func savedJSON(key: String, title: String) -> String {
        """
        {"count": 1, "events": [{
          "event_key": "\(key)", "date": "2099-06-01T20:00:00Z", "local_date": "2099-06-01",
          "venue": "9:30 Club", "city": "Washington", "state": "DC",
          "acts": [{"artist": {"id": "a1", "name": "\(title)"}, "dedup_key": "d-\(key)", "saved": true}],
          "links": []
        }]}
        """
    }

    /// Two re-reads that answer out of order: the older answer arrives last and
    /// must neither replace the list nor the widget's file.
    @MainActor @Test func anOlderSavedAnswerArrivingLastIsDropped() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let share = WidgetShare(store: store, reload: {})
        share.open()
        saved.widget = share

        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(
            status: 200, json: Self.savedJSON(key: "older", title: "Old"), delay: 0.8)]
        let first = Task { await saved.refreshQuietly() }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.count == 1 }
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(
            status: 200, json: Self.savedJSON(key: "newer", title: "New"))]
        await saved.refreshQuietly()
        #expect(saved.events.map(\.eventKey) == ["newer"])
        await first.value
        #expect(saved.events.map(\.eventKey) == ["newer"], "the older answer replaced the newer list")
        #expect(store.read()?.shows.map(\.eventKey) == ["newer"], "the older answer rewrote the file")
    }

    /// A quiet re-read that fails shows nothing on the Saved tab.
    @MainActor @Test func aQuietReReadThatFailsLeavesNoErrorOrSpinner() async throws {
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 500)]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = RecordingWidget()
        await saved.refreshQuietly()
        #expect(saved.error == nil)
        #expect(!saved.isLoading)
    }

    /// A save request still in flight when the account signs out must not
    /// write the file afterwards either.
    @MainActor @Test func aSaveInFlightAtSignOutDoesNotRewriteTheFile() async throws {
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.savedJSON(key: "k", title: "T")),
                                  "/api/me/saved-concerts/d-k": .init(status: 200, json: "{}", delay: 0.8)]
        let widget = RecordingWidget()
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = widget
        await saved.load()
        let published = widget.published.count
        let act = try #require(saved.events.first?.acts.first)
        let toggle = Task { await saved.toggleSave(act: act) }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.count >= 2 }
        widget.clear()  // sign-out closes the gate first, then the models reset
        saved.reset()
        await toggle.value
        #expect(widget.published.count == published, "a save from before sign-out wrote the file")
    }

    /// Tinted or accented, the system recolours images, and the Spotify logo
    /// may not be recoloured: a Spotify account gets the venue layout, no
    /// names and no mark, in every family.
    @Test func aTintedWidgetNeverShowsNamesOrTheMarkForASpotifyAccount() {
        let choice = NextShowChoice(show: SharedShow(
            eventKey: "k", title: "Phoebe Bridgers", venue: "The Anthem", city: "Washington",
            date: .now, localDate: "2027-03-06", status: nil), days: 2)
        for family in [WidgetFamilyKind.small, .medium, .accessoryRectangular] {
            let d = ShowDisplay.make(choice, family: family, spotify: true, fullColor: false, locale: Locale(identifier: "en_US"))
            #expect(d.heading == "The Anthem", "\(family)")
            #expect(!d.showsAttribution, "\(family)")
            #expect(d.subheading == "Washington")
        }
        let plain = ShowDisplay.make(choice, family: .medium, spotify: false, fullColor: false)
        #expect(plain.heading == "Phoebe Bridgers" && !plain.showsAttribution)
        let full = ShowDisplay.make(choice, family: .medium, spotify: true, fullColor: true)
        #expect(full.heading == "Phoebe Bridgers" && full.showsAttribution)
    }

    /// `local_date` as the Go server writes it decodes into `Event.localDate`.
    @Test func localDateDecodesFromTheGoldenFeed() throws {
        let response = try ModelDecodingTests.decode(ConcertsResponse.self, "picks-feed")
        #expect(response.events.first?.localDate == "2026-12-03")
    }
    // MARK: - Round 2 (tester): neighbouring paths

    /// CFI-5 through the feed. The container's sign-out handler resets the
    /// models and then awaits `push.deregister()`, a network call made while
    /// the session token is still valid. A feed save answered in that window
    /// raises `onSavesChanged`, whose quiet re-read is a *new* read (numbered
    /// after the reset), so it is applied and writes the previous account's
    /// show back after the file was deleted. The handler below is the
    /// container's, in its order, with the deregistration as a slow stub.
    @MainActor @Test func aFeedSaveAnsweredDuringSignOutDoesNotRewriteTheFile() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        let share = WidgetShare(store: store, reload: {})
        share.open()

        StubURLProtocol.recorded = []
        StubURLProtocol.routes = [
            "/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON),
            "/api/me/saved-concerts/d1": .init(status: 200, json: "{}", delay: 0.3),
            "/api/me/devices/device-token": .init(status: 204, delay: 1.5),
        ]
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let feed = FeedModel(api: api)
        let saved = SavedModel(api: api)
        saved.widget = share
        feed.onSavesChanged = { Task { await saved.refreshQuietly() } }
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        auth.widget = share
        auth.onSignOut = {
            feed.reset()
            saved.reset()
            try? await api.deregisterDevice(token: "device-token")
        }

        await saved.load()
        #expect(store.read() != nil)
        let act = try #require(saved.events.first?.acts.first)
        let toggle = Task { await feed.toggleSave(act: act) }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.contains { $0.method == "DELETE" && $0.path == "/api/me/saved-concerts/d1" } }
        await auth.signOut()
        await toggle.value
        let reReads = StubURLProtocol.recorded.filter { $0.method == "GET" && $0.path == "/api/me/saved-concerts" }.count
        #expect(store.read() == nil, "after sign-out the file holds \(store.read()?.shows.map(\.eventKey) ?? []) (Saved reads: \(reReads))")
    }

    /// The quiet re-read racing a normal load. The Saved tab opens on an empty
    /// list (spinner on), a feed save's re-read answers first, then the load's
    /// older answer is dropped. The spinner must still go off.
    @MainActor @Test func aQuietReReadAnsweringFirstLeavesNoSpinnerBehind() async throws {
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = RecordingWidget()
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON, delay: 0.8)]
        let load = Task { await saved.load() }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.count == 1 }
        #expect(saved.isLoading)
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: #"{"count": 0, "events": []}"#)]
        await saved.refreshQuietly()
        await load.value
        #expect(saved.events.isEmpty, "the newer (quiet) answer stands")
        #expect(!saved.isLoading, "the dropped load left the spinner on over an empty list")
    }

    /// The other order: a normal load answers first, the older quiet re-read
    /// arrives last and is dropped, with no spinner or error either way.
    @MainActor @Test func aLoadAnsweringBeforeAnOlderQuietReReadWins() async throws {
        let widget = RecordingWidget()
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = widget
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: #"{"count": 0, "events": []}"#, delay: 0.8)]
        let quiet = Task { await saved.refreshQuietly() }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.count == 1 }
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON)]
        await saved.load()
        await quiet.value
        #expect(saved.events.map(\.eventKey) == ["evt-prev"])
        #expect(widget.published.last?.events.map(\.eventKey) == ["evt-prev"])
        #expect(widget.published.count == 1)
        #expect(!saved.isLoading && saved.error == nil)
    }

    /// An expired session while a Saved read is in flight: the expiry path
    /// resets the models in a follow-up task; the read that answers after it
    /// writes nothing.
    @MainActor @Test func aSavedLoadInFlightAtSessionExpiryDoesNotRewriteTheFile() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        let share = WidgetShare(store: store, reload: {})
        share.open()
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON, delay: 0.8)]
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let saved = SavedModel(api: api)
        saved.widget = share
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        auth.widget = share
        auth.onSignOut = { saved.reset() }
        share.publish(events: [WidgetLogicTests.event("e1", day: "2099-06-01")], spotify: false, generation: share.generation)
        try await Self.seedDisk()
        StubURLProtocol.recorded = []
        let load = Task { await saved.load() }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.count == 1 }
        auth.handleSessionExpiry()
        #expect(store.read() == nil)
        await load.value
        try await Self.waitForExpiryCleanup()
        #expect(store.read() == nil, "the read from before the expiry wrote the file back")
        #expect(saved.events.isEmpty)
    }
    /// The plainest case: an account with no saves opens the Saved tab. The
    /// load succeeds with an empty list, and the tab must show "Nothing saved",
    /// which `SavedView` renders only when `isLoading` is off.
    @MainActor @Test func aSuccessfulEmptyLoadTurnsTheSpinnerOff() async throws {
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = RecordingWidget()
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: #"{"count": 0, "events": []}"#)]
        await saved.load()
        #expect(saved.events.isEmpty && saved.error == nil)
        #expect(!saved.isLoading, "an empty Saved tab spins forever instead of saying Nothing saved")
    }

    // MARK: - Round 2 (implementer): the session gate

    @MainActor private static func gatedShare() throws -> (store: SharedShowsStore, share: WidgetShare, dir: URL) {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let store = SharedShowsStore(directory: dir)
        return (store, WidgetShare(store: store, reload: {}), dir)
    }

    @MainActor private static func savedReads() -> Int {
        StubURLProtocol.recorded.filter { $0.path.hasPrefix("/api/me/saved-concerts") }.count
    }

    /// The real writer starts closed, drops what it is given while closed, and
    /// drops a publish made under an older generation.
    @MainActor @Test func theWriterStartsClosedAndDropsStalePublishes() throws {
        let (store, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        #expect(!share.isOpen)
        let events = [WidgetLogicTests.event("e1", day: "2099-06-01")]
        share.publish(events: events, spotify: false, generation: share.generation)
        #expect(store.read() == nil, "a closed writer wrote")
        share.open()
        let before = share.generation
        share.publish(events: events, spotify: false, generation: before)
        #expect(store.read() != nil)
        share.clear()
        #expect(!share.isOpen && share.generation > before)
        share.open()
        share.publish(events: events, spotify: false, generation: before)
        #expect(store.read() == nil, "a publish from before the clear was written")
    }

    /// Nothing is sent while the gate is closed, whatever asks.
    @MainActor @Test func aClosedGateSendsNoSavedRequest() async throws {
        let (store, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON)]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = share
        await saved.load()
        await saved.refreshQuietly()
        #expect(Self.savedReads() == 0)
        #expect(saved.events.isEmpty && !saved.isLoading && saved.error == nil)
        #expect(store.read() == nil)
    }

    /// CFI-5, both ends of the gate: a feed save answered while sign-out awaits
    /// the deregistration sends no Saved request, leaves the list empty and
    /// writes no file.
    @MainActor @Test func aFeedSaveAnsweredDuringSignOutReadsNothingAndKeepsTheListEmpty() async throws {
        let (store, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        share.open()
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = [
            "/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON),
            "/api/me/saved-concerts/d1": .init(status: 200, json: "{}", delay: 0.3),
            "/api/me/devices/device-token": .init(status: 204, delay: 1.5),
        ]
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let feed = FeedModel(api: api)
        let saved = SavedModel(api: api)
        saved.widget = share
        feed.onSavesChanged = { Task { await saved.refreshQuietly() } }
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        auth.widget = share
        var readsAtReset = -1
        auth.onSignOut = {
            feed.reset()
            saved.reset()
            readsAtReset = Self.savedReads()
            try? await api.deregisterDevice(token: "device-token")
        }
        await saved.load()
        let act = try #require(saved.events.first?.acts.first)
        let toggle = Task { await feed.toggleSave(act: act) }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.contains { $0.method == "DELETE" && $0.path == "/api/me/saved-concerts/d1" } }
        await auth.signOut()
        await toggle.value
        #expect(readsAtReset >= 0)
        #expect(Self.savedReads() == readsAtReset + 0, "a Saved request was sent after the reset")
        #expect(saved.events.isEmpty, "the next account would open Saved on the previous account's saves")
        #expect(saved.readAt == nil)
        #expect(store.read() == nil)
    }

    /// A save that fails after sign-out does not put an error, or a flipped
    /// flag, on the next account's model.
    @MainActor @Test func aFailedSaveAfterSignOutLeavesTheNextAccountsModelAlone() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        share.open()
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 200, json: Self.verifySavedJSON),
                                  "/api/me/saved-concerts/d1": .init(status: 500, json: "{}", delay: 0.6)]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = share
        await saved.load()
        let act = try #require(saved.events.first?.acts.first)
        let toggle = Task { await saved.toggleSave(act: act) }
        try await Self.widgetWaitUntil { StubURLProtocol.recorded.contains { $0.path == "/api/me/saved-concerts/d1" } }
        share.clear()
        saved.reset()
        share.open()
        await toggle.value
        #expect(saved.error == nil, "the failed save of the previous account sits on the next one's Saved tab")
        #expect(saved.events.isEmpty)
    }

    /// A Saved load answering with an error after sign-out sets no error on
    /// the next account's tab.
    @MainActor @Test func aLoadFailingAfterSignOutSetsNoError() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        share.open()
        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/me/saved-concerts": .init(status: 500, json: "{}", delay: 0.6)]
        let saved = SavedModel(api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        saved.widget = share
        let load = Task { await saved.load() }
        try await Self.widgetWaitUntil { Self.savedReads() == 1 }
        share.clear()
        saved.reset()
        share.open()
        await load.value
        #expect(saved.error == nil)
        #expect(!saved.isLoading)
    }

    private static func sessionBody() throws -> (full: String, me: String) {
        let data = try ModelDecodingTests.fixture("session-email")
        let object = try #require(try JSONSerialization.jsonObject(with: data) as? [String: Any])
        let user = try JSONSerialization.data(withJSONObject: try #require(object["user"]))
        return (String(decoding: data, as: UTF8.self), String(decoding: user, as: UTF8.self))
    }

    @MainActor private static func authWithKeychain(share: WidgetShare, api: APIClient) -> (AuthController, KeychainTokenStore) {
        let tokens = KeychainTokenStore(service: "com.concertfinder.tests.\(UUID().uuidString)")
        let auth = AuthController(api: api, tokens: tokens, baseURL: URL(string: "https://stub.invalid")!)
        auth.widget = share
        return (auth, tokens)
    }

    /// A cold launch with a stored session opens the gate, or the widget would
    /// stop updating after every relaunch.
    @MainActor @Test func restoreWithAStoredSessionOpensTheGate() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        let body = try Self.sessionBody()
        StubURLProtocol.routes = ["/api/auth/me": .init(status: 200, json: body.me)]
        let (auth, tokens) = Self.authWithKeychain(share: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        _ = await tokens.store("t")
        defer { Task { await tokens.clear() } }
        #expect(!share.isOpen)
        await auth.restore()
        guard case .signedIn = auth.state else { Issue.record("not signed in: \(auth.state)"); return }
        #expect(share.isOpen)
    }

    /// The branch that trusts the cached profile when the network is down.
    @MainActor @Test func restoreFromTheCachedProfileOpensTheGate() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        let body = try Self.sessionBody()
        let me = try ModelDecodingTests.decode(MobileExchangeResponse.self, "session-email").user
        try await CachedProfile.save(me)
        StubURLProtocol.routes = ["/api/auth/me": .init(status: 503, json: body.me)]
        let (auth, tokens) = Self.authWithKeychain(share: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        _ = await tokens.store("t")
        defer { Task { await tokens.clear() } }
        await auth.restore()
        try? await CachedProfile.clear()
        guard case .signedIn = auth.state else { Issue.record("not signed in: \(auth.state)"); return }
        #expect(share.isOpen)
    }

    /// A restore that ends signed out leaves it closed.
    @MainActor @Test func restoreWithoutASessionLeavesTheGateClosed() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.routes = [:]
        let (auth, _) = Self.authWithKeychain(share: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await auth.restore()
        #expect(auth.state == .signedOut)
        #expect(!share.isOpen)
    }

    /// Every sign-in path ends in `finishSignIn`; the email link reaches it.
    @MainActor @Test func signingInOpensTheGateAndALateProfileAnswerDoesNot() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        let body = try Self.sessionBody()
        StubURLProtocol.routes = ["/api/auth/email/consume": .init(status: 200, json: body.full)]
        let (auth, tokens) = Self.authWithKeychain(share: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        await auth.handleEmailLink(token: "link")
        guard case .signedIn(let me) = auth.state else { Issue.record("not signed in: \(auth.state)"); return }
        #expect(share.isOpen)
        share.clear()
        // finishSignIn already cached the profile; clear it so the wait below sees updateProfile's own save.
        try? await CachedProfile.clear()
        auth.updateProfile(me)
        #expect(!share.isOpen, "a late /me answer reopened the gate")
        // updateProfile caches the profile in a fire-and-forget task; let it land, then clear it.
        try await Self.waitForCachedProfile(id: me.id)
        try? await CachedProfile.clear()
        await tokens.clear()
    }

    @MainActor @Test func signOutExpiryAndDeletionCloseTheGate() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.routes = [:]
        let (auth, _) = Self.authWithKeychain(share: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        for (name, end) in [("sign-out", { await auth.signOut() }),
                            ("expiry", { auth.handleSessionExpiry() }),
                            ("deletion", { await auth.accountDeleted() })] as [(String, () async -> Void)] {
            share.open()
            let before = share.generation
            if name == "expiry" { try await Self.seedDisk() }
            await end()
            if name == "expiry" { try await Self.waitForExpiryCleanup() }
            #expect(!share.isOpen, "\(name) left the gate open")
            #expect(share.generation > before, "\(name) did not bump the generation")
        }
    }

    // MARK: - Round 3 (tester): the gate as the app wires it

    /// The container's sign-out closes the gate the Saved model reads. If the
    /// two held different writers, sign-out would close one nobody checks.
    @MainActor @Test func theContainerSharesOneGateBetweenAuthAndSaved() {
        let container = AppContainer()
        #expect(container.auth.widget === container.saved.widget)
    }

    /// A stored token the server no longer honours: restore ends signed out
    /// and leaves the gate closed.
    @MainActor @Test func restoreWithARevokedSessionLeavesTheGateClosed() async throws {
        let (_, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        StubURLProtocol.routes = ["/api/auth/me": .init(status: 401, json: "{}")]
        let (auth, tokens) = Self.authWithKeychain(share: share, api: StubURLProtocol.makeClient(tokens: StubTokenStore()))
        _ = await tokens.store("t")
        defer { Task { await tokens.clear() } }
        await auth.restore()
        #expect(auth.state == .signedOut)
        #expect(!share.isOpen)
    }

    /// A whole cycle through the real controller: account A's file is written,
    /// sign-out deletes it and its late answer is dropped, and after the next
    /// sign-in account B's Saved load writes B's file.
    @MainActor @Test func afterSignOutAndSignInTheNextAccountsLoadWritesItsFile() async throws {
        let (store, share, dir) = try Self.gatedShare()
        defer { try? FileManager.default.removeItem(at: dir) }
        let body = try Self.sessionBody()
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let saved = SavedModel(api: api)
        saved.widget = share
        let (auth, tokens) = Self.authWithKeychain(share: share, api: api)
        auth.onSignOut = { saved.reset() }

        StubURLProtocol.recorded = []
        StubURLProtocol.routes = ["/api/auth/email/consume": .init(status: 200, json: body.full),
                                  "/api/me/saved-concerts": .init(status: 200, json: Self.savedJSON(key: "a", title: "A"))]
        await auth.handleEmailLink(token: "link-a")
        guard case .signedIn = auth.state else { Issue.record("A not signed in: \(auth.state)"); return }
        await saved.load()
        #expect(store.read()?.shows.map(\.eventKey) == ["a"])

        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: Self.savedJSON(key: "a-late", title: "A"), delay: 0.6)
        let late = Task { await saved.refreshQuietly() }
        try await Self.widgetWaitUntil { Self.savedReads() == 2 }
        await auth.signOut()
        #expect(store.read() == nil)

        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: Self.savedJSON(key: "b", title: "B"))
        await auth.handleEmailLink(token: "link-b")
        guard case .signedIn = auth.state else { Issue.record("B not signed in: \(auth.state)"); return }
        await saved.load()
        await late.value
        #expect(saved.events.map(\.eventKey) == ["b"], "A's late answer reached B's list")
        #expect(store.read()?.shows.map(\.eventKey) == ["b"], "B's file is missing or holds A's show")
        try? await CachedProfile.clear()
        await tokens.clear()
    }
}
