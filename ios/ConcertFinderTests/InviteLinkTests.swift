import Foundation
import Testing

@testable import ConcertFinder

/// Invite links (`https://<site>/login?invite=CODE`) and the sign-up options
/// a code puts on the login screen.
struct InviteLinkTests {

    private let host = "concertfinder.app"

    private func code(_ string: String) -> String? {
        InviteLink.code(from: URL(string: string)!, expectedHost: host)
    }

    // MARK: - Parsing

    @Test func readsTheCodeFromOurLink() {
        #expect(code("https://concertfinder.app/login?invite=ABCD2345") == "ABCD2345")
        #expect(code("https://CONCERTFINDER.app/login?invite=ABCD2345") == "ABCD2345")
        #expect(code("https://concertfinder.app/login?invite=%20ABCD2345%20") == "ABCD2345")
    }

    /// The same checks EmailLink makes: a lookalike host, plain http or
    /// another path is not our invite link.
    @Test func refusesOtherHostsSchemesAndPaths() {
        #expect(code("https://concertfinder.app.evil.example/login?invite=ABCD") == nil)
        #expect(code("https://evil.example/login?invite=ABCD") == nil)
        #expect(code("http://concertfinder.app/login?invite=ABCD") == nil)
        #expect(code("https://concertfinder.app/login/extra?invite=ABCD") == nil)
        #expect(code("https://concertfinder.app/signup?invite=ABCD") == nil)
        #expect(code("https://concertfinder.app/app/auth/email?invite=ABCD") == nil)
    }

    @Test func refusesALinkWithoutACode() {
        #expect(code("https://concertfinder.app/login") == nil)
        #expect(code("https://concertfinder.app/login?invite=") == nil)
        #expect(code("https://concertfinder.app/login?invite=%20%20") == nil)
        #expect(code("https://concertfinder.app/login?code=ABCD") == nil)
        #expect(code("https://concertfinder.app/login?invite=" + String(repeating: "A", count: 65)) == nil)
    }

    /// The web reports a refused sign-up back to /login with an error and the
    /// code it refused. That is the browser's page, not a link to act on.
    @Test func ignoresALinkCarryingAnError() {
        #expect(code("https://concertfinder.app/login?error=invite_invalid&invite=ABCD") == nil)
        #expect(code("https://concertfinder.app/login?invite=ABCD&error=") == nil)
    }

    /// An email link must still be read as one, and never as an invite.
    @Test func doesNotClaimEmailLinks() {
        let email = URL(string: "https://concertfinder.app/app/auth/email?token=abc&invite=ABCD")!
        #expect(InviteLink.code(from: email, expectedHost: host) == nil)
        #expect(EmailLink.token(from: email, expectedHost: host) == "abc")
    }

    // MARK: - When a link is acted on

    @Test @MainActor func acceptsALinkOnlyWithoutASession() throws {
        let me = try ModelDecodingTests.decode(MobileExchangeResponse.self, "session-email").user
        #expect(AuthController.acceptsInviteLink(in: .loading))
        #expect(AuthController.acceptsInviteLink(in: .signedOut))
        #expect(!AuthController.acceptsInviteLink(in: .signedIn(me)))
        #expect(!AuthController.acceptsInviteLink(in: .updateRequired))
    }

    /// A cold launch: the link arrives while the session is still being
    /// restored, before there is a login screen. The code must survive the
    /// restore that ends signed out, and be handed over exactly once.
    @Test @MainActor func aLinkFromAColdLaunchReachesTheLoginScreen() async {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [OfflineURLProtocol.self]
        let api = APIClient(
            baseURL: URL(string: "https://offline.invalid")!,
            tokens: StubTokenStore(),
            session: URLSession(configuration: configuration)
        )
        let auth = AuthController(
            api: api,
            tokens: KeychainTokenStore(service: "com.concertfinder.tests.\(UUID().uuidString)"),
            baseURL: URL(string: "https://offline.invalid")!
        )
        #expect(auth.state == .loading)
        auth.receiveInviteLink(code: "ABCD2345")
        await auth.restore()
        #expect(auth.state == .signedOut)
        #expect(auth.takePendingInviteCode() == "ABCD2345")
        #expect(auth.takePendingInviteCode() == nil)
    }

    // MARK: - Which options show

    private func options(
        createTab: Bool = true,
        inviteRequired: Bool = true,
        open: Bool = true,
        code: String = "",
        spotifyInvite: Bool = false,
        checking: Bool = false
    ) -> SignupOptions {
        SignupOptions.resolve(
            onCreateTab: createTab,
            inviteRequired: inviteRequired,
            spotifySignupsOpen: open,
            inviteCode: code,
            isSpotifyInvite: spotifyInvite,
            isCheckingInvite: checking
        )
    }

    /// What App Review sees with no code: unchanged.
    @Test func noCodeKeepsTheStandardLayout() {
        let o = options()
        #expect(o.layout == .standard)
        #expect(!o.showsSpotify)
        #expect(o.showsSpotifyInviteHint)
        #expect(!o.showsNonSpotifyNote)
        #expect(!o.appleAndEmailEnabled)
    }

    /// An ordinary invite: also unchanged.
    @Test func aStandardInviteKeepsTheStandardLayout() {
        let o = options(code: "ABCD")
        #expect(o.layout == .standard)
        #expect(!o.showsSpotify)
        #expect(o.showsSpotifyInviteHint)
        #expect(o.appleAndEmailEnabled)
    }

    @Test func aSpotifyInvitePutsSpotifyFirst() {
        let o = options(code: "ABCD", spotifyInvite: true)
        #expect(o.layout == .spotifyFirst)
        #expect(o.showsSpotify)
        #expect(o.spotifyEnabled)
        #expect(o.showsNonSpotifyNote)
        // Apple stays on screen and usable (guideline 4.8).
        #expect(o.appleAndEmailEnabled)
        #expect(!o.showsSpotifyInviteHint)
    }

    /// No place free: a Spotify invite cannot be used for Spotify, so the
    /// screen is the ordinary one and says nothing about Spotify.
    @Test func aSpotifyInviteWithSignupsClosedIsStandard() {
        let o = options(open: false, code: "ABCD", spotifyInvite: true)
        #expect(o.layout == .standard)
        #expect(!o.showsSpotify)
        #expect(!o.showsSpotifyInviteHint)
        #expect(o.appleAndEmailEnabled)
    }

    /// While the code is checked, a tap on Apple or email could spend a
    /// Spotify invite before the screen has said it is one.
    @Test func appleAndEmailWaitForTheCheck() {
        let o = options(code: "ABCD", checking: true)
        #expect(o.layout == .standard)
        #expect(!o.appleAndEmailEnabled)
    }

    /// A failed check answers "not a Spotify invite" and ends the wait.
    @Test func aFailedCheckEnablesThemAgain() {
        let o = options(code: "ABCD", spotifyInvite: false, checking: false)
        #expect(o.appleAndEmailEnabled)
        #expect(o.layout == .standard)
    }

    /// Sign in never needs a code, so neither a code nor a check holds it.
    @Test func signInTabIsUnaffected() {
        let o = options(createTab: false, code: "ABCD", spotifyInvite: true, checking: true)
        #expect(o.layout == .standard)
        #expect(o.showsSpotify)
        #expect(o.spotifyEnabled)
        #expect(o.appleAndEmailEnabled)
    }

    /// A deployment without the gate: Spotify below Apple and email while a
    /// place is free, as before.
    @Test func noGateKeepsTheStandardLayout() {
        #expect(options(inviteRequired: false) == SignupOptions(
            layout: .standard, showsSpotify: true, showsSpotifyInviteHint: false,
            showsNonSpotifyNote: false, spotifyEnabled: true, appleAndEmailEnabled: true))
        #expect(!options(inviteRequired: false, open: false).showsSpotify)
    }
}

/// Every request fails as if offline. Its own class rather than the shared
/// StubURLProtocol, whose route table belongs to a serialized suite.
private final class OfflineURLProtocol: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() {
        client?.urlProtocol(self, didFailWithError: URLError(.notConnectedToInternet))
    }
    override func stopLoading() {}
}
