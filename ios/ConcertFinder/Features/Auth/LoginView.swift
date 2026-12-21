import AuthenticationServices
import SwiftUI

/// The signed-out screen: a Sign in tab and a Create an account tab, as on
/// the web (web/src/pages/login.tsx), so a person moving between clients
/// meets the same choices in the same order.
///
/// Apple and email lead because they are open to everyone. Spotify is capped
/// at five accounts for good (docs/public-path.md §7), so it sits below a
/// divider, labelled for invited accounts: an App Store reviewer who taps an
/// unlabelled Spotify button gets a 403 and reads it as a broken feature
/// (§6.1). On the create tab it appears only while site-info says a place is
/// free.
///
/// The exception is a confirmed Spotify invite on the create tab, which puts
/// Spotify first (SignupOptions.Layout.spotifyFirst). An invite link
/// (InviteLink) opens this tab with the code filled in.
struct LoginView: View {
    @Environment(AuthController.self) private var auth

    enum Tab: Hashable {
        case signIn, create
    }

    @State private var tab: Tab = .signIn
    @State private var inviteCode = ""
    /// Whether `inviteCode` is a Spotify invite (CF-B33). Spotify sign-up is
    /// offered only for one, since an ordinary invite says nothing about
    /// Spotify's allowlist. A rendering hint: the server checks the kind.
    @State private var spotifyInvite = false
    /// From a keystroke until the server has said what kind of code it is.
    @State private var checkingInvite = false

    private var options: SignupOptions {
        SignupOptions.resolve(
            onCreateTab: tab == .create,
            inviteRequired: auth.inviteRequired,
            spotifySignupsOpen: auth.spotifySignupsOpen,
            inviteCode: inviteCode,
            isSpotifyInvite: spotifyInvite,
            isCheckingInvite: checkingInvite
        )
    }

    /// Only the create tab sends a code. A returning user never needs one,
    /// and sending a stale value typed on the other tab would be a lie about
    /// what they did.
    private var inviteToSend: String {
        tab == .create && auth.inviteRequired ? inviteCode : ""
    }

    var body: some View {
        ScrollView {
            VStack(spacing: Metrics.loose) {
                header
                    .padding(.top, Metrics.loose)

                if let pending = auth.pendingEmail {
                    EmailCodeStep(pending: pending)
                } else {
                    Picker("Account", selection: $tab) {
                        Text("Sign in").tag(Tab.signIn)
                        Text("Create an account").tag(Tab.create)
                    }
                    .pickerStyle(.segmented)

                    if tab == .create && auth.inviteRequired {
                        inviteField
                    }
                    if InviteRequestModel.isOffered(inviteRequired: auth.inviteRequired, onCreateTab: tab == .create) {
                        InviteRequestForm()
                    }

                    if options.layout == .spotifyFirst {
                        spotifyFirstOptions
                    } else {
                        standardOptions
                    }
                }

                if let error = auth.authError {
                    Text(error.userMessage)
                        .font(.footnote)
                        .foregroundStyle(.red)
                        .multilineTextAlignment(.center)
                        .accessibilityIdentifier("auth-error")
                }
            }
            .padding(Metrics.loose)
            .frame(maxWidth: 520)
            .frame(maxWidth: .infinity)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(Color.screenBackground)
        // Re-asked as the code changes, debounced: .task(id:) cancels the
        // previous check when the next keystroke arrives, so only a code the
        // person has paused on reaches the server's per-IP auth bucket.
        .task(id: inviteCode) {
            spotifyInvite = false
            // Apple and email wait for the answer (SignupOptions): a Spotify
            // invite moves Spotify to the top, and a tap before then would
            // spend the invite on an account without Spotify.
            checkingInvite = !inviteCode.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled else { return }
            let result = await auth.isSpotifyInvite(inviteCode)
            guard !Task.isCancelled else { return }
            spotifyInvite = result
            // Also on a failed check, which answers false: the options come
            // back rather than staying disabled behind a request that ended.
            checkingInvite = false
        }
        // An invite link fills in the code and selects the tab, and that is
        // all: the person still chooses how to sign up. `initial` covers a
        // cold launch, where the link was held before this screen existed.
        .onChange(of: auth.pendingInviteCode, initial: true) { _, code in
            guard code != nil, let code = auth.takePendingInviteCode() else { return }
            tab = .create
            inviteCode = code
        }
    }

    /// The layout App Review sees, unchanged: Apple and email, then Spotify
    /// below a divider when it is on offer.
    @ViewBuilder
    private var standardOptions: some View {
        if auth.appleSignInAvailable {
            AppleButton(invite: inviteToSend)
                .disabled(!options.appleAndEmailEnabled)
                .opacity(options.appleAndEmailEnabled ? 1 : 0.4)
        }

        EmailStartForm(
            invite: inviteToSend,
            submitLabel: tab == .signIn ? "Email me a sign-in link" : "Email me a link to create my account"
        )
        .disabled(!options.appleAndEmailEnabled)

        if options.showsSpotify {
            spotifySection
        } else if options.showsSpotifyInviteHint {
            Text("Spotify sign-up needs a Spotify invite, for the few people the operator has added on Spotify's side. Enter one above to continue with Spotify.")
                .font(.caption)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
    }

    /// A confirmed Spotify invite: Spotify is what this person was invited
    /// for, so it leads. Apple and email stay on screen (guideline 4.8), with
    /// a line saying what choosing them does to the invite.
    @ViewBuilder
    private var spotifyFirstOptions: some View {
        VStack(spacing: Metrics.tight) {
            SpotifyButton(invite: inviteToSend, prominent: true)
                .disabled(!options.spotifyEnabled)
            spotifyCopy
        }

        VStack(spacing: Metrics.tight) {
            orDivider
            Text("You can also sign up with Apple or email, but that uses this invite for an account without Spotify.")
                .font(.caption)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .accessibilityIdentifier("signup-without-spotify-note")
        }

        if auth.appleSignInAvailable {
            AppleButton(invite: inviteToSend)
                .disabled(!options.appleAndEmailEnabled)
                .opacity(options.appleAndEmailEnabled ? 1 : 0.4)
        }

        EmailStartForm(
            invite: inviteToSend,
            submitLabel: "Email me a link to create my account",
            prominent: false
        )
        .disabled(!options.appleAndEmailEnabled)
    }

    private var orDivider: some View {
        HStack {
            VStack { Divider() }
            Text("or").font(.caption).foregroundStyle(.secondary)
            VStack { Divider() }
        }
    }

    private var header: some View {
        VStack(spacing: Metrics.tight) {
            Image(systemName: "music.mic")
                // A relative style rather than a point size, so Dynamic Type
                // scales the icon with the text around it.
                .font(.system(.largeTitle, design: .default))
                .imageScale(.large)
                .foregroundStyle(Color.accentColor)
                .accessibilityHidden(true)
            Text("ConcertFinder")
                .font(.largeTitle.weight(.bold))
            Text("Upcoming shows near you by the artists you care about, in one feed.")
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
    }

    private var inviteField: some View {
        VStack(alignment: .leading, spacing: Metrics.tight) {
            TextField("Invite code", text: $inviteCode)
                .textFieldStyle(.roundedBorder)
                .textInputAutocapitalization(.characters)
                .autocorrectionDisabled()
                .submitLabel(.done)
                .accessibilityLabel("Invite code")
            Text("New accounts need an invite while ConcertFinder is in early access. Already have an account? Use Sign in; accounts never need a code.")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }

    private var spotifySection: some View {
        VStack(spacing: Metrics.tight) {
            orDivider
            SpotifyButton(invite: inviteToSend)
                .disabled(!options.spotifyEnabled)
            spotifyCopy
        }
    }

    /// What is said about Spotify beside its button, in either layout.
    @ViewBuilder
    private var spotifyCopy: some View {
        Text(tab == .signIn
             ? "For accounts that were invited to sign in with Spotify."
             : auth.inviteRequired
                ? "Your invite is a Spotify invite. We only read your library and never post, follow, or change anything."
                : "Only a few Spotify accounts can join, and only ones Spotify lets us add. We only read your library and never post, follow, or change anything.")
            .font(.caption)
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
        // The privacy position and the attribution stay with the button
        // they describe. LaunchUITests pins both: they are what a
        // reviewer reads about Spotify on the first screen.
        Text("We never see your Spotify password, and your listening history is never stored.")
            .font(.caption)
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
        SpotifyAttribution()
    }
}

/// "No code? Ask for an invite", under the invite field. Its errors show
/// here, not in the screen's shared `authError` line. Nothing is remembered:
/// the state is this view's and goes with it.
private struct InviteRequestForm: View {
    @Environment(AuthController.self) private var auth
    @State private var model: InviteRequestModel?

    var body: some View {
        Group {
            if let model {
                content(model)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onAppear {
            if model == nil {
                model = InviteRequestModel { [auth] email in
                    try await auth.requestInvite(email: email)
                }
            }
        }
    }

    @ViewBuilder
    private func content(_ model: InviteRequestModel) -> some View {
        @Bindable var model = model
        switch model.phase {
        case .done:
            VStack(alignment: .leading, spacing: Metrics.tight) {
                Text(InviteRequestModel.doneTitle)
                    .font(.headline)
                Text(InviteRequestModel.doneBody)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            .accessibilityElement(children: .combine)
            .accessibilityIdentifier("invite-request-done")
        case .closed:
            Button("No code? Ask for an invite") { model.open() }
                .font(.subheadline)
                .accessibilityIdentifier("invite-request-open")
        case .editing, .sending, .failed:
            VStack(alignment: .leading, spacing: Metrics.tight) {
                TextField("Email address", text: $model.email)
                    .textFieldStyle(.roundedBorder)
                    .keyboardType(.emailAddress)
                    .textContentType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.send)
                    .onSubmit { Task { await model.send() } }
                    .accessibilityLabel("Email address for the invite request")
                    .accessibilityIdentifier("invite-request-email")
                Text("We'll use your address only to answer this request.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                if let message = model.errorMessage {
                    Text(message)
                        .font(.footnote)
                        .foregroundStyle(.red)
                        .accessibilityIdentifier("invite-request-error")
                }
                Button {
                    Task { await model.send() }
                } label: {
                    if model.isSending {
                        ProgressView().frame(maxWidth: .infinity)
                            .accessibilityLabel("Ask for an invite")
                    } else {
                        Text("Ask for an invite").frame(maxWidth: .infinity)
                    }
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
                .disabled(!model.canSend)
                .accessibilityIdentifier("invite-request-send")
            }
        }
    }
}

/// The system Sign in with Apple button.
///
/// The system control rather than a drawn one, because Apple's Human
/// Interface Guidelines require their own button's look: the logo, one of
/// their titles, black or white chosen to contrast with the background, and
/// no smaller than any other sign-in button on the screen. Black on light and
/// white on dark; the height matches the `.large` bordered buttons below it.
private struct AppleButton: View {
    @Environment(AuthController.self) private var auth
    @Environment(\.colorScheme) private var colorScheme
    let invite: String

    var body: some View {
        SignInWithAppleButton(.continue) { request in
            auth.prepare(request)
        } onCompletion: { result in
            Task { await auth.completeAppleSignIn(result, inviteCode: invite) }
        }
        .signInWithAppleButtonStyle(colorScheme == .dark ? .white : .black)
        .frame(height: 50)
        // The style is fixed at creation, so a scheme change needs a new view.
        .id(colorScheme)
        .accessibilityIdentifier("sign-in-apple")
    }
}

private struct SpotifyButton: View {
    @Environment(AuthController.self) private var auth
    @State private var isSigningIn = false
    let invite: String
    /// The filled style, for the Spotify-first layout where it is the
    /// button this person came for. Bordered everywhere else.
    var prominent = false

    var body: some View {
        Button {
            isSigningIn = true
            Task {
                await auth.signIn(inviteCode: invite)
                isSigningIn = false
            }
        } label: {
            if isSigningIn {
                ProgressView().frame(maxWidth: .infinity)
            } else {
                Text("Continue with Spotify").frame(maxWidth: .infinity)
            }
        }
        .modifier(SignInButtonStyle(prominent: prominent))
        .controlSize(.large)
        .disabled(isSigningIn)
        .accessibilityIdentifier("sign-in-spotify")
    }
}

/// `.borderedProminent` or `.bordered`. A modifier because the two styles are
/// different types, so a ternary cannot choose between them.
private struct SignInButtonStyle: ViewModifier {
    let prominent: Bool

    func body(content: Content) -> some View {
        if prominent {
            content.buttonStyle(.borderedProminent)
        } else {
            content.buttonStyle(.bordered)
        }
    }
}

/// Address entry. The server answers 202 for every well-formed address, so
/// what follows is the same whether or not an account exists.
private struct EmailStartForm: View {
    @Environment(AuthController.self) private var auth
    @State private var email = ""
    @State private var isSending = false
    let invite: String
    let submitLabel: String
    /// Filled unless another button on the screen is the main one.
    var prominent = true

    private var canSend: Bool {
        let trimmed = email.trimmingCharacters(in: .whitespacesAndNewlines)
        return !isSending && trimmed.contains("@") && trimmed.contains(".")
    }

    var body: some View {
        VStack(spacing: Metrics.tight) {
            TextField("Email address", text: $email)
                .textFieldStyle(.roundedBorder)
                .keyboardType(.emailAddress)
                .textContentType(.emailAddress)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.send)
                .onSubmit(send)
                .accessibilityIdentifier("email-address")
            Button(action: send) {
                if isSending {
                    ProgressView().frame(maxWidth: .infinity)
                } else {
                    Text(submitLabel).frame(maxWidth: .infinity)
                }
            }
            .modifier(SignInButtonStyle(prominent: prominent))
            .controlSize(.large)
            .disabled(!canSend)
            .accessibilityIdentifier("email-send")
        }
    }

    private func send() {
        guard canSend else { return }
        isSending = true
        Task {
            await auth.startEmailSignIn(email: email, inviteCode: invite)
            isSending = false
        }
    }
}

/// After the mail is sent: tap the link on this phone, or type the code.
///
/// The code is the path for a mail read on another device, and for a link
/// that opened in Safari instead of here. Both finish with the verifier this
/// install generated, so a forwarded mail cannot sign anyone else in.
private struct EmailCodeStep: View {
    @Environment(AuthController.self) private var auth
    let pending: PendingEmailSignIn
    @State private var code = ""
    @State private var isSubmitting = false
    @State private var isResending = false
    @FocusState private var codeFocused: Bool

    private var digits: String { code.filter(\.isNumber) }

    var body: some View {
        VStack(spacing: Metrics.gutter) {
            VStack(spacing: Metrics.tight) {
                Image(systemName: "envelope.badge")
                    .font(.largeTitle)
                    .foregroundStyle(Color.accentColor)
                    .accessibilityHidden(true)
                Text("Check your email")
                    .font(.title2.weight(.semibold))
                Text("If \(pending.email) can sign in, we've sent it a link and a 6-digit code. Tap the link on this phone, or enter the code here. Both expire in 15 minutes.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }

            TextField("6-digit code", text: $code)
                .textFieldStyle(.roundedBorder)
                .keyboardType(.numberPad)
                .textContentType(.oneTimeCode)
                .font(.title3.monospacedDigit())
                .multilineTextAlignment(.center)
                .focused($codeFocused)
                .accessibilityIdentifier("email-code")
                .onChange(of: code) { _, value in
                    let cleaned = String(value.filter(\.isNumber).prefix(6))
                    if cleaned != value { code = cleaned }
                }

            Button {
                isSubmitting = true
                Task {
                    await auth.submitEmailCode(digits)
                    isSubmitting = false
                }
            } label: {
                if isSubmitting {
                    ProgressView().frame(maxWidth: .infinity)
                } else {
                    Text("Sign in").frame(maxWidth: .infinity)
                }
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(digits.count != 6 || isSubmitting)
            .accessibilityIdentifier("email-code-submit")

            HStack {
                Button("Use a different address") { auth.cancelEmailSignIn() }
                Spacer()
                Button(isResending ? "Sending…" : "Send again") {
                    isResending = true
                    Task {
                        // A resend replaces the pending verifier; the older
                        // mail's code is still the server's to honour or not.
                        await auth.startEmailSignIn(email: pending.email, inviteCode: pending.invite ?? "")
                        isResending = false
                    }
                }
                .disabled(isResending)
            }
            .font(.footnote)
        }
        .onAppear { codeFocused = true }
    }
}
