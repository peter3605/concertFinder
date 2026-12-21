import Foundation
import Observation

/// The "Ask for an invite" form on the Create an account tab (CF-B38b,
/// docs/specs/invite-requests.md). The same words as the site
/// (web/src/components/invite-request.tsx); change both together.
///
/// The server answers 202 for every well-formed address, so the confirmation
/// says the same thing whatever the address. Nothing here is persisted or
/// logged: the address lives in this object and goes with it.
@MainActor
@Observable
final class InviteRequestModel {
    enum Phase: Equatable {
        case closed
        case editing
        case sending
        case done
        case failed(String)
    }

    private(set) var phase: Phase = .closed
    var email = ""

    private let sender: @MainActor (String) async throws -> Void

    init(sender: @escaping @MainActor (String) async throws -> Void) {
        self.sender = sender
    }

    /// The control exists only where the invite field does.
    static func isOffered(inviteRequired: Bool, onCreateTab: Bool) -> Bool {
        inviteRequired && onCreateTab
    }

    var trimmedEmail: String { email.trimmingCharacters(in: .whitespacesAndNewlines) }
    var isSending: Bool { phase == .sending }
    var canSend: Bool { !trimmedEmail.isEmpty && !isSending }
    var errorMessage: String? {
        if case .failed(let message) = phase { return message }
        return nil
    }

    func open() {
        if phase == .closed { phase = .editing }
    }

    func send() async {
        guard canSend, phase != .done else { return }
        phase = .sending
        do {
            try await sender(trimmedEmail)
            phase = .done
        } catch is CancellationError {
            phase = .editing
        } catch {
            phase = .failed(Self.message(for: error))
        }
    }

    static func message(for error: Error) -> String {
        // A 429 arrives as `.throttled`, never as a status, so there is no
        // `case 429` below.
        if case .throttled = error as? APIError {
            return "Too many tries. Please wait a minute and try again."
        }
        switch (error as? APIError)?.status {
        case 400: return "Enter a valid email address."
        default: return "Something went wrong. Please try again."
        }
    }

    static let doneTitle = "Request received"
    static let doneBody = "We let people in a few at a time and read every request ourselves, so it can take a few days. If there's room, we'll email you an invite code. Already have an account? Use Sign in; you don't need a code."
}
