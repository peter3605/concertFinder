import Foundation
import Testing

@testable import ConcertFinder

/// CF-B38b: asking for an invite from the app. The model takes its sender as
/// a closure, so most of this needs no network; the wire checks go through
/// `StubURLProtocol` and so live in `SessionLifecycleTests`' serialized suite.
@MainActor
struct InviteRequestModelTests {

    private func model(failing error: Error? = nil, counter: CallCounter? = nil) -> InviteRequestModel {
        InviteRequestModel { _ in
            counter?.value += 1
            if let error { throw error }
        }
    }

    @Test func acceptedLeadsToDone() async {
        let m = model()
        m.open()
        m.email = "  someone@example.com "
        await m.send()
        #expect(m.phase == .done)
    }

    @Test(arguments: [
        (APIError.server(status: 400, message: nil), "Enter a valid email address."),
        (APIError.throttled(retryAfter: nil, reason: nil), "Too many tries. Please wait a minute and try again."),
        (APIError.server(status: 404, message: nil), "Something went wrong. Please try again."),
        (APIError.server(status: 500, message: nil), "Something went wrong. Please try again."),
        (APIError.server(status: 401, message: nil), "Something went wrong. Please try again."),
        (APIError.offline, "Something went wrong. Please try again."),
    ])
    func failuresKeepTheAddressAndShowTheSpecMessage(error: APIError, message: String) async {
        let m = model(failing: error)
        m.open()
        m.email = "someone@example.com"
        await m.send()
        #expect(m.phase == .failed(message))
        #expect(m.errorMessage == message)
        #expect(m.email == "someone@example.com")
        #expect(m.canSend)
    }

    @Test func sendIsDisabledForAnEmptyOrBlankAddress() async {
        let counter = CallCounter()
        let m = model(counter: counter)
        m.open()
        #expect(!m.canSend)
        m.email = "   "
        #expect(!m.canSend)
        await m.send()
        #expect(counter.value == 0)
        #expect(m.phase == .editing)
    }

    @Test func aSecondSendWhileOneIsInFlightDoesNothing() async {
        let counter = CallCounter()
        var release: CheckedContinuation<Void, Never>?
        let m = InviteRequestModel { _ in
            counter.value += 1
            await withCheckedContinuation { release = $0 }
        }
        m.open()
        m.email = "someone@example.com"
        let first = Task { await m.send() }
        while !m.isSending { await Task.yield() }
        #expect(!m.canSend)
        await m.send()
        #expect(counter.value == 1)
        release?.resume()
        await first.value
        #expect(m.phase == .done)
        #expect(counter.value == 1)
    }

    @Test func theControlIsOfferedOnlyWhereTheInviteFieldIs() {
        #expect(InviteRequestModel.isOffered(inviteRequired: true, onCreateTab: true))
        #expect(!InviteRequestModel.isOffered(inviteRequired: false, onCreateTab: true))
        #expect(!InviteRequestModel.isOffered(inviteRequired: true, onCreateTab: false))
    }
}

/// Nested in the serialized suite, which owns `StubURLProtocol`'s process-wide
/// route table. `.serialized` on a suite of its own would not stop it running
/// in parallel with that one.
extension SessionLifecycleTests {
    struct InviteRequestWireTests {

        @Test func postsTheTrimmedAddressWithNoAuthorizationEvenWithAStoredToken() async throws {
            StubURLProtocol.routes = ["/api/invite-requests": .init(status: 202, json: #"{"status":"received"}"#)]
            StubURLProtocol.recorded = []
            let client = StubURLProtocol.makeClient(tokens: StubTokenStore(token: "session-token"))
            let m = await MainActor.run {
                InviteRequestModel { email in try await client.requestInvite(email: email) }
            }
            await MainActor.run { m.open(); m.email = "  someone@example.com\n" }
            await m.send()
            let sent = StubURLProtocol.recorded.filter { $0.path == "/api/invite-requests" }
            #expect(sent.count == 1)
            #expect(sent[0].method == "POST")
            let body = try #require(sent[0].body)
            let json = try #require(try JSONSerialization.jsonObject(with: body) as? [String: String])
            #expect(json == ["email": "someone@example.com"])
            #expect(sent[0].authorization == nil)
            #expect(await m.phase == .done)
        }

        @Test func a401DoesNotSignAnyoneOut() async throws {
            StubURLProtocol.routes = ["/api/invite-requests": .init(status: 401, json: "{}")]
            let tokens = StubTokenStore(token: "session-token")
            let client = StubURLProtocol.makeClient(tokens: tokens)
            let flag = ExpiryFlag()
            await client.setInvalidationHandler(RecordingInvalidationHandler(flag: flag))
            let m = await MainActor.run {
                InviteRequestModel { email in try await client.requestInvite(email: email) }
            }
            await MainActor.run { m.open(); m.email = "someone@example.com" }
            await m.send()
            #expect(await m.errorMessage == "Something went wrong. Please try again.")
            #expect(!flag.didFire)
            #expect(await tokens.currentToken() == "session-token")
            #expect(await !tokens.didClear)
        }

        /// Real answers through the real client. The model tests above build their
        /// own errors, which proves nothing if the client maps that status to a
        /// different one: a 429 arrives as `APIError.throttled`, not `.server`.
        @Test(arguments: [
            (400, "Enter a valid email address."),
            (429, "Too many tries. Please wait a minute and try again."),
            (404, "Something went wrong. Please try again."),
            (500, "Something went wrong. Please try again."),
        ])
        @MainActor func aRefusalShowsTheSpecMessageAndKeepsTheAddress(status: Int, message: String) async {
            StubURLProtocol.routes = ["/api/invite-requests": .init(status: status, json: #"{"error":"x"}"#)]
            let client = StubURLProtocol.makeClient(tokens: StubTokenStore(token: nil))
            let m = InviteRequestModel { email in try await client.requestInvite(email: email) }
            m.open()
            m.email = "someone@example.com"
            await m.send()
            #expect(m.errorMessage == message)
            #expect(m.email == "someone@example.com")
            #expect(m.canSend)
        }

        /// The path the screen uses. A failure belongs to the form: the session
        /// state and the screen's shared error line stay as they were.
        @Test @MainActor func aFailureThroughAuthControllerLeavesItsStateAlone() async {
            StubURLProtocol.routes = ["/api/invite-requests": .init(status: 401, json: "{}")]
            let tokens = StubTokenStore(token: "session-token")
            let auth = AuthController(
                api: StubURLProtocol.makeClient(tokens: tokens),
                tokens: KeychainTokenStore(service: "com.concertfinder.tests.\(UUID().uuidString)"),
                baseURL: URL(string: "https://stub.invalid")!
            )
            let before = auth.state
            let m = InviteRequestModel { email in try await auth.requestInvite(email: email) }
            m.open()
            m.email = "someone@example.com"
            await m.send()
            #expect(m.errorMessage == "Something went wrong. Please try again.")
            #expect(auth.state == before)
            #expect(auth.authError == nil)
            #expect(await tokens.currentToken() == "session-token")
        }
    }
}
