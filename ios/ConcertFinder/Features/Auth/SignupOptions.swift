import Foundation

/// Which sign-in options the login screen shows, and which are usable.
///
/// Pure, so the rules can be tested without rendering. LoginView reads every
/// decision from here rather than spelling any of them inline.
///
/// Two layouts. `.standard` is the one App Review sees (no code, or an
/// ordinary invite): Apple and email lead, and Spotify sits below them,
/// labelled for invited accounts (docs/public-path.md §6.1). `.spotifyFirst`
/// is for someone holding a confirmed Spotify invite while Spotify signups
/// are open. The operator has already added them on Spotify's side, so
/// Spotify is what they came for and is the prominent button. Apple and email
/// stay on screen below it: Sign in with Apple must be offered wherever
/// another third-party sign-in is (guideline 4.8), and a person may still
/// prefer an account without Spotify, which is what spending the invite
/// that way gives them.
struct SignupOptions: Equatable {
    enum Layout: Equatable {
        case standard
        case spotifyFirst
    }

    let layout: Layout
    /// Whether the Continue with Spotify button is on screen.
    let showsSpotify: Bool
    /// The "Spotify sign-up needs a Spotify invite" line, shown in place of
    /// the button on the create tab.
    let showsSpotifyInviteHint: Bool
    /// The line under the divider in `.spotifyFirst`.
    let showsNonSpotifyNote: Bool
    let spotifyEnabled: Bool
    /// Apple and email share one rule: both spend the invite on an account
    /// without Spotify.
    let appleAndEmailEnabled: Bool

    static func resolve(
        onCreateTab: Bool,
        inviteRequired: Bool,
        spotifySignupsOpen: Bool,
        inviteCode: String,
        isSpotifyInvite: Bool,
        isCheckingInvite: Bool
    ) -> SignupOptions {
        let hasCode = !inviteCode.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        let gated = onCreateTab && inviteRequired
        // Nothing can start on the create tab until there is a code. The
        // server decides; this only avoids offering a sure refusal.
        let needsCode = gated && !hasCode
        // While a code is being checked it may turn out to be a Spotify
        // invite, and an Apple or email tap in that window would spend it on
        // an account without Spotify before the screen had said so. A failed
        // check reads as "not a Spotify invite" and ends the wait.
        let checking = gated && hasCode && isCheckingInvite
        let offersSpotifySignup = spotifySignupsOpen && (!inviteRequired || isSpotifyInvite)
        let spotifyFirst = gated && hasCode && !checking && isSpotifyInvite && spotifySignupsOpen
        let showsSpotify = !onCreateTab || offersSpotifySignup
        return SignupOptions(
            layout: spotifyFirst ? .spotifyFirst : .standard,
            showsSpotify: showsSpotify,
            showsSpotifyInviteHint: !showsSpotify && spotifySignupsOpen && inviteRequired,
            showsNonSpotifyNote: spotifyFirst,
            spotifyEnabled: !needsCode,
            appleAndEmailEnabled: !needsCode && !checking
        )
    }
}
