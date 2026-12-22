import Foundation

/// A loaded list of events that owns the save and subscribe state of the acts
/// in it.
///
/// `EventDetailView` is reachable from two lists — the feed and the Saved tab
/// — and each is backed by its own model holding its own copy of the events. A
/// detail screen has to read *and* write through the same one, or it reads a
/// collection that nothing it does can change. That is the bug this exists to
/// make unrepresentable: a card opened from Saved read `FeedModel`, fell
/// through to the immutable copy the list had pushed because the feed does not
/// hold that event, and wrote its save into `FeedModel` anyway — so the
/// request went out, the server agreed, and the bookmark never moved.
///
/// One object answering both halves is the whole point. Resolving an owner for
/// the read and picking a model for the write as two separate decisions is the
/// same bug with more steps in front of it.
@MainActor
protocol EventStore: AnyObject {
    var events: [Event] { get }
    /// When the request behind `events` was *sent*, set only when it succeeded;
    /// nil before the first read and after `reset()`. Sent, not answered: a
    /// slow answer describes the world as it was when it was asked. Not touched
    /// by a bookmark or bell tap, which change a flag and read nothing. It lets
    /// a screen holding two lists say which copy of a show is the newer. A
    /// third list must supply it.
    var readAt: Date? { get }
    func toggleSave(act: Act) async
    func toggleSubscribe(act: Act) async
}

extension EventStore {
    /// Events are identified across lists by `eventKey`, never by index — the
    /// two models sort and filter independently.
    func event(withKey key: String) -> Event? {
        events.first { $0.eventKey == key }
    }
}

/// One list's copy of an event, with what the screen needs to weigh it
/// against another list's.
struct ListCopy {
    let event: Event
    /// When the request that produced this list was sent; see `EventStore.readAt`.
    let readAt: Date?
    /// Only the saved list sends `rescheduled_from`.
    let sendsMovedDay: Bool
}

enum EventStores {
    /// `own` with the show-status labels worked out across every loaded list.
    ///
    /// The bookmark must come from one list (see the protocol above): flags,
    /// acts, links and the write stay with `own`, the owner. The label is a
    /// fact about the show and no single list has the whole of it, so it is
    /// settled here, and never by "keep the owner's if it has one":
    ///
    /// - An act's status is the one in the most recently read list that holds
    ///   that act (`readAt`, newest first), and no status there means normal.
    ///   Reading a missing status as "unknown" let an older list put back a
    ///   cancellation the newer one had dropped.
    /// - `rescheduled_from` is sent on the saved list only, so an act takes it
    ///   from there however old that copy is; with no other status the act then
    ///   reads "rescheduled", as `internal/http/saved_concerts.go` does.
    /// - The event's own status is worked out again from the acts of every
    ///   list, by the server's rule (`eventStatus`, internal/concerts/events.go):
    ///   the most alive status wins, and a moved-from day stands only when every
    ///   act has the same one. It is never copied from a list, because a list
    ///   can hold fewer acts than the night has: Saved's copy of a night with
    ///   one canceled act is "canceled", the feed's of the whole night is not.
    ///
    /// With no list holding the event, `own` (the copy the screen was pushed
    /// with) is all there is and is returned as it is.
    static func labelled(_ own: Event, among copies: [ListCopy]) -> Event {
        // Newest first; a list never read sorts last. Stable, so a tie keeps
        // the order given.
        let held = copies.enumerated().sorted { l, r in
            let a = l.element.readAt ?? .distantPast, b = r.element.readAt ?? .distantPast
            return a != b ? a > b : l.offset < r.offset
        }.map(\.element)
        guard !held.isEmpty else { return own }

        var keys = own.acts.map(\.dedupKey)
        for copy in held {
            for act in copy.event.acts where !keys.contains(act.dedupKey) { keys.append(act.dedupKey) }
        }
        var resolved: [String: (status: String?, from: String?)] = [:]
        for key in keys {
            let newest = held.lazy.compactMap { $0.event.acts.first { $0.dedupKey == key } }.first
            var status = newest?.status
            var from = newest?.rescheduledFrom
            if let moved = held.lazy.filter(\.sendsMovedDay)
                .compactMap({ $0.event.acts.first { $0.dedupKey == key } }).first?.rescheduledFrom {
                from = moved
                if ShowStatus(raw: status) == nil { status = "rescheduled" }
            }
            resolved[key] = (status, from)
        }

        var result = own
        for i in result.acts.indices {
            let r = resolved[result.acts[i].dedupKey]
            result.acts[i].status = r?.status
            result.acts[i].rescheduledFrom = r?.from
        }
        let all = keys.compactMap { resolved[$0] }
        var status = all.first?.status
        var from = all.first?.from
        for r in all.dropFirst() {
            if aliveness(r.status) < aliveness(status) { status = r.status }
            if r.from != from { from = nil }
        }
        result.status = ShowStatus(raw: status)?.rawValue
        result.rescheduledFrom = from
        return result
    }

    /// Normal (or a status this build does not know) is most alive.
    private static func aliveness(_ status: String?) -> Int {
        switch ShowStatus(raw: status) {
        case nil: 0
        case .rescheduled: 1
        case .postponed: 2
        case .canceled: 3
        }
    }

    /// Which loaded list owns an event, given the ones a screen can see.
    ///
    /// Split out of the view and left free of view state so the rule can be
    /// tested directly — the screen that applies it holds its stores in
    /// `@Environment` and resolves them inside a private computed property,
    /// neither of which a test can reach.
    ///
    /// Ordered rather than scored: a show can legitimately be in more than one
    /// list, and every list that holds it answers correctly, so the first wins.
    /// `nil` is the honest answer when none of them does — there is no
    /// observable copy to flip, and a caller that quietly substituted one of
    /// the stores anyway would be back to writing where nobody is reading.
    @MainActor
    static func owner(of key: String, among candidates: [any EventStore]) -> (any EventStore)? {
        candidates.first { $0.event(withKey: key) != nil }
    }
}
