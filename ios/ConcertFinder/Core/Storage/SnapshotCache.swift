import Foundation

/// Disk cache for the last successful feed response.
///
/// This is nearly free and it converts a cold launch from a spinner into
/// content: the response *is* a snapshot the server already computed, so
/// rendering it immediately and showing its `computedAt` as "updated 3h ago"
/// is honest rather than stale (plan §5.5).
///
/// Stored in Caches, not Documents: it is reconstructible from the server, so
/// it should not be backed up to iCloud or count against the user's storage
/// in a way they cannot clear.
actor SnapshotCache {
    static let shared = SnapshotCache()

    private let filename: String

    /// Tests name their own file so they do not share the app's.
    init(filename: String = "feed-snapshot.json") {
        self.filename = filename
    }

    private var directory: URL? {
        FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first
    }

    private var fileURL: URL? {
        directory?.appendingPathComponent(filename)
    }

    /// What was cached, plus when the app stored it.
    struct Entry: Codable, Sendable {
        let events: [Event]
        let facets: Facets
        let location: UserLocation
        let computedAt: Date?
        let complete: Bool
        /// When this app wrote the entry, as distinct from when the server
        /// computed the snapshot. The UI shows the server's time; this one
        /// exists to age the cache out.
        let cachedAt: Date
        /// Which city selection this feed answered (CF-B47): `CitySelection.cacheKey`,
        /// or nil for the plain home-only request. A restored feed is shown only
        /// to the same selection, so it never carries one city's shows into
        /// another's view. Nil for entries written before cities existed.
        var selection: String? = nil
    }

    /// Entries older than this are ignored. A week-old feed is mostly past
    /// shows, which the server floors out anyway — showing it would be worse
    /// than showing the empty state.
    private static let maxAge: TimeInterval = 7 * 24 * 60 * 60

    private static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.dateEncodingStrategy = .iso8601
        return e
    }()

    private static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .iso8601
        return d
    }()

    func store(_ response: ConcertsResponse, selection: CitySelection? = nil) {
        guard let fileURL else { return }
        let entry = Entry(
            events: response.events,
            facets: response.facets,
            location: response.location,
            computedAt: response.computedAt,
            complete: response.complete,
            cachedAt: Date(),
            selection: selection?.cacheKey
        )
        guard let data = try? Self.encoder.encode(entry) else { return }
        // Atomic so a crash mid-write leaves the previous entry rather than a
        // truncated file the decoder would reject on next launch.
        try? data.write(to: fileURL, options: .atomic)
    }

    func load(selection: CitySelection? = nil) -> Entry? {
        guard let fileURL,
              let data = try? Data(contentsOf: fileURL),
              let entry = try? Self.decoder.decode(Entry.self, from: data)
        else {
            return nil
        }
        // One file, one selection: a different one's entry is not this view's.
        // Left on disk rather than cleared, since its own selection may be next.
        guard entry.selection == selection?.cacheKey else { return nil }
        guard Date().timeIntervalSince(entry.cachedAt) < Self.maxAge else {
            clear()
            return nil
        }
        return entry
    }

    func clear() {
        guard let fileURL else { return }
        try? FileManager.default.removeItem(at: fileURL)
    }
}

/// The signed-in user, cached so a launch with no network can still render a
/// signed-in shell instead of bouncing to the login screen.
enum CachedProfile {
    private static var fileURL: URL? {
        FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)
            .first?.appendingPathComponent("profile.json")
    }

    static func save(_ me: Me) async throws {
        guard let fileURL else { return }
        try JSONEncoder().encode(me).write(to: fileURL, options: .atomic)
    }

    static func load() async throws -> Me? {
        guard let fileURL, let data = try? Data(contentsOf: fileURL) else { return nil }
        return try? JSONDecoder().decode(Me.self, from: data)
    }

    static func clear() async throws {
        guard let fileURL else { return }
        try? FileManager.default.removeItem(at: fileURL)
    }
}

/// Filter state, persisted locally. The server holds none of it, so this is
/// the only thing that makes the feed come back the way the user left it.
enum FilterStore {
    private static let key = "cf.filters"

    static func load() -> Filters {
        guard let data = UserDefaults.standard.data(forKey: key),
              let filters = try? JSONDecoder().decode(Filters.self, from: data)
        else {
            return .empty
        }
        return filters
    }

    static func save(_ filters: Filters) {
        guard let data = try? JSONEncoder().encode(filters) else { return }
        UserDefaults.standard.set(data, forKey: key)
    }

    /// Sign-out. Filters are a view onto one account's facets — a venue and a
    /// genre the next account may have no shows in — so leaving the blob
    /// behind hands them an empty feed they did not filter.
    static func clear() {
        UserDefaults.standard.removeObject(forKey: key)
    }
}

/// Whether this account has ever been through a completed first scan.
///
/// Persisted in UserDefaults rather than inferred from the cache, because the
/// two answer different questions: the cache can be evicted by the system at
/// any time, and losing it must not put an established user back into the
/// "setting up" screen. Cleared on sign-out along with everything else, so a
/// different account on the same device gets its own first run.
enum FirstRunTracker {
    private static let key = "cf.firstRunCompleted"
    private static let pushPromptKey = "cf.pushPromptOffered"

    static var hasCompleted: Bool {
        UserDefaults.standard.bool(forKey: key)
    }

    static func markCompleted() {
        guard !hasCompleted else { return }
        UserDefaults.standard.set(true, forKey: key)
    }

    /// Whether the soft prompt for notifications has been raised.
    ///
    /// The system authorization dialog is a one-shot — a decline is sticky
    /// and cannot be asked again from inside the app — so the soft prompt in
    /// front of it is shown once and never repeated, whatever the answer was.
    /// Settings remains the way in for anyone who changes their mind.
    static var hasOfferedPushPrompt: Bool {
        UserDefaults.standard.bool(forKey: pushPromptKey)
    }

    static func markPushPromptOffered() {
        guard !hasOfferedPushPrompt else { return }
        UserDefaults.standard.set(true, forKey: pushPromptKey)
    }

    /// Sign-out. Both keys, because both are per account rather than per
    /// device: a different person signing in on this phone gets their own
    /// first run and their own one chance to be asked about notifications.
    static func reset() {
        UserDefaults.standard.removeObject(forKey: key)
        UserDefaults.standard.removeObject(forKey: pushPromptKey)
    }
}

/// One-off explanatory hints the user can dismiss for good.
///
/// Persisted rather than held in view state: a hint that comes back on the
/// next launch was not dismissed, it was postponed, and the user has no way
/// to tell the difference except by dismissing it again.
enum HintStore {
    enum Hint: String, CaseIterable {
        /// Introduces the bookmark and the bell together. The two controls
        /// are individually legible and nothing said what the *pair* was for
        /// — subscribe is the retention action and it reads as a duplicate
        /// save until someone says otherwise.
        case saveVersusSubscribe = "cf.hint.saveVersusSubscribe"
    }

    static func isDismissed(_ hint: Hint) -> Bool {
        UserDefaults.standard.bool(forKey: hint.rawValue)
    }

    static func dismiss(_ hint: Hint) {
        UserDefaults.standard.set(true, forKey: hint.rawValue)
    }

    /// Sign-out, with the rest of the per-account state.
    static func reset() {
        for hint in Hint.allCases {
            UserDefaults.standard.removeObject(forKey: hint.rawValue)
        }
    }
}
