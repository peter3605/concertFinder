import Foundation

/// An invite link, if this URL is one of ours.
///
/// The operator shares `https://<site>/login?invite=CODE`. On the web that
/// page opens on Create an account with the code filled in; once
/// apple-app-site-association claims it, iOS hands the same link here, and
/// the app does the same thing: fill in the code and wait. Nothing starts a
/// sign-in on its own, since a link is not consent and the person still
/// chooses how to sign up.
///
/// Checked the way `EmailLink` is checked, scheme, host and exact path, so a
/// lookalike domain cannot put a code in front of someone. A link carrying an
/// `error` parameter is the web reporting a refused sign-up back to the
/// browser (`/login?error=invite_invalid&invite=...`). That is not a link to
/// act on, and the association file keeps those in Safari too.
enum InviteLink {
    static let path = "/login"

    /// Codes are short (db.NewInviteCode); anything far longer is not one,
    /// and should not be pasted into a text field.
    static let maxLength = 64

    static func code(from url: URL, expectedHost: String?) -> String? {
        guard let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
              components.scheme == "https",
              components.path == path
        else { return nil }
        if let expectedHost, components.host?.lowercased() != expectedHost.lowercased() {
            return nil
        }
        let items = components.queryItems ?? []
        if items.contains(where: { $0.name == "error" }) { return nil }
        guard let raw = items.first(where: { $0.name == "invite" })?.value else { return nil }
        let code = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !code.isEmpty, code.count <= maxLength else { return nil }
        return code
    }
}
