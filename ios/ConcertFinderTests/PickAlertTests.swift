import Foundation
import Testing

@testable import ConcertFinder

/// CF-B42c: alerts for picks in the app. In the serialized session suite
/// because these drive models through the shared URL stub.
extension SessionLifecycleTests {

    private static let picksWithAlertsJSON = """
    {"picks": [
      {"attraction_id": "K1", "name": "Brad Mehldau", "alerts": false},
      {"attraction_id": "K2", "name": "Ghost", "alerts": false}
    ], "max": 30}
    """

    private static let olderPicksJSON = """
    {"picks": [{"attraction_id": "K1", "name": "Brad Mehldau"}], "max": 30}
    """

    private static let alertFeedJSON = """
    {
      "location": {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50, "is_default": false},
      "count": 1,
      "events": [{
        "event_key": "evt-1", "date": "2099-06-01T20:00:00Z", "venue": "9:30 Club",
        "city": "Washington", "state": "DC",
        "acts": [{"artist": {"id": "tm:K1", "name": "Brad Mehldau"}, "dedup_key": "d1", "saved": true}],
        "links": []
      }],
      "facets": {"genres": [], "venues": []},
      "computed_at": "2099-05-30T12:00:00Z", "refreshing": false, "complete": true
    }
    """

    private static let bellPath = "/api/me/subscribed-artists/tm:K1"

    private static func pickRoutes(_ picks: String = picksWithAlertsJSON) {
        StubURLProtocol.routes = [
            "/api/me/picks": .init(status: 200, json: picks),
            "/api/me/picks/K1": .init(status: 204),
            "/api/me/picks/alerts": .init(status: 200, json: #"{"alerts": 2}"#),
            "/api/me/genres": .init(status: 200, json: #"{"picks": [], "max": 5}"#),
            "/api/me/genres/available": .init(status: 200, json: #"{"genres": []}"#),
            bellPath: .init(status: 204),
            "/api/me/email-prefs": .init(status: 204),
        ]
        StubURLProtocol.recorded = []
    }

    /// Everything sent that changes something.
    private static var writes: [StubURLProtocol.Recorded] {
        StubURLProtocol.recorded.filter { $0.method != "GET" }
    }

    private static func body(_ request: StubURLProtocol.Recorded) throws -> [String: AnyHashable] {
        let data = try #require(request.body)
        return try #require(try JSONSerialization.jsonObject(with: data) as? [String: AnyHashable])
    }

    @MainActor private static func loadedPicks(_ api: APIClient) async -> PicksModel {
        let picks = PicksModel(api: api)
        await picks.load()
        StubURLProtocol.recorded = []
        return picks
    }

    @MainActor private static func until(_ done: () -> Bool) async throws {
        let clock = ContinuousClock()
        let end = clock.now + .seconds(20)
        while !done(), clock.now < end { try await Task.sleep(for: .milliseconds(10)) }
        try #require(done())
    }

    private static func account(_ id: String = "u1", email: String? = "set",
                                push: Bool = false, instant: Bool = false) -> Me {
        Me(id: id, spotifyUserId: "", displayName: "Sam", email: email,
           instantNotifyOptIn: instant, pushOptIn: push)
    }

    /// Stands in for iOS's permission dialog and counts how often it is asked.
    @MainActor private final class Permission {
        var asked = 0
        var answer = true
        var whileAsking: () -> Void = {}
        func request() async -> Bool {
            asked += 1
            whileAsking()
            return answer
        }
    }

    @MainActor private static func prompt(
        _ api: APIClient, me: Me, picks: PicksModel, permission: Permission
    ) -> (AlertPromptModel, AuthController) {
        let auth = AuthController(api: api, tokens: KeychainTokenStore(), baseURL: URL(string: "https://stub.invalid")!)
        auth.updateProfile(me)
        let model = AlertPromptModel(
            api: api, auth: auth,
            session: { picks.generation },
            requestPermission: { await permission.request() }
        )
        return (model, auth)
    }

    // MARK: - Shapes

    @MainActor @Test func artistPicksDecodeAlertsAndAnOlderServerGetsNoBell() async throws {
        let fixture = try ModelDecodingTests.decode(ArtistPicksResponse.self, "artist-picks")
        #expect(fixture.picks?.map(\.alerts) == [true, false])

        Self.pickRoutes(Self.olderPicksJSON)
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let pick = try #require(picks.artists.first)
        #expect(pick.alerts == nil)
        #expect(!picks.supportsAlerts)
        let turnedOn = await picks.toggleAlert(pick)
        #expect(!turnedOn)
        #expect(Self.writes.isEmpty)
    }

    // MARK: - The bell

    @MainActor @Test func theBellSubscribesByTMIDWithTheNameAndUnsubscribes() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))

        let turnedOn = await picks.toggleAlert(picks.artists[0])
        #expect(turnedOn)
        #expect(picks.artists.map(\.alerts) == [true, false])
        var sent = try #require(Self.writes.last)
        #expect(sent.method == "POST")
        #expect(sent.target == Self.bellPath)
        #expect(try Self.body(sent) == ["display_name": "Brad Mehldau"])

        let turnedOnAgain = await picks.toggleAlert(picks.artists[0])
        #expect(!turnedOnAgain)
        #expect(picks.artists[0].alerts == false)
        sent = try #require(Self.writes.last)
        #expect(sent.method == "DELETE")
        #expect(sent.target == Self.bellPath)
        #expect(Self.writes.count == 2)
        #expect(picks.alertError == nil)
    }

    @MainActor @Test(arguments: [
        (500, "Couldn't turn on alerts for Brad Mehldau. Try again."),
        (409, "You've reached the limit on alerts. Turn one off to add another."),
    ])
    func aRefusedBellGoesBackAndSaysWhy(status: Int, message: String) async throws {
        Self.pickRoutes()
        StubURLProtocol.routes[Self.bellPath] = .init(status: status)
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        var patches: [Bool] = []
        picks.onAlertChanged = { _, on in patches.append(on) }

        let turnedOn = await picks.toggleAlert(picks.artists[0])

        #expect(!turnedOn)
        #expect(picks.artists[0].alerts == false)
        #expect(picks.alertError == message)
        #expect(patches == [true, false])
    }

    @MainActor @Test func aSecondTapWhileTheBellIsInFlightIsIgnored() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes[Self.bellPath] = .init(status: 204, delay: 0.5)
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let pick = picks.artists[0]

        let first = Task { await picks.toggleAlert(pick) }
        try await Self.until { !Self.writes.isEmpty }
        let second = await picks.toggleAlert(pick)
        // A reload that answers meanwhile does not undo the optimistic state.
        await picks.load()

        #expect(!second)
        #expect(picks.artists[0].alerts == true)
        #expect(await first.value)
        #expect(Self.writes.count == 1)
    }

    /// The page reloads when it appears, over the list it already shows. A
    /// bell pressed and answered while the reload's other half (the genres) is
    /// still out must not go back to what the reload read before the press.
    @MainActor @Test func aReloadReadBeforeTheBellDoesNotPutItBack() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        StubURLProtocol.routes["/api/me/genres"] = .init(status: 200, json: #"{"picks": [], "max": 5}"#, delay: 1)

        let reload = Task { await picks.load() }
        try await Self.until { StubURLProtocol.recorded.count >= 2 }
        let turnedOn = await picks.toggleAlert(picks.artists[0])
        try #require(turnedOn)
        try #require(picks.artists[0].alerts == true)
        await reload.value

        #expect(picks.artists[0].alerts == true, "the server holds the alert; the bell must not read off")
    }

    /// Picks as the server had them before a change, with the genres half of
    /// the reload still out while the test changes something.
    @MainActor private static func slowReload(_ picks: PicksModel) async throws -> Task<Void, Never> {
        StubURLProtocol.routes["/api/me/genres"] = .init(status: 200, json: #"{"picks": [], "max": 5}"#, delay: 1)
        StubURLProtocol.recorded = []
        let reload = Task { await picks.load() }
        try await until { StubURLProtocol.recorded.count >= 2 }
        return reload
    }

    @MainActor @Test func aReloadReadBeforeTheBellWentOffDoesNotTurnItOn() async throws {
        Self.pickRoutes(Self.picksWithAlertsJSON.replacingOccurrences(of: "false", with: "true"))
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let reload = try await Self.slowReload(picks)

        _ = await picks.toggleAlert(picks.artists[0])
        await reload.value

        #expect(picks.artists.map(\.alerts) == [false, true])
    }

    @MainActor @Test func aReloadReadBeforeAnAddAndARemoveUndoesNeither() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let reload = try await Self.slowReload(picks)
        StubURLProtocol.routes["/api/me/picks"] = .init(
            status: 200, json: #"{"attraction_id": "K9", "name": "Low", "alerts": false}"#)

        await picks.add(PickSearchResult(attractionId: "K9", name: "Low", genre: nil,
                                         imageUrl: nil, upcoming: 1, exact: true))
        await picks.remove(picks.artists[0])
        try #require(picks.artists.map(\.attractionId) == ["K2", "K9"])
        await reload.value

        #expect(picks.artists.map(\.attractionId) == ["K2", "K9"])
    }

    @MainActor @Test func aFailedChangeKeepsTheEarlierOneOverAReload() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let reload = try await Self.slowReload(picks)

        _ = await picks.toggleAlert(picks.artists[0])
        StubURLProtocol.routes[Self.bellPath] = .init(status: 500)
        _ = await picks.toggleAlert(picks.artists[0])
        try #require(picks.alertError != nil)
        await reload.value

        #expect(picks.artists[0].alerts == true)
    }

    /// The overlay is per artist: what the reload read about the others (K2's
    /// bell, a pick made on the site) still arrives, and the last of several
    /// changes to one artist wins.
    @MainActor @Test func aReloadKeepsItsOwnNewsBesideTheLatestChange() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        StubURLProtocol.routes["/api/me/picks"] = .init(status: 200, json: """
        {"picks": [
          {"attraction_id": "K1", "name": "Brad Mehldau", "alerts": true},
          {"attraction_id": "K2", "name": "Ghost", "alerts": true},
          {"attraction_id": "K3", "name": "Low", "alerts": false}
        ], "max": 30}
        """)
        let reload = try await Self.slowReload(picks)
        StubURLProtocol.routes["/api/me/picks"] = .init(
            status: 200, json: #"{"attraction_id": "K1", "name": "Brad Mehldau", "alerts": false}"#)

        await picks.remove(picks.artists[0])
        await picks.add(PickSearchResult(attractionId: "K1", name: "Brad Mehldau", genre: nil,
                                         imageUrl: nil, upcoming: 1, exact: true))
        try #require(picks.artists.map(\.attractionId) == ["K2", "K1"])
        await reload.value

        #expect(picks.error == nil)
        #expect(Dictionary(uniqueKeysWithValues: picks.artists.map { ($0.attractionId, $0.alerts) })
            == ["K1": false, "K2": true, "K3": false])
    }

    @MainActor @Test func aReloadReadBeforeOnboardingsSwitchDoesNotTurnTheBellsOff() async throws {
        Self.pickRoutes()
        let (onboarding, picks) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        let reload = try await Self.slowReload(picks)
        onboarding.alertsOn = true

        await onboarding.finishPicks { false }
        await reload.value

        #expect(picks.artists.map(\.alerts) == [true, true])
    }

    /// A bell pressed in the feed must show: only a reload sent before a
    /// change here is corrected by it.
    @MainActor @Test func aReloadSentAfterAChangeTakesTheServersAnswer() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        _ = await picks.toggleAlert(picks.artists[0])
        _ = await picks.toggleAlert(picks.artists[0])
        try #require(picks.artists[0].alerts == false)
        StubURLProtocol.routes["/api/me/picks"] = .init(
            status: 200, json: Self.picksWithAlertsJSON.replacingOccurrences(of: "false", with: "true"))

        await picks.load()

        #expect(picks.artists.map(\.alerts) == [true, true])
    }

    @MainActor @Test func thePickBellAndTheFeedAndSavedBellsAgree() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/concerts"] = .init(status: 200, json: Self.alertFeedJSON)
        StubURLProtocol.routes["/api/me/saved-concerts"] = .init(status: 200, json: Self.alertFeedJSON)
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let feed = FeedModel(api: api)
        let saved = SavedModel(api: api)
        saved.widget = RecordingWidget()
        await feed.load()
        await saved.load()
        let picks = await Self.loadedPicks(api)
        AppContainer.linkBells(picks: picks, feed: feed, saved: saved)

        _ = await picks.toggleAlert(picks.artists[0])

        #expect(feed.events.first?.acts.first?.isSubscribed == true)
        #expect(saved.events.first?.acts.first?.isSubscribed == true)
        #expect(!Self.writes.isEmpty)
        #expect(!StubURLProtocol.recorded.contains { $0.method == "GET" }, "patched, not fetched")

        // Removing the pick takes its alert, and the other bells, with it.
        await picks.remove(picks.artists[0])
        #expect(feed.events.first?.acts.first?.isSubscribed == false)
        #expect(saved.events.first?.acts.first?.isSubscribed == false)
    }

    @MainActor @Test func removingAPickTurnsItsAlertOff() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))

        await picks.remove(picks.artists[0])

        #expect(Self.writes.map(\.method) == ["DELETE"])
        #expect(Self.writes.map(\.target) == ["/api/me/picks/K1?alerts=off"])
        #expect(picks.artists.map(\.attractionId) == ["K2"])
    }

    // MARK: - Onboarding

    @MainActor private static func onPicksStep(_ api: APIClient) async throws -> (OnboardingModel, PicksModel) {
        let picks = PicksModel(api: api)
        let onboarding = OnboardingModel(api: api, picks: picks)
        StubURLProtocol.routes["/api/me/location"] = .init(status: 200, json: """
        {"latitude": 38.9, "longitude": -77.0, "radius_miles": 50, "is_default": false}
        """)
        // No name and an address: the name step, then picks.
        await onboarding.evaluate(Me(id: "u1", spotifyUserId: "", displayName: "", email: "set"))
        onboarding.advance()
        try #require(onboarding.currentStep == .picks)
        StubURLProtocol.recorded = []
        return (onboarding, picks)
    }

    @MainActor @Test func onboardingSendsNothingWithTheSwitchOff() async throws {
        Self.pickRoutes()
        let (onboarding, _) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        #expect(!onboarding.alertsOn)

        await onboarding.finishPicks { true }

        #expect(Self.writes.isEmpty)
        #expect(onboarding.phase == .done)
        #expect(onboarding.feedNotice == nil)
    }

    @MainActor @Test(arguments: [true, false])
    func onboardingWithTheSwitchOnSendsOneRequest(needsChannel: Bool) async throws {
        Self.pickRoutes()
        let (onboarding, picks) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        onboarding.alertsOn = true

        await onboarding.finishPicks { needsChannel }

        #expect(Self.writes.map(\.target) == ["/api/me/picks/alerts"])
        #expect(Self.writes.map(\.method) == ["POST"])
        #expect(try Self.body(Self.writes[0]) == ["enabled": true])
        #expect(onboarding.isAskingHowToTell == needsChannel)
        #expect((onboarding.phase == .done) == !needsChannel)
        #expect(!picks.artistsLocked)
        #expect(picks.artists.map(\.alerts) == [true, true], "Settings shows them on before it reloads")
    }

    @MainActor @Test func onboardingAgainstAnOlderServerSendsNoAlertRequest() async throws {
        Self.pickRoutes(Self.olderPicksJSON)
        let (onboarding, picks) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        #expect(!picks.supportsAlerts)
        onboarding.alertsOn = true

        await onboarding.finishPicks { true }

        #expect(Self.writes.isEmpty)
        #expect(onboarding.phase == .done)
        #expect(onboarding.feedNotice == nil)
    }

    @MainActor @Test func aFailedSwitchStillEndsOnboardingAndTellsTheFeed() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/picks/alerts"] = .init(status: 409)
        let (onboarding, _) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        onboarding.alertsOn = true

        await onboarding.finishPicks { true }

        #expect(onboarding.phase == .done)
        #expect(!onboarding.isAskingHowToTell)
        #expect(onboarding.feedNotice == "Alerts couldn't be turned on. You can try again in Settings.")
    }

    @MainActor @Test func continueWaitsForAnArtistChangeAndArtistsAreFixedWhileItWorks() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/picks/K1"] = .init(status: 204, delay: 0.5)
        StubURLProtocol.routes["/api/me/picks/alerts"] = .init(status: 200, json: #"{"alerts": 1}"#, delay: 0.5)
        let (onboarding, picks) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        onboarding.alertsOn = true

        let removing = Task { await picks.remove(picks.artists[0]) }
        try await Self.until { picks.isChangingArtists }
        #expect(!onboarding.canFinishPicks)
        await onboarding.finishPicks { false }
        #expect(!Self.writes.contains { $0.target == "/api/me/picks/alerts" })
        await removing.value
        #expect(onboarding.canFinishPicks)

        StubURLProtocol.recorded = []
        let finishing = Task { await onboarding.finishPicks { false } }
        try await Self.until { onboarding.isFinishing }
        #expect(!onboarding.canFinishPicks)
        await picks.remove(picks.artists[0])
        await picks.add(PickSearchResult(attractionId: "K9", name: "X", genre: nil,
                                         imageUrl: nil, upcoming: 1, exact: true))
        await finishing.value
        #expect(Self.writes.map(\.target) == ["/api/me/picks/alerts"])
    }

    // MARK: - The prompt

    @MainActor @Test(arguments: [(false, false, true), (true, false, false), (false, true, false), (true, true, false)])
    func thePromptShowsOnlyWithBothChannelsOff(push: Bool, instant: Bool, shows: Bool) async {
        Self.pickRoutes()
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let permission = Permission()
        let (prompt, _) = Self.prompt(api, me: Self.account(push: push, instant: instant),
                                      picks: PicksModel(api: api), permission: permission)

        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")

        #expect(prompt.isShowing == shows)
        #expect(permission.asked == 0)
        try? await CachedProfile.clear()
    }

    @MainActor @Test func notificationsAllowedSetsPushOnce() async throws {
        Self.pickRoutes()
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let permission = Permission()
        let (prompt, auth) = Self.prompt(api, me: Self.account(), picks: PicksModel(api: api), permission: permission)
        var closed = 0
        prompt.onClose = { closed += 1 }
        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")
        #expect(permission.asked == 0)

        await prompt.chooseNotifications()

        #expect(permission.asked == 1)
        #expect(Self.writes.map(\.target) == ["/api/me/email-prefs"])
        #expect(try Self.body(Self.writes[0]) == ["push_opt_in": true])
        #expect(auth.me?.pushOptIn == true)
        #expect(closed == 1)
        // Once per visit, even if the channel is turned off again.
        auth.updateProfile(Self.account())
        prompt.alertTurnedOn(id: "K2", name: "Ghost")
        #expect(!prompt.isShowing)
        try? await CachedProfile.clear()
    }

    @MainActor @Test func notificationsRefusedSetsNothingAndLeavesEmailOffered() async throws {
        Self.pickRoutes()
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let permission = Permission()
        permission.answer = false
        let (prompt, auth) = Self.prompt(api, me: Self.account(), picks: PicksModel(api: api), permission: permission)
        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")

        await prompt.chooseNotifications()

        #expect(prompt.permissionDenied)
        #expect(prompt.isShowing)
        #expect(!prompt.isBusy)
        #expect(Self.writes.isEmpty)
        #expect(auth.me?.pushOptIn == false)

        await prompt.chooseEmail()
        #expect(try Self.body(Self.writes[0]) == ["instant_notify_opt_in": true])
        #expect(auth.me?.instantNotifyOptIn == true)
        #expect(!prompt.isShowing)
        #expect(permission.asked == 1)
        try? await CachedProfile.clear()
    }

    @MainActor @Test func emailWithNoAddressAsksForOneThenOptsIn() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/email-prefs"] = .init(status: 409, json: "email_required")
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let permission = Permission()
        let (prompt, auth) = Self.prompt(api, me: Self.account(email: nil), picks: PicksModel(api: api), permission: permission)
        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")

        // An address turning up without "Email" having been pressed sends nothing.
        await prompt.addressConfirmed()
        #expect(Self.writes.isEmpty)

        await prompt.chooseEmail()
        #expect(prompt.needsAddress)
        #expect(prompt.isShowing)
        #expect(auth.me?.instantNotifyOptIn == false)

        StubURLProtocol.routes["/api/me/email-prefs"] = .init(status: 204)
        StubURLProtocol.recorded = []
        auth.updateProfile(Self.account())
        await prompt.addressConfirmed()
        await prompt.addressConfirmed()

        #expect(Self.writes.count == 1)
        #expect(try Self.body(Self.writes[0]) == ["instant_notify_opt_in": true])
        #expect(auth.me?.instantNotifyOptIn == true)
        #expect(!prompt.isShowing)
        #expect(permission.asked == 0)
        try? await CachedProfile.clear()
    }

    @MainActor @Test func aFailureLeavesThePromptUsableAndNotNowSendsNothing() async {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/email-prefs"] = .init(status: 500)
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let permission = Permission()
        let (prompt, auth) = Self.prompt(api, me: Self.account(), picks: PicksModel(api: api), permission: permission)
        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")

        await prompt.chooseEmail()
        #expect(prompt.error != nil)
        #expect(prompt.isShowing)
        #expect(!prompt.isBusy)
        await prompt.chooseNotifications()
        #expect(prompt.error != nil)
        #expect(prompt.isShowing)
        #expect(auth.me?.pushOptIn == false)

        StubURLProtocol.recorded = []
        prompt.notNow()
        #expect(!prompt.isShowing)
        #expect(Self.writes.isEmpty)
        try? await CachedProfile.clear()
    }

    // MARK: - Sign-out

    @MainActor @Test func lateAnswersAfterSignOutChangeNoPicks() async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        var patches: [Bool] = []
        picks.onAlertChanged = { _, on in patches.append(on) }
        StubURLProtocol.routes[Self.bellPath] = .init(status: 500, delay: 0.5)
        StubURLProtocol.routes["/api/me/picks"] = .init(status: 200, json: Self.picksWithAlertsJSON, delay: 0.5)
        picks.alertError = "old"

        let bell = Task { await picks.toggleAlert(picks.artists[0]) }
        let reload = Task { await picks.load() }
        try await Self.until { StubURLProtocol.recorded.count >= 3 }
        picks.reset()
        #expect(picks.artists.isEmpty)
        #expect(picks.alertError == nil)
        #expect(!picks.isChangingArtists)

        let turnedOn = await bell.value
        await reload.value
        #expect(!turnedOn)
        #expect(picks.artists.isEmpty)
        #expect(!picks.isLoaded)
        #expect(picks.alertError == nil)
        #expect(patches == [true], "no rollback onto the next account's lists")
    }

    /// Success, not only failure: the next account picked the same artist.
    @MainActor @Test(arguments: [true, false])
    func aLateSuccessAfterSignOutLeavesTheNextAccountsPickAlone(removing: Bool) async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        StubURLProtocol.routes[Self.bellPath] = .init(status: 204, delay: 1)
        StubURLProtocol.routes["/api/me/picks/K1"] = .init(status: 204, delay: 1)
        let pick = picks.artists[0]

        let late = Task { () -> Bool in
            if removing { await picks.remove(pick); return false }
            return await picks.toggleAlert(pick)
        }
        try await Self.until { !Self.writes.isEmpty }
        picks.reset()
        var patches: [Bool] = []
        picks.onAlertChanged = { _, on in patches.append(on) }
        await picks.load()
        let asks = await late.value

        #expect(!asks, "no prompt for the account that left")
        #expect(picks.artists.map(\.attractionId) == ["K1", "K2"])
        #expect(picks.artists.map(\.alerts) == [false, false])
        #expect(patches.isEmpty)
    }

    @MainActor @Test(arguments: [true, false])
    func aLateAnswerDoesNotFreeTheNextAccountsRequest(removing: Bool) async throws {
        Self.pickRoutes()
        let picks = await Self.loadedPicks(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        StubURLProtocol.routes[Self.bellPath] = .init(status: 204, delay: 1)
        StubURLProtocol.routes["/api/me/picks/K1"] = .init(status: 204, delay: 1)
        let pick = picks.artists[0]

        let late = Task {
            if removing { await picks.remove(pick) } else { _ = await picks.toggleAlert(pick) }
        }
        try await Self.until { !Self.writes.isEmpty }
        picks.reset()
        await picks.load()
        // The next account's own bell on the same artist, slower still.
        StubURLProtocol.routes[Self.bellPath] = .init(status: 204, delay: 2)
        StubURLProtocol.recorded = []
        let next = Task { await picks.toggleAlert(picks.artists[0]) }
        try await Self.until { !Self.writes.isEmpty }
        await late.value

        #expect(picks.busyArtistIDs == ["K1"])
        _ = await picks.toggleAlert(picks.artists[0])
        #expect(Self.writes.count == 1)
        #expect(await next.value)
    }

    @MainActor @Test func aLateSwitchAnswerAfterSignOutChangesNothing() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/picks/alerts"] = .init(status: 500, delay: 0.5)
        let (onboarding, picks) = try await Self.onPicksStep(StubURLProtocol.makeClient(tokens: StubTokenStore()))
        onboarding.alertsOn = true

        let finishing = Task { await onboarding.finishPicks { true } }
        try await Self.until { !Self.writes.isEmpty }
        picks.reset()
        onboarding.reset()
        await finishing.value

        #expect(onboarding.phase == .unknown)
        #expect(!onboarding.alertsOn)
        #expect(!onboarding.isFinishing)
        #expect(!onboarding.isAskingHowToTell)
        #expect(onboarding.feedNotice == nil)
        #expect(!picks.artistsLocked)
    }

    @MainActor @Test func anAnswerFromTheSystemDialogAfterSignOutOptsNobodyIn() async {
        Self.pickRoutes()
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let picks = PicksModel(api: api)
        let permission = Permission()
        let (prompt, auth) = Self.prompt(api, me: Self.account(), picks: picks, permission: permission)
        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")
        permission.whileAsking = {
            picks.reset()
            auth.updateProfile(Self.account("u2"))
        }

        await prompt.chooseNotifications()

        #expect(Self.writes.isEmpty)
        #expect(auth.me?.pushOptIn == false)
        try? await CachedProfile.clear()
    }

    @MainActor @Test func aLateEmailAnswerDoesNotTouchTheNextAccount() async throws {
        Self.pickRoutes()
        StubURLProtocol.routes["/api/me/email-prefs"] = .init(status: 204, delay: 0.5)
        let api = StubURLProtocol.makeClient(tokens: StubTokenStore())
        let picks = PicksModel(api: api)
        let (prompt, auth) = Self.prompt(api, me: Self.account(), picks: picks, permission: Permission())
        prompt.alertTurnedOn(id: "K1", name: "Brad Mehldau")

        let choosing = Task { await prompt.chooseEmail() }
        try await Self.until { !Self.writes.isEmpty }
        picks.reset()
        auth.updateProfile(Self.account("u2"))
        await choosing.value

        #expect(auth.me?.id == "u2")
        #expect(auth.me?.instantNotifyOptIn == false)
        try? await CachedProfile.clear()
    }
}
