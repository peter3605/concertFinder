import Observation
import SwiftUI

@MainActor
@Observable
final class SavedModel {
    private(set) var events: [Event] = []
    private(set) var isLoading = false
    private(set) var error: APIError?
    /// See `EventStore.readAt`.
    private(set) var readAt: Date?

    private let api: APIClient
    /// The widget's file follows this list (CF-B46). Settable so a test can
    /// watch it; `hasSpotify` is set by the container, which knows the account.
    var widget: any WidgetSharing = WidgetShare.shared
    var hasSpotify: () -> Bool = { false }

    init(api: APIClient) {
        self.api = api
    }

    /// Every read takes a number when it is sent. Within one session
    /// generation an answer is applied only if it is newer than the newest
    /// applied. Across sessions the widget's gate decides: a read sends
    /// nothing while it is closed, and its answer, an error included, is
    /// applied only under the generation it was sent under, so an answer that
    /// belongs to an account that signed out changes neither the list nor the
    /// widget's file (CF-B46, CFI-5).
    private var issued = 0
    private var applied = 0
    /// The newest ordinary load; the spinner belongs to it.
    private var latestLoud = 0

    /// Past shows are already floored out server-side, at the start of the
    /// current UTC day — the same rule the feed uses. Nothing to filter here.
    func load() async {
        await read(quiet: false)
    }

    /// A re-read that nobody asked for: the feed saved or unsaved something and
    /// the widget's file has to follow. No spinner and no error on a tab the
    /// person did not open; a failure leaves the list as it was.
    func refreshQuietly() async {
        await read(quiet: true)
    }

    private func read(quiet: Bool) async {
        guard widget.isOpen else { return }
        let generation = widget.generation
        issued += 1
        let seq = issued
        if !quiet {
            latestLoud = seq
            isLoading = events.isEmpty
        }
        let sentAt = Date()
        // The spinner turns off on every way a load ends, if it is the newest.
        defer { if !quiet && seq == latestLoud { isLoading = false } }
        do {
            let answer = try await api.savedConcerts().events
            guard sameSession(generation), seq > applied else { return }
            applied = seq
            events = answer
            readAt = sentAt
            if !quiet { error = nil }
            widget.publish(events: events, spotify: hasSpotify(), generation: generation)
        } catch is CancellationError {
            // A tab switch, or a notification tap that took over, cancels the
            // task this runs in. Nothing failed.
        } catch let apiError as APIError {
            if !quiet && sameSession(generation) && seq > applied { error = apiError }
        } catch {
            if !quiet && sameSession(generation) && seq > applied { self.error = .unknown(error.localizedDescription) }
        }
    }

    private func sameSession(_ generation: Int) -> Bool {
        widget.isOpen && widget.generation == generation
    }

    /// Save and unsave are per act — by dedup_key, not per card — and the
    /// change is applied optimistically, the same contract `FeedModel` offers
    /// so that `EventDetailView` behaves identically whichever list pushed it.
    ///
    /// The tap used to *remove* the act instead of clearing its flag, and
    /// removal cannot drive a detail screen: unsaving from one would delete
    /// the row under the user's finger and, on a single-act show, the event
    /// with it — leaving the screen to fall back to the copy the list pushed,
    /// whose bookmark is still filled. So both surfaces now mean one thing by
    /// the gesture, and a card the unsave empties is dropped by the next
    /// `load()` rather than mid-gesture. The row that lingers until then reads
    /// "Not saved" and can be tapped again, which is also how an accidental
    /// unsave gets undone; removal offered no way back short of finding the
    /// show again in the feed.
    func toggleSave(act: Act) async {
        guard widget.isOpen else { return }
        let generation = widget.generation
        let target = !act.isSaved
        setSaved(target, for: act.dedupKey)
        do {
            if target {
                try await api.save(dedupKey: act.dedupKey)
            } else {
                try await api.unsave(dedupKey: act.dedupKey)
            }
            if sameSession(generation) {
                widget.publish(events: events, spotify: hasSpotify(), generation: generation)
            }
        } catch {
            // After a sign-out the list is another account's, or empty.
            guard sameSession(generation) else { return }
            setSaved(!target, for: act.dedupKey)
            self.error = error as? APIError ?? .unknown(error.localizedDescription)
        }
    }

    /// Subscribing patches the artist across every event here, for the reason
    /// `FeedModel` does it: one artist can appear on several bills, and
    /// leaving the others stale makes the bell look broken.
    func toggleSubscribe(act: Act) async {
        let generation = widget.generation
        let target = !act.isSubscribed
        setSubscribed(target, forArtist: act.artist.id)
        do {
            if target {
                try await api.subscribe(artistID: act.artist.id, displayName: act.artist.name)
            } else {
                try await api.unsubscribe(artistID: act.artist.id)
            }
        } catch {
            guard sameSession(generation) else { return }
            setSubscribed(!target, forArtist: act.artist.id)
            self.error = error as? APIError ?? .unknown(error.localizedDescription)
        }
    }

    private func setSaved(_ saved: Bool, for dedupKey: String) {
        for i in events.indices {
            for j in events[i].acts.indices where events[i].acts[j].dedupKey == dedupKey {
                events[i].acts[j].saved = saved
            }
        }
    }

    func setSubscribed(_ subscribed: Bool, forArtist artistID: String) {
        for i in events.indices {
            for j in events[i].acts.indices where events[i].acts[j].artist.id == artistID {
                events[i].acts[j].subscribed = subscribed
            }
        }
    }

    /// Sign-out. Saves belong to an account, and the next one on this device
    /// must not open the tab onto someone else's.
    func reset() {
        events = []
        readAt = nil
        isLoading = false
        error = nil
    }
}

/// Declared, not just satisfied by coincidence: `EventDetailView` resolves one
/// of these per event and both reads and writes through it, so the two models
/// have to be substitutable rather than merely similar.
extension SavedModel: EventStore {}

struct SavedView: View {
    @Environment(AuthController.self) private var auth
    @Environment(SavedModel.self) private var model

    var body: some View {
        NavigationStack {
            Group {
                if model.isLoading && model.events.isEmpty {
                    ProgressView()
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if model.events.isEmpty {
                    emptyState
                } else {
                    list
                }
            }
            .background(Color.screenBackground)
            .navigationTitle("Saved")
            .refreshable { await model.load() }
            .task { await model.load() }
            .navigationDestination(for: Event.self) { EventDetailView(event: $0) }
        }
    }

    /// A failed load and an account with no saves both produce an empty list.
    /// Telling the second story over the first says the user's saves are gone.
    private var emptyState: some View {
        ContentUnavailableView {
            Label(model.error == nil ? "Nothing saved" : "We couldn't load your saved shows",
                  systemImage: model.error == nil ? "bookmark" : "exclamationmark.triangle")
        } description: {
            if let error = model.error {
                Text(error.userMessage)
            } else {
                Text("Tap the bookmark on any show to keep it here.")
            }
        } actions: {
            // The view does not scroll, so a pull gesture is not available
            // here at all — the retry has to be a button.
            if model.error != nil {
                Button("Try again") { Task { await model.load() } }
            }
        }
    }

    private var list: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: Metrics.cardSpacing) {
                // An unsave that failed rolls the row back; without this the
                // rollback is the only sign anything went wrong.
                if let error = model.error {
                    InfoBanner(kind: .error(error.userMessage))
                }
                ForEach(model.events) { event in
                    NavigationLink(value: event) {
                        SavedCard(event: event) { act in
                            Task { await model.toggleSave(act: act) }
                        }
                    }
                    .buttonStyle(.plain)
                }
                // Spotify-derived data is on screen only for an account with a
                // Spotify identity; a picks-only feed carries none (CF-36/37).
                if auth.hasSpotify {
                    SpotifyAttribution()
                        .frame(maxWidth: .infinity, alignment: .center)
                        .padding(.top, Metrics.loose)
                }
            }
            .padding(Metrics.gutter)
        }
    }
}

private struct SavedCard: View {
    let event: Event
    var onToggleSave: (Act) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Metrics.tight) {
            VStack(alignment: .leading, spacing: 2) {
                Text(event.venue).font(.headline)
                Text(event.location).font(.subheadline).foregroundStyle(.secondary)
                Text(event.date.formatted(date: .abbreviated, time: .shortened))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                SaleLineText(event: event)
                if let label = event.statusLabel {
                    ShowStatusBadge(label: label)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityElement(children: .combine)
            Divider()
            ForEach(event.acts) { act in
                HStack {
                    // One VoiceOver stop, so "Canceled" is never read without
                    // the artist it belongs to.
                    HStack {
                        Text(act.artist.name).font(.subheadline.weight(.medium))
                        if let label = act.statusLabel(in: event) { ShowStatusBadge(label: label) }
                    }
                    .accessibilityElement(children: .combine)
                    Spacer()
                    // Rendered from the act's own flag and labelled exactly as
                    // `ActRow` does it, because the same act is reachable
                    // through both: a hardcoded filled bookmark here would
                    // contradict the detail screen the moment an unsave there
                    // cleared the flag, and would go on telling VoiceOver
                    // "Saved" about a show that is not.
                    Button {
                        onToggleSave(act)
                    } label: {
                        Image(systemName: act.isSaved ? "bookmark.fill" : "bookmark")
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(act.isSaved ? Color.accentColor : Color.secondary)
                    .accessibilityLabel("Save \(act.artist.name)")
                    .accessibilityValue(act.isSaved ? "Saved" : "Not saved")
                    .accessibilityAddTraits(act.isSaved ? [.isButton, .isSelected] : .isButton)
                }
                .contentShape(Rectangle())
            }
        }
        .padding(Metrics.gutter)
        .background(Color.cardBackground)
        .clipShape(RoundedRectangle(cornerRadius: Metrics.cardRadius, style: .continuous))
        .contextMenu { ShowShareLink(event: event) }
    }
}
