import Foundation
import Observation

/// The account's hand-picked artists and genres (CF-30, CF-31): what a feed
/// is built from for an account with no Spotify library, and an addition to
/// one for an account with one.
///
/// One instance for the app, held by AppContainer, because onboarding and
/// Settings edit the same lists and must agree about them -- a pick added in
/// one place and invisible in the other is the kind of disagreement nobody
/// reports, they just add it twice and hit the cap.
@MainActor
@Observable
final class PicksModel {
    private(set) var artists: [ArtistPick] = []
    private(set) var genres: [GenrePick] = []
    /// The server's caps, from the list responses. The defaults are only
    /// there until the first load answers; the server enforces the real ones.
    private(set) var maxArtists = 30
    private(set) var maxGenres = 5
    /// Top-level Ticketmaster music genres. Loaded once per session: the
    /// catalog is the same for everyone and changes rarely.
    private(set) var catalog: [TMGenre] = []
    private(set) var results: [PickSearchResult] = []
    private(set) var isSearching = false
    private(set) var isLoaded = false
    /// A genre ID with a request in flight, so its control can show that and
    /// refuse a second tap.
    private(set) var busyIDs: Set<String> = []
    /// The same for artists: one add, remove or bell per artist at a time.
    private(set) var busyArtistIDs: Set<String> = []
    private(set) var error: APIError?
    /// Why a bell went back. Separate from `error`, which a search or a reload
    /// clears.
    var alertError: String?
    /// Set while onboarding turns every pick's alert on: "all picks" is what
    /// the server holds then, so the artists must not change (CF-B42).
    var artistsLocked = false
    /// A bell changed here, so the feed's and Saved's bells for that artist
    /// can follow without a fetch.
    var onAlertChanged: (@MainActor (_ artistID: String, _ on: Bool) -> Void)?
    /// Raised by `reset()`. A request that answers under an older number was
    /// sent for an account that has since left, and changes nothing.
    private(set) var generation = 0
    /// Bells in flight and what they are becoming, so a reload that answers
    /// first does not put the old state back.
    private var pendingAlerts: [String: Bool] = [:]
    /// Artist changes the server has taken, by attraction ID: the copy as it
    /// then was (nil once removed) and when. A reload that was sent earlier
    /// read the list without them, so it applies them over its answer.
    private var revision = 0
    private var settled: [String: (revision: Int, pick: ArtistPick?)] = [:]

    static let alertLimitMessage = "You've reached the limit on alerts. Turn one off to add another."

    var query = "" {
        didSet {
            guard query != oldValue else { return }
            scheduleSearch()
        }
    }

    private let api: APIClient
    private var searchTask: Task<Void, Never>?

    /// Every search not already in the server's 24h cache spends one of the
    /// caller's daily Ticketmaster calls, so keystrokes are collapsed into
    /// one request the way ArtistsModel's are.
    private static let debounce: Duration = .milliseconds(400)

    init(api: APIClient) {
        self.api = api
    }

    var total: Int { artists.count + genres.count }
    var isChangingArtists: Bool { !busyArtistIDs.isEmpty }
    /// False against a server without pick alerts, and with no artists.
    var supportsAlerts: Bool { artists.contains { $0.alerts != nil } }

    func isPicked(_ result: PickSearchResult) -> Bool {
        artists.contains { $0.attractionId == result.attractionId }
    }

    func isPicked(_ genre: TMGenre) -> Bool {
        genres.contains { $0.genreId == genre.id }
    }

    var artistsFull: Bool { artists.count >= maxArtists }
    var genresFull: Bool { genres.count >= maxGenres }

    func load() async {
        let sent = generation
        let seen = revision
        do {
            async let a = api.artistPicks()
            async let g = api.genrePicks()
            let (artistResponse, genreResponse) = try await (a, g)
            guard sent == generation else { return }
            artists = artistResponse.picks ?? []
            applySettled(since: seen)
            for (id, on) in pendingAlerts { patchAlert(on, attractionID: id) }
            maxArtists = artistResponse.max
            genres = genreResponse.picks ?? []
            maxGenres = genreResponse.max
            isLoaded = true
            error = nil
        } catch is CancellationError {
        } catch let apiError as APIError {
            guard sent == generation else { return }
            error = apiError
        } catch {
            guard sent == generation else { return }
            self.error = .unknown(error.localizedDescription)
        }
        guard sent == generation else { return }
        if catalog.isEmpty {
            await loadCatalog()
        }
    }

    func loadCatalog() async {
        let sent = generation
        do {
            let loaded = try await api.availableGenres()
            guard sent == generation else { return }
            catalog = loaded
        } catch is CancellationError {
        } catch let apiError as APIError {
            guard sent == generation else { return }
            // Not fatal to the screen: artist picks still work without it.
            error = apiError
        } catch {
            guard sent == generation else { return }
            self.error = .unknown(error.localizedDescription)
        }
    }

    // MARK: - Artists

    func add(_ result: PickSearchResult) async {
        guard !artistsLocked, !isPicked(result), !artistsFull,
              !busyArtistIDs.contains(result.attractionId) else { return }
        let sent = generation
        busyArtistIDs.insert(result.attractionId)
        defer { if sent == generation { busyArtistIDs.remove(result.attractionId) } }
        do {
            // The server's copy, not the search row: it names the pick from
            // Ticketmaster, because the name is part of the shared dedup key.
            let pick = try await api.addPick(attractionID: result.attractionId)
            guard sent == generation else { return }
            if !artists.contains(where: { $0.attractionId == pick.attractionId }) {
                artists.append(pick)
            }
            settle(pick.attractionId, pick)
            error = nil
        } catch let apiError as APIError {
            guard sent == generation else { return }
            error = apiError
        } catch {
            guard sent == generation else { return }
            self.error = .unknown(error.localizedDescription)
        }
    }

    func remove(_ pick: ArtistPick) async {
        guard !artistsLocked, !busyArtistIDs.contains(pick.attractionId) else { return }
        let sent = generation
        busyArtistIDs.insert(pick.attractionId)
        defer { if sent == generation { busyArtistIDs.remove(pick.attractionId) } }
        do {
            try await api.removePick(attractionID: pick.attractionId)
            guard sent == generation else { return }
            artists.removeAll { $0.attractionId == pick.attractionId }
            settle(pick.attractionId, nil)
            // The alert went with it. A server without alerts left any bell be.
            if pick.alerts != nil { onAlertChanged?(pick.subscriptionID, false) }
            error = nil
        } catch let apiError as APIError {
            guard sent == generation else { return }
            error = apiError
        } catch {
            guard sent == generation else { return }
            self.error = .unknown(error.localizedDescription)
        }
    }

    // MARK: - Alerts

    /// One artist's bell, optimistic, through the same subscription calls the
    /// feed's bells use. Answers true only when the alert was just turned on,
    /// which is when there may be a "how should we tell you?" to ask.
    func toggleAlert(_ pick: ArtistPick) async -> Bool {
        let id = pick.attractionId
        guard !artistsLocked, !busyArtistIDs.contains(id),
              let current = artists.first(where: { $0.attractionId == id }),
              let wasOn = current.alerts else { return false }
        let on = !wasOn
        let sent = generation
        busyArtistIDs.insert(id)
        pendingAlerts[id] = on
        defer {
            if sent == generation {
                busyArtistIDs.remove(id)
                pendingAlerts[id] = nil
            }
        }
        alertError = nil
        setAlert(on, for: current)
        do {
            if on {
                try await api.subscribe(artistID: current.subscriptionID, displayName: current.name)
            } else {
                try await api.unsubscribe(artistID: current.subscriptionID)
            }
            guard sent == generation else { return false }
            var changed = current
            changed.alerts = on
            settle(id, changed)
            return on
        } catch {
            guard sent == generation else { return false }
            setAlert(wasOn, for: current)
            // 409 from a subscription is the alert limit, not the picks limit.
            alertError = (error as? APIError)?.status == 409
                ? Self.alertLimitMessage
                : "Couldn't turn \(on ? "on" : "off") alerts for \(current.name). Try again."
            return false
        }
    }

    /// The server turned every pick's alert on (onboarding's switch).
    func alertsTurnedOnForAll() {
        for i in artists.indices {
            artists[i].alerts = true
            settle(artists[i].attractionId, artists[i])
        }
    }

    private func settle(_ attractionID: String, _ pick: ArtistPick?) {
        revision += 1
        settled[attractionID] = (revision, pick)
    }

    /// Lays the changes made after revision `seen` over a reload's answer.
    private func applySettled(since seen: Int) {
        let newer = settled.filter { $0.value.revision > seen }
            .sorted { $0.value.revision < $1.value.revision }
        for (id, change) in newer {
            guard let pick = change.pick else {
                artists.removeAll { $0.attractionId == id }
                continue
            }
            if let i = artists.firstIndex(where: { $0.attractionId == id }) {
                artists[i] = pick
            } else {
                artists.append(pick)
            }
        }
    }

    private func setAlert(_ on: Bool, for pick: ArtistPick) {
        patchAlert(on, attractionID: pick.attractionId)
        onAlertChanged?(pick.subscriptionID, on)
    }

    private func patchAlert(_ on: Bool, attractionID: String) {
        for i in artists.indices where artists[i].attractionId == attractionID {
            artists[i].alerts = on
        }
    }

    // MARK: - Genres

    /// Not optimistic, unlike the bell: the server may refuse at the cap or
    /// for a genre that is no longer top-level, and a chip that lit and then
    /// went dark reads as a glitch rather than as an answer.
    func toggle(_ genre: TMGenre) async {
        guard !busyIDs.contains(genre.id) else { return }
        let sent = generation
        busyIDs.insert(genre.id)
        defer { busyIDs.remove(genre.id) }
        do {
            if isPicked(genre) {
                try await api.removeGenre(genreID: genre.id)
                guard sent == generation else { return }
                genres.removeAll { $0.genreId == genre.id }
            } else {
                guard !genresFull else { return }
                let pick = try await api.addGenre(genreID: genre.id)
                guard sent == generation else { return }
                genres.append(pick)
            }
            error = nil
        } catch let apiError as APIError {
            guard sent == generation else { return }
            error = apiError
        } catch {
            guard sent == generation else { return }
            self.error = .unknown(error.localizedDescription)
        }
    }

    // MARK: - Search

    private func scheduleSearch() {
        searchTask?.cancel()
        let term = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard term.count >= 2 else {
            results = []
            isSearching = false
            return
        }
        searchTask = Task { [weak self] in
            try? await Task.sleep(for: Self.debounce)
            guard !Task.isCancelled, let self else { return }
            await self.runSearch(term)
        }
    }

    private func runSearch(_ term: String) async {
        isSearching = true
        do {
            let found = try await api.searchPicks(query: term)
            // A slower answer to an older query must not replace a newer one.
            if query.trimmingCharacters(in: .whitespacesAndNewlines) == term {
                results = found
            }
            error = nil
        } catch is CancellationError {
        } catch let apiError as APIError {
            error = apiError
        } catch {
            self.error = .unknown(error.localizedDescription)
        }
        isSearching = false
    }

    func clearError() { error = nil }

    /// Sign-out: nothing of the previous account's may survive.
    func reset() {
        generation += 1
        searchTask?.cancel()
        searchTask = nil
        query = ""
        artists = []
        genres = []
        results = []
        catalog = []
        busyIDs = []
        busyArtistIDs = []
        pendingAlerts = [:]
        settled = [:]
        artistsLocked = false
        alertError = nil
        isSearching = false
        isLoaded = false
        error = nil
    }
}
