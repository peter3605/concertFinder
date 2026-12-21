import Foundation
import WidgetKit

/// Keeps the widget's file in step with what the account has saved
/// (CF-B46, docs/specs/widget.md). The app is the only writer.
@MainActor
protocol WidgetSharing: AnyObject {
    /// Rebuilds the file from a Saved list the server has just answered, or
    /// that a save or unsave has just changed.
    /// Dropped unless `generation` is the current one and the gate is open.
    func publish(events: [Event], spotify: Bool, generation: Int)
    /// Deletes the file, closes the gate and bumps `generation`, synchronously.
    /// Called first on every path that ends a session.
    func clear()
    /// The session gate (docs/specs/widget.md, "Spotify"): closed until a
    /// sign-in or a restored session opens it. Saved reads and saves send
    /// nothing while it is closed, and apply their answers only under the
    /// generation they were sent under.
    var isOpen: Bool { get }
    var generation: Int { get }
    func open()
}

@MainActor
final class WidgetShare: WidgetSharing {
    static let shared = WidgetShare()

    private let store: SharedShowsStore
    private let reload: @MainActor () -> Void
    private let now: () -> Date
    private let calendar: Calendar
    private(set) var isOpen = false
    private(set) var generation = 0

    init(store: SharedShowsStore = .appGroup(),
         reload: @escaping @MainActor () -> Void = { WidgetCenter.shared.reloadAllTimelines() },
         now: @escaping () -> Date = Date.init,
         calendar: Calendar = .current) {
        self.store = store
        self.reload = reload
        self.now = now
        self.calendar = calendar
    }

    func open() { isOpen = true }

    func publish(events: [Event], spotify: Bool, generation: Int) {
        guard isOpen, generation == self.generation else { return }
        let at = now()
        store.write(Self.build(events: events, spotify: spotify, now: at, calendar: calendar))
        reload()
    }

    func clear() {
        isOpen = false
        generation += 1
        store.delete()
        reload()
    }

    /// Up to eight saved events, soonest first, whose venue day is today or
    /// later, without the canceled ones. Nothing is copied from an event but
    /// what the file names: no act ID, no dedup key, no reason, no genre.
    static func build(events: [Event], spotify: Bool, now: Date, calendar: Calendar) -> SharedShows {
        let today = VenueDay.today(now: now, calendar: calendar)
        var rows: [(day: VenueDay.Parts, show: SharedShow)] = []
        for event in events {
            guard event.acts.contains(where: \.isSaved), event.showStatus != .canceled else { continue }
            let dayText = event.localDate ?? VenueDay.utcDay(of: event.date)
            guard let day = VenueDay.parse(dayText), day >= today else { continue }
            let status = event.showStatus.flatMap { $0 == .postponed || $0 == .rescheduled ? $0.rawValue : nil }
            rows.append((day, SharedShow(
                eventKey: event.eventKey,
                title: event.acts.map(\.artist.name).joined(separator: ", "),
                venue: event.venue, city: event.city,
                date: event.date, localDate: dayText, status: status)))
        }
        rows.sort { l, r in l.day != r.day ? l.day < r.day : l.show.date < r.show.date }
        return SharedShows(writtenAt: now, spotify: spotify,
                           shows: rows.prefix(SharedShows.maxShows).map(\.show))
    }
}
