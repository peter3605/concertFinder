import Foundation

// When a show's tickets next go on sale, as one line on its card (CF-B44,
// docs/specs/on-sale.md, "Site and app: the next one"). The site's twin is
// web/src/lib/on-sale.ts; keep the rules and the words the same.

/// `Event.sales`. Times stay the strings the server sent and are read by
/// `SaleLine`. Decoding never throws: a malformed value costs the line, never
/// the feed (or the copy of it on disk).
struct Sales: Codable, Hashable, Sendable {
    var publicStart: String?
    var presales: [Presale]?
    var timezone: String?

    struct Presale: Codable, Hashable, Sendable {
        var name: String?
        var start: String?
        var end: String?

        init(name: String? = nil, start: String? = nil, end: String? = nil) {
            self.name = name
            self.start = start
            self.end = end
        }

        init(from decoder: Decoder) {
            let c = try? decoder.container(keyedBy: CodingKeys.self)
            name = try? c?.decodeIfPresent(String.self, forKey: .name)
            start = try? c?.decodeIfPresent(String.self, forKey: .start)
            end = try? c?.decodeIfPresent(String.self, forKey: .end)
        }
    }

    init(publicStart: String? = nil, presales: [Presale]? = nil, timezone: String? = nil) {
        self.publicStart = publicStart
        self.presales = presales
        self.timezone = timezone
    }

    init(from decoder: Decoder) {
        let c = try? decoder.container(keyedBy: CodingKeys.self)
        publicStart = try? c?.decodeIfPresent(String.self, forKey: .publicStart)
        // Optional elements, so one `null` does not lose the others.
        presales = (try? c?.decodeIfPresent([Presale?].self, forKey: .presales))?.compactMap { $0 }
        timezone = try? c?.decodeIfPresent(String.self, forKey: .timezone)
    }
}

struct SaleLine: Equatable, Sendable {
    /// The moment the line stops being true.
    let expires: Date
    let text: String

    /// The earliest start later than `now` among the public sale and the
    /// presales, the public one on a tie; nil when there is nothing to say.
    /// `status` is passed apart from `sales` because the detail screen settles
    /// it across the lists (`EventStores.labelled`).
    static func next(sales: Sales?, status: String?, now: Date) -> SaleLine? {
        switch ShowStatus(raw: status) {
        case .canceled, .postponed: return nil
        case .rescheduled, nil: break
        }
        guard let sales else { return nil }

        var best: (at: Date, label: String)?
        func offer(_ start: String?, _ label: String) {
            // Strictly earlier, so the public sale, offered first, keeps a tie.
            guard let at = parse(start), at > now, best.map({ at < $0.at }) ?? true else { return }
            best = (at, label)
        }
        offer(sales.publicStart, "On sale ")
        for presale in sales.presales ?? [] {
            let name = presale.name?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            offer(presale.start, "\(name.isEmpty ? "Presale" : name): ")
        }
        guard let best else { return nil }
        return SaleLine(expires: best.at, text: best.label + format(best.at, timezone: sales.timezone, now: now))
    }

    private static func parse(_ raw: String?) -> Date? {
        guard let raw else { return nil }
        let f = ISO8601DateFormatter()
        if let date = f.date(from: raw) { return date }
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.date(from: raw)
    }

    /// "Fri, Jan 9, 10:00 AM EST", in the venue's zone and never the phone's;
    /// the year is added when it is not this year there. A fixed locale, so
    /// the phone's language and 24-hour setting change nothing.
    private static func format(_ at: Date, timezone: String?, now: Date) -> String {
        let venue = timezone.flatMap { $0.isEmpty ? nil : TimeZone(identifier: $0) }
        let zone = venue ?? TimeZone(identifier: "UTC")!
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone

        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.calendar = calendar
        f.timeZone = zone
        let sameYear = calendar.component(.year, from: at) == calendar.component(.year, from: now)
        f.dateFormat = sameYear ? "EEE, MMM d, h:mm a" : "EEE, MMM d, yyyy, h:mm a"
        let day = f.string(from: at)

        // Foundation calls UTC "GMT"; the site says "UTC".
        if venue == nil || ["UTC", "Etc/UTC"].contains(timezone) { return "\(day) UTC" }
        f.dateFormat = "zzz"
        return "\(day) \(f.string(from: at))"
    }
}
