import SwiftUI
import UIKit

/// "How should we tell you?" (CF-B42): asked after an alert is turned on when
/// neither push nor email alerts are on. Only its two buttons opt anyone in,
/// and "Not now" leaves the alert on, since the shows still reach the feed.
///
/// One instance is one visit to a screen: once answered it does not ask again.
/// The state is here rather than in the view so it can be tested with a faked
/// answer from iOS.
@MainActor
@Observable
final class AlertPromptModel {
    /// Whose alert the question names; nil when nothing has been asked yet or
    /// it has been answered.
    private(set) var name: String?
    /// The attraction ID behind `name`, nil for "your artists".
    private(set) var subjectID: String?
    private(set) var isBusy = false
    /// iOS said no, now or before.
    private(set) var permissionDenied = false
    /// "Email" was pressed and the account has no address.
    private(set) var needsAddress = false
    private(set) var error: String?
    var onClose: (@MainActor () -> Void)?

    private var answered = false
    private let api: APIClient
    private let auth: AuthController
    private let session: () -> Int
    private let requestPermission: () async -> Bool

    /// `session` changes at every sign-out. `requestPermission` asks iOS,
    /// registers the device and answers whether it was allowed.
    init(
        api: APIClient,
        auth: AuthController,
        session: @escaping () -> Int,
        requestPermission: @escaping () async -> Bool
    ) {
        self.api = api
        self.auth = auth
        self.session = session
        self.requestPermission = requestPermission
    }

    var isShowing: Bool { name != nil && auth.me?.needsAlertChannel == true }

    func alertTurnedOn(id: String?, name: String) {
        guard !answered, auth.me?.needsAlertChannel == true else { return }
        subjectID = id
        self.name = name
    }

    func chooseNotifications() async {
        guard !isBusy, let asked = currentAccount else { return }
        isBusy = true
        defer { isBusy = false }
        error = nil
        let allowed = await requestPermission()
        // Before the request, not only after: a preference sent now would
        // opt in whoever signed in while the system dialog was up.
        guard isStill(asked) else { return }
        permissionDenied = !allowed
        guard allowed else { return }
        do {
            try await api.updatePreferences(push: true)
            guard isStill(asked), var me = auth.me else { return }
            me.pushOptIn = true
            auth.updateProfile(me)
            close()
        } catch {
            guard isStill(asked) else { return }
            show(error)
        }
    }

    func chooseEmail() async {
        guard !isBusy, let asked = currentAccount else { return }
        isBusy = true
        defer { isBusy = false }
        error = nil
        needsAddress = false
        do {
            try await api.updatePreferences(instantNotify: true)
            guard isStill(asked), var me = auth.me else { return }
            me.instantNotifyOptIn = true
            auth.updateProfile(me)
            close()
        } catch APIError.server(409, _) {
            // email_required, the only conflict this endpoint answers.
            guard isStill(asked) else { return }
            needsAddress = true
        } catch {
            guard isStill(asked) else { return }
            show(error)
        }
    }

    /// An address was confirmed while the prompt waited for one. The opt-in
    /// follows only because "Email" was pressed. Safe to call twice.
    func addressConfirmed() async {
        guard needsAddress else { return }
        await chooseEmail()
    }

    func notNow() {
        guard !isBusy else { return }
        close()
    }

    private var currentAccount: (id: String, session: Int)? {
        auth.me.map { ($0.id, session()) }
    }

    private func isStill(_ asked: (id: String, session: Int)) -> Bool {
        auth.me?.id == asked.id && session() == asked.session
    }

    private func show(_ error: any Error) {
        if error is CancellationError { return }
        self.error = (error as? APIError)?.userMessage ?? error.localizedDescription
    }

    private func close() {
        answered = true
        name = nil
        subjectID = nil
        needsAddress = false
        onClose?()
    }
}

/// The prompt, as sections of the `Form` it is shown in.
struct AlertPromptSections: View {
    static let scrollID = "alert-prompt"

    @Environment(AuthController.self) private var auth
    @Environment(\.openURL) private var openURL
    let model: AlertPromptModel

    var body: some View {
        Section {
            Text("Alerts are on for \(model.name ?? "your artists"). How should we tell you?")
                .font(.headline)
                .fixedSize(horizontal: false, vertical: true)
                .id(Self.scrollID)
                // The other way an address gets confirmed: the link in the
                // mail, which the app handles away from this screen.
                .onChange(of: auth.me?.email) { _, email in
                    if !(email ?? "").isEmpty { Task { await model.addressConfirmed() } }
                }
            if model.permissionDenied {
                Text("Notifications are off for ConcertFinder in iOS Settings.")
                    .fixedSize(horizontal: false, vertical: true)
                Button("Open iOS Settings") {
                    if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                }
            }
            if let error = model.error {
                Text(error).foregroundStyle(.red)
            }
            Button("Notifications") { Task { await model.chooseNotifications() } }
                .disabled(model.isBusy)
            Button("Email") { Task { await model.chooseEmail() } }
                .disabled(model.isBusy)
            Button("Not now") { model.notNow() }
                .disabled(model.isBusy)
        }
        if model.needsAddress {
            Section {
                Text("There's no email address on your account.")
                    .fixedSize(horizontal: false, vertical: true)
            }
            EmailAddressSections(onVerified: { Task { await model.addressConfirmed() } })
        }
    }
}
