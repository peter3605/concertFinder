import SwiftUI

/// What leaves the device when a show is shared (CF-B45, docs/specs/share-page.md).
///
/// The link is the show's `eventKey` under the site's own address, and it
/// carries nothing about who shared it: no query, no user, no token. The title
/// is the promoter's, else "Concert at <venue>". Never an artist: the acts on
/// this person's cards are the ones they follow, in the spelling their profile
/// gave, and a share sheet puts the title into a message (CFI-1, CFI-5).
enum ShowShare {
    /// `<base>/shows/<event_key>`. The base is the one the app already talks
    /// to, so a debug build shares its own server's link. A trailing slash on
    /// the base is dropped; any query or fragment on it is not carried.
    static func url(for event: Event, base: URL) -> URL? {
        guard var parts = URLComponents(url: base, resolvingAgainstBaseURL: false),
              parts.host != nil else { return nil }
        var path = parts.path
        while path.hasSuffix("/") { path.removeLast() }
        parts.path = path
        parts.query = nil
        parts.fragment = nil
        parts.user = nil
        parts.password = nil
        guard let root = parts.url else { return nil }
        return root.appendingPathComponent("shows").appendingPathComponent(event.eventKey)
    }

    static func title(for event: Event) -> String {
        if let name = event.name, !name.isEmpty { return name }
        return "Concert at \(event.venue)"
    }

    /// The button's own accessible name: the card's heading (the artist on a
    /// one-act card, the venue on a bill) and the day. It stays on this
    /// person's screen, so it may name an act; `title` may not.
    static func accessibleName(for event: Event) -> String {
        let heading = event.acts.count == 1 ? event.acts[0].artist.name : event.venue
        let day = event.date.formatted(date: .abbreviated, time: .omitted)
        return "Share \(heading), \(day)"
    }
}

private struct SiteBaseURLKey: EnvironmentKey {
    static let defaultValue: URL? = nil
}

extension EnvironmentValues {
    /// The site's address, set once at the root from the container's base
    /// URL. Nil means there is nothing to share against, and no share control
    /// renders.
    var siteBaseURL: URL? {
        get { self[SiteBaseURLKey.self] }
        set { self[SiteBaseURLKey.self] = newValue }
    }
}

/// A share control for one show. Renders nothing when the site's address is
/// not known.
struct ShowShareLink: View {
    let event: Event
    @Environment(\.siteBaseURL) private var base

    var body: some View {
        if let base, let url = ShowShare.url(for: event, base: base) {
            let title = ShowShare.title(for: event)
            ShareLink(item: url, subject: Text(title), preview: SharePreview(title)) {
                Label("Share", systemImage: "square.and.arrow.up")
            }
            .accessibilityLabel(ShowShare.accessibleName(for: event))
        }
    }
}
