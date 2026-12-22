import EventKit
import SafariServices
import SwiftUI
import UIKit

/// One show in full: every act with its own save/subscribe, ticket links, and
/// the two system integrations a concert app is expected to have.
///
/// Built entirely from the Event already in hand — there is no detail
/// endpoint, and adding one would spend a round trip on data the feed
/// response already carried.
struct EventDetailView: View {
    @Environment(AuthController.self) private var auth
    /// The event as the list that pushed this screen had it. Identity and
    /// fallback, never the source of the save/subscribe state — see `event`.
    private let pushed: Event
    @Environment(FeedModel.self) private var feed
    @Environment(SavedModel.self) private var saved
    @State private var safariURL: URL?
    @State private var calendarError: String?

    init(event: Event) {
        self.pushed = event
    }

    /// The list that actually holds this event, and therefore the one both the
    /// bookmark's current value and the tap on it have to go through.
    ///
    /// This screen is pushed from two of them. Reading one model while writing
    /// to the same one is what makes the controls optimistic at all: the model
    /// flips the flag before the request and puts it back if the request
    /// fails, and this screen re-renders off that. Reading a model that does
    /// not hold the event gets neither half — the write lands somewhere the
    /// screen is not looking, so the bookmark sits still through a save that
    /// is succeeding *and* through one that fails.
    ///
    /// Feed first only because a show can legitimately be in both lists and
    /// the feed is the busier screen; either answers correctly when both do.
    private var store: any EventStore {
        // Neither holding it is the one case with no optimism available —
        // there is no observable copy to flip — but the screen still renders
        // from `pushed` and the write still reaches the server.
        EventStores.owner(of: pushed.eventKey, among: [feed, saved]) ?? feed
    }

    /// Read through the store rather than copied into `@State`.
    ///
    /// The copy was optimistic in its own right, and a model rolls a failed
    /// save back in its own copy only — so a save that failed reverted in the
    /// list behind this screen and stayed lit here, which is the one place the
    /// user was looking. Reading through means there is a single answer.
    private var event: Event {
        let own = store.event(withKey: pushed.eventKey) ?? pushed
        // Labels are settled across the lists (`EventStores.labelled`); the
        // bookmark, the acts and the write stay with `own`.
        var copies: [ListCopy] = []
        if let copy = feed.event(withKey: pushed.eventKey) {
            copies.append(ListCopy(event: copy, readAt: feed.readAt, sendsMovedDay: false))
        }
        if let copy = saved.event(withKey: pushed.eventKey) {
            copies.append(ListCopy(event: copy, readAt: saved.readAt, sendsMovedDay: true))
        }
        return EventStores.labelled(own, among: copies)
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Metrics.loose) {
                header
                lineup
                if !event.links.isEmpty { tickets }
                actions
                // Spotify-derived data is on screen only for an account with a
                // Spotify identity; a picks-only feed carries none (CF-36/37).
                if auth.hasSpotify {
                    SpotifyAttribution()
                        .frame(maxWidth: .infinity, alignment: .center)
                }
            }
            .padding(Metrics.gutter)
        }
        .background(Color.screenBackground)
        .navigationTitle(event.acts.first?.artist.name ?? event.venue)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                ShowShareLink(event: event).labelStyle(.iconOnly)
            }
        }
        .sheet(item: $safariURL) { url in
            SafariView(url: url)
                .ignoresSafeArea()
        }
        .alert("Couldn't add to Calendar", isPresented: .constant(calendarError != nil)) {
            Button("OK") { calendarError = nil }
        } message: {
            Text(calendarError ?? "")
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(event.venue).font(.title2.weight(.semibold))
            Text(event.location).font(.subheadline).foregroundStyle(.secondary)
            // Only claim a time when there is one act. On a bill the date is
            // the earliest set time, which is not when any given act plays.
            Text(event.acts.count == 1
                 ? event.date.formatted(date: .complete, time: .shortened)
                 : event.date.formatted(date: .complete, time: .omitted))
                .font(.subheadline)
                .foregroundStyle(.secondary)
            SaleLineText(event: event)
            if let label = event.statusLabel {
                ShowStatusBadge(label: label)
            }
        }
        .accessibilityElement(children: .combine)
    }

    private var lineup: some View {
        VStack(alignment: .leading, spacing: Metrics.tight) {
            Text(event.acts.count == 1 ? "Artist" : "From your library")
                .font(.headline)
            ForEach(event.acts) { act in
                ActRow(
                    act: act,
                    statusLabel: act.statusLabel(in: event),
                    onToggleSave: { Task { await store.toggleSave(act: act) } },
                    onToggleSubscribe: { Task { await store.toggleSubscribe(act: act) } }
                )
                .padding(.vertical, 4)
                if act.id != event.acts.last?.id { Divider() }
            }
        }
        .padding(Metrics.gutter)
        .background(Color.cardBackground)
        .clipShape(RoundedRectangle(cornerRadius: Metrics.cardRadius, style: .continuous))
    }

    private var tickets: some View {
        VStack(alignment: .leading, spacing: Metrics.tight) {
            Text(event.ticketsTitle).font(.headline)
            ForEach(event.links, id: \.url) { link in
                if let url = link.url {
                    Button {
                        // SFSafariViewController, not an external jump: it
                        // keeps the user in the app and does not raise the
                        // in-app-purchase question a native checkout would.
                        safariURL = url
                    } label: {
                        HStack {
                            Text(link.label)
                            Spacer()
                            // A canceled show's link is plain text: nothing to buy.
                            if !event.isCanceled {
                                Image(systemName: "arrow.up.right.square")
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                    .buttonStyle(.plain)
                    .padding(.vertical, 6)
                    if link.url != event.links.last?.url { Divider() }
                }
            }
        }
        .padding(Metrics.gutter)
        .background(Color.cardBackground)
        .clipShape(RoundedRectangle(cornerRadius: Metrics.cardRadius, style: .continuous))
    }

    private var actions: some View {
        VStack(spacing: Metrics.tight) {
            if event.offersCalendar {
                Button {
                    Task { await addToCalendar() }
                } label: {
                    Label("Add to Calendar", systemImage: "calendar.badge.plus")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
            }

            Button {
                openInMaps()
            } label: {
                Label("Directions to \(event.venue)", systemImage: "map")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
        }
    }

    // MARK: - System integrations

    private func addToCalendar() async {
        let store = EKEventStore()
        do {
            guard try await store.requestWriteOnlyAccessToEvents() else {
                calendarError = "ConcertFinder doesn't have permission to add events. You can grant it in Settings."
                return
            }
            let calendarEvent = EKEvent(eventStore: store)
            calendarEvent.title = event.acts.map(\.artist.name).joined(separator: ", ")
            calendarEvent.startDate = event.date
            // Doors-to-late is a guess whatever we pick; 3 hours is the
            // conventional slot and the user can edit it.
            calendarEvent.endDate = event.date.addingTimeInterval(3 * 60 * 60)
            calendarEvent.location = "\(event.venue), \(event.location)"
            calendarEvent.calendar = store.defaultCalendarForNewEvents
            try store.save(calendarEvent, span: .thisEvent)
        } catch {
            calendarError = error.localizedDescription
        }
    }

    private func openInMaps() {
        var components = URLComponents(string: "https://maps.apple.com/")
        var items = [URLQueryItem(name: "q", value: "\(event.venue), \(event.location)")]
        // Most events carry venue coordinates. Passing them drops an exact
        // pin instead of making Maps search a venue name, which is ambiguous
        // for chains ("The Fillmore") and multi-room complexes. The name is
        // still sent as `q` so the pin is labelled rather than anonymous.
        //
        // They are omitempty on the wire, so treat them as optional and fall
        // back to the search — a wrong pin is worse than letting Maps look.
        if let latitude = event.latitude, let longitude = event.longitude,
           latitude != 0 || longitude != 0 {
            items.append(URLQueryItem(name: "ll", value: "\(latitude),\(longitude)"))
        }
        components?.queryItems = items
        if let url = components?.url {
            UIApplication.shared.open(url)
        }
    }
}

/// SFSafariViewController wrapper. Ticket links open here rather than in
/// Safari so the user keeps their place in the app.
struct SafariView: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> SFSafariViewController {
        SFSafariViewController(url: url)
    }

    func updateUIViewController(_ controller: SFSafariViewController, context: Context) {}
}

/// Lets a bare URL drive `.sheet(item:)`.
extension URL: @retroactive Identifiable {
    public var id: String { absoluteString }
}
