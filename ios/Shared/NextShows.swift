import Foundation
import os

// What the app shares with its widget (CF-B46, docs/specs/widget.md).
//
// This file is compiled into BOTH the app and the widget extension, so it
// imports nothing but Foundation and knows nothing of `Event`, the session or
// WidgetKit. The app builds the file from its own models (Core/Widget); the
// widget only reads it. Everything a test needs to reach, the choice of show,
// the day count and the layout rules, is here for that reason.

/// One saved show as the widget sees it. Names the venue's day as a string
/// ("2006-01-02") and never derives it from the instant: the same rule as
/// `dedup_key`, because a phone far west of a venue disagrees with it about
/// which day an evening show is on.
struct SharedShow: Codable, Equatable, Sendable {
    let eventKey: String
    /// The act names as the Saved card shows them.
    let title: String
    let venue: String
    let city: String
    /// The earliest act's start instant. Display and ordering only.
    let date: Date
    /// The venue's calendar day.
    let localDate: String
    /// Only a status the widget words: "postponed" or "rescheduled".
    let status: String?

    enum CodingKeys: String, CodingKey {
        case eventKey = "event_key", title, venue, city, date, localDate = "local_date", status
    }
}

/// The whole file. Deliberately has no session, no token, no artist ID and no
/// reason line (CFI-1, CFI-6): saved shows only.
struct SharedShows: Codable, Equatable, Sendable {
    static let currentVersion = 1
    static let maxShows = 8

    let version: Int
    let writtenAt: Date
    let spotify: Bool
    let shows: [SharedShow]

    init(writtenAt: Date, spotify: Bool, shows: [SharedShow]) {
        self.version = Self.currentVersion
        self.writtenAt = writtenAt
        self.spotify = spotify
        self.shows = shows
    }

    enum CodingKeys: String, CodingKey {
        case version, writtenAt = "written_at", spotify, shows
    }

    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.dateEncodingStrategy = .iso8601
        e.outputFormatting = [.sortedKeys]
        return e
    }()

    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .iso8601
        return d
    }()
}

// MARK: - Container

/// The file in the App Group container.
///
/// With no container (the group is not granted, as on an unsigned build)
/// every call is a no-op, logged once, and the app works as before.
struct SharedShowsStore: Sendable {
    static let groupID = "group.com.concertfinder.ph"
    static let filename = "next-shows.json"

    /// Nil when there is no container.
    let directory: URL?

    init(directory: URL?) { self.directory = directory }

    static func appGroup() -> SharedShowsStore {
        SharedShowsStore(directory: FileManager.default.containerURL(
            forSecurityApplicationGroupIdentifier: groupID))
    }

    var fileURL: URL? { directory?.appendingPathComponent(Self.filename) }

    private static let loggedMissing = OSAllocatedUnfairLock(initialState: false)

    private func noteMissingContainer() {
        let first = Self.loggedMissing.withLock { done -> Bool in
            defer { done = true }
            return !done
        }
        if first {
            Logger(subsystem: "com.concertfinder.ph", category: "widget")
                .info("No App Group container; the widget file is not shared.")
        }
    }

    func read() -> SharedShows? {
        guard let url = fileURL else { return nil }
        guard let data = try? Data(contentsOf: url),
              let file = try? SharedShows.decoder.decode(SharedShows.self, from: data),
              file.version == SharedShows.currentVersion else { return nil }
        return file
    }

    /// Atomic, so a widget reading while the app writes sees a whole file.
    @discardableResult
    func write(_ file: SharedShows) -> Bool {
        guard let url = fileURL else { noteMissingContainer(); return false }
        guard let data = try? SharedShows.encoder.encode(file) else { return false }
        return (try? data.write(to: url, options: .atomic)) != nil
    }

    @discardableResult
    func delete() -> Bool {
        guard let url = fileURL else { noteMissingContainer(); return false }
        do {
            try FileManager.default.removeItem(at: url)
            return true
        } catch let error as NSError where error.domain == NSCocoaErrorDomain && error.code == NSFileNoSuchFileError {
            return true
        } catch {
            return false
        }
    }
}

// MARK: - Venue days

/// Calendar arithmetic on a venue's day. A venue day is a date with no zone,
/// so every comparison here is done on year, month and day, never on an
/// instant: a daylight-saving change cannot move it and neither can the
/// phone's zone.
enum VenueDay {
    struct Parts: Equatable, Comparable, Sendable {
        let year: Int, month: Int, day: Int
        static func < (l: Parts, r: Parts) -> Bool {
            (l.year, l.month, l.day) < (r.year, r.month, r.day)
        }
    }

    static func parse(_ text: String) -> Parts? {
        let bits = text.split(separator: "-", omittingEmptySubsequences: false).compactMap { Int($0) }
        guard bits.count == 3, text.count == 10,
              (1...12).contains(bits[1]), (1...31).contains(bits[2]) else { return nil }
        return Parts(year: bits[0], month: bits[1], day: bits[2])
    }

    static func format(_ parts: Parts) -> String {
        String(format: "%04d-%02d-%02d", parts.year, parts.month, parts.day)
    }

    /// Today as the device's calendar reads it.
    static func today(now: Date, calendar: Calendar) -> Parts {
        let c = calendar.dateComponents([.year, .month, .day], from: now)
        return Parts(year: c.year ?? 1970, month: c.month ?? 1, day: c.day ?? 1)
    }

    /// The day an instant falls on in UTC: the fallback for a show with no
    /// `local_date`, as the server's own fallback is the instant's wall clock.
    static func utcDay(of date: Date) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        return format(today(now: date, calendar: calendar))
    }

    private static let utc: Calendar = {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        return c
    }()

    private static func noon(_ p: Parts) -> Date? {
        utc.date(from: DateComponents(year: p.year, month: p.month, day: p.day, hour: 12))
    }

    /// Whole calendar days from `from` to `to`. Counted in UTC noons, which
    /// never meet a daylight-saving gap.
    static func days(from: Parts, to: Parts) -> Int? {
        guard let a = noon(from), let b = noon(to) else { return nil }
        return utc.dateComponents([.day], from: a, to: b).day
    }

    /// "Sat, Mar 4": the venue's day, formatted in one zone so it does not
    /// depend on where the phone is.
    static func label(_ parts: Parts, locale: Locale = .current) -> String? {
        guard let date = noon(parts) else { return nil }
        let f = DateFormatter()
        f.locale = locale
        f.timeZone = utc.timeZone
        f.setLocalizedDateFormatFromTemplate("EEEMMMd")
        return f.string(from: date)
    }
}

// MARK: - Choosing

struct NextShowChoice: Equatable, Sendable {
    let show: SharedShow
    /// Calendar days from today to the venue's day; never negative.
    let days: Int

    var isPostponed: Bool { show.status?.lowercased() == "postponed" }

    /// "Today", "Tomorrow", "In 3 days", or "Postponed".
    var countText: String {
        if isPostponed { return "Postponed" }
        switch days {
        case 0: return "Today"
        case 1: return "Tomorrow"
        default: return "In \(days) days"
        }
    }
}

enum NextShow {
    /// The first show whose venue day is not before today in the device's
    /// calendar. Canceled ones are skipped here as well as by the writer: the
    /// file is read by a process that cannot ask the app to rewrite it.
    static func choose(from file: SharedShows, now: Date, calendar: Calendar) -> NextShowChoice? {
        let today = VenueDay.today(now: now, calendar: calendar)
        for show in file.shows {
            let status = show.status?.lowercased()
            if status == "canceled" || status == "cancelled" { continue }
            guard let day = VenueDay.parse(show.localDate),
                  let days = VenueDay.days(from: today, to: day), days >= 0 else { continue }
            return NextShowChoice(show: show, days: days)
        }
        return nil
    }

    /// Now and each of the next seven local midnights, so the count and the
    /// choice move on without the app running.
    static let timelineEntries = 8

    static func entryDates(now: Date, calendar: Calendar) -> [Date] {
        var dates = [now]
        var cursor = now
        while dates.count < timelineEntries {
            guard let next = calendar.nextDate(after: cursor, matching: DateComponents(hour: 0, minute: 0, second: 0),
                                               matchingPolicy: .nextTime) else { break }
            dates.append(next)
            cursor = next
        }
        return dates
    }
}

// MARK: - What each family shows

enum WidgetFamilyKind: Sendable { case small, medium, accessoryRectangular }

enum WidgetContent: Equatable, Sendable {
    case signedOut
    case empty
    case show(ShowDisplay)

    static let signedOutText = "Sign in to ConcertFinder to see your next saved show"
    static let emptyText = "No saved shows coming up"

    static func make(file: SharedShows?, family: WidgetFamilyKind, now: Date, calendar: Calendar,
                     fullColor: Bool = true, locale: Locale = .current) -> WidgetContent {
        guard let file else { return .signedOut }
        guard let choice = NextShow.choose(from: file, now: now, calendar: calendar) else { return .empty }
        return .show(ShowDisplay.make(choice, family: family, spotify: file.spotify, fullColor: fullColor, locale: locale))
    }
}

/// The words on a widget and whether the Spotify mark goes with them.
///
/// Artist names for a Spotify account come from Spotify, so wherever they are
/// shown the full "Powered by" logo has to be shown at its 70pt minimum
/// (CLAUDE.md, attribution). Small and Lock Screen widgets have no room for
/// it, so for those accounts they carry the venue as the heading and no artist
/// name at all. An account without Spotify sees names everywhere.
struct ShowDisplay: Equatable, Sendable {
    let heading: String
    /// The line under the heading: the venue, or the city when the venue is
    /// already the heading.
    let subheading: String
    let dayText: String
    let countText: String
    let showsAttribution: Bool
    let eventKey: String

    /// `fullColor` is false when the system tints or accents the widget: it then
    /// recolours every image, and the Spotify logo may not be recoloured, so a
    /// Spotify account gets the venue layout in every family.
    static func showsArtistNames(family: WidgetFamilyKind, spotify: Bool, fullColor: Bool = true) -> Bool {
        !spotify || (family == .medium && fullColor)
    }

    static func showsAttribution(family: WidgetFamilyKind, spotify: Bool, fullColor: Bool = true) -> Bool {
        spotify && family == .medium && fullColor
    }

    static func make(_ choice: NextShowChoice, family: WidgetFamilyKind, spotify: Bool,
                     fullColor: Bool = true, locale: Locale = .current) -> ShowDisplay {
        let show = choice.show
        let names = showsArtistNames(family: family, spotify: spotify, fullColor: fullColor)
        let day = VenueDay.parse(show.localDate).flatMap { VenueDay.label($0, locale: locale) } ?? show.localDate
        return ShowDisplay(
            heading: names ? show.title : show.venue,
            subheading: names ? show.venue : show.city,
            dayText: day,
            countText: choice.countText,
            showsAttribution: showsAttribution(family: family, spotify: spotify, fullColor: fullColor),
            eventKey: show.eventKey)
    }
}

// MARK: - Tap

/// The widget's tap URL. It carries the `event_key` the app's push and
/// universal-link paths already read, and nothing else.
enum WidgetLink {
    static let scheme = "concertfinder"

    static func url(eventKey: String) -> URL? {
        var parts = URLComponents()
        parts.scheme = scheme
        parts.host = "show"
        parts.queryItems = [URLQueryItem(name: "event_key", value: eventKey)]
        return parts.url
    }

    static func eventKey(from url: URL) -> String? {
        guard url.scheme == scheme, url.host() == "show",
              let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
              let key = parts.queryItems?.first(where: { $0.name == "event_key" })?.value,
              !key.isEmpty else { return nil }
        return key
    }
}
