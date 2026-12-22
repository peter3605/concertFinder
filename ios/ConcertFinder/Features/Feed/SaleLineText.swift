import SwiftUI
import UIKit

/// Redraws the on-sale lines when the soonest of them passes, and when the app
/// comes back to the front (CF-B44). One for the whole app: a single one-shot
/// sleep, none when nothing on screen has a sale ahead.
@MainActor
@Observable
final class SaleClock {
    static let shared = SaleClock()

    /// Read by every line; a change redraws it.
    private(set) var tick = 0

    @ObservationIgnored private var watched: [UUID: Date] = [:]
    @ObservationIgnored private(set) var sleeper: Task<Void, Never>?
    @ObservationIgnored private let now: () -> Date
    @ObservationIgnored private var observer: (any NSObjectProtocol)?

    init(center: NotificationCenter = .default, now: @escaping () -> Date = { Date() }) {
        self.now = now
        // A sleep does not count on a suspended app to end on time.
        observer = center.addObserver(forName: UIApplication.didBecomeActiveNotification,
                                      object: nil, queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.refresh() }
        }
    }

    /// The next moment a line on screen expires; nil when none will.
    var nextMoment: Date? { watched.values.min() }

    func watch(_ id: UUID, until moment: Date) {
        watched[id] = moment
        schedule()
    }

    func unwatch(_ id: UUID) {
        watched[id] = nil
        schedule()
    }

    func refresh() {
        let current = now()
        watched = watched.filter { $0.value > current }
        tick += 1
        schedule()
    }

    /// At most a day, so a far-off year is never handed to `Task.sleep`: an
    /// early wake finds nothing due and sleeps again.
    nonisolated static func sleepSeconds(until moment: Date, from now: Date) -> TimeInterval {
        min(max(moment.timeIntervalSince(now), 0), 86_400)
    }

    private func schedule() {
        sleeper?.cancel()
        sleeper = nil
        guard let next = nextMoment else { return }
        let delay = Self.sleepSeconds(until: next, from: now())
        sleeper = Task { [weak self] in
            try? await Task.sleep(for: .seconds(delay))
            guard !Task.isCancelled else { return }
            self?.refresh()
        }
    }
}

/// The on-sale line under a show's date, or nothing.
struct SaleLineText: View {
    let event: Event
    @State private var id = UUID()
    private let clock = SaleClock.shared

    var body: some View {
        let _ = clock.tick
        if let line = SaleLine.next(sales: event.sales, status: event.status, now: Date()) {
            Text(line.text)
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .onAppear { clock.watch(id, until: line.expires) }
                .onChange(of: line.expires) { _, moment in clock.watch(id, until: moment) }
                .onDisappear { clock.unwatch(id) }
        }
    }
}
