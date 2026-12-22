import Foundation
import Observation
import SwiftUI
import UIKit

/// Why a manual rescan was turned down.
///
/// The server distinguishes "you just refreshed" (15 minutes, per
/// `ManualRefreshMinInterval`) from "today's upstream allowance is gone"
/// (until the UTC day rolls over), and the remedies are different lengths of
/// wait. Carrying both means the UI can say which.
struct RescanRefusal: Equatable, Sendable {
    let until: Date?
    let reason: String?
}

/// State and behaviour for the concerts feed.
///
/// The polling rules here are the ones plan §5.3 calls out as worth designing
/// rather than discovering.
@MainActor
@Observable
final class FeedModel {
    private(set) var events: [Event] = []
    private(set) var facets: Facets = .empty
    private(set) var location: UserLocation?
    /// Whether the feed is being computed against the deployment's fallback
    /// city rather than one the user chose.
    ///
    /// This comes from `GET /me/location`, **not** from the feed response —
    /// the feed embeds a narrower location struct with no `is_default` field,
    /// so reading it there is false every time and the prompt never appears.
    /// One extra request on load, once.
    private(set) var isUsingFallbackLocation = false
    /// The point the feed is searched around, from `GET /me/location` — the
    /// deployment's fallback until the user names a city.
    ///
    /// Separate from `location` above, which the feed response overwrites
    /// with its own narrower struct. This one exists because the signed-out
    /// "popular shows near you" backdrop needs somewhere to search *before*
    /// the first feed read, which on a genuine first run has not happened.
    private(set) var searchOrigin: UserLocation?
    private(set) var computedAt: Date?
    private(set) var complete = true
    /// When the upstream allowance resets. Written only through
    /// `setRetryAfter`, which arms the timer that retires it — a bare
    /// assignment leaves `canRescan` disabled past its own deadline.
    private(set) var retryAfter: Date?
    private(set) var isRefreshing = false
    private(set) var isLoading = false
    private(set) var error: APIError?
    /// True when what is on screen came from disk rather than the network.
    private(set) var isShowingCachedData = false
    /// See `EventStore.readAt`. For the copy shown from disk it is when this
    /// app wrote that entry, so an old cache never outranks a list read since.
    private(set) var readAt: Date?
    /// A rescan is in flight. Distinct from `isRefreshing`, which is the
    /// server telling us a scan exists — this one is "the user just tapped".
    private(set) var isRescanning = false
    /// Why the last rescan was refused, when it was. A 429 here is an answer,
    /// not a failure, and it was previously stored and never rendered.
    private(set) var rescanRefusal: RescanRefusal?
    /// A notification named an event the feed does not contain. Landing on an
    /// unchanged feed with no explanation reads as a broken notification.
    private(set) var missingDeepLinkEvent = false
    /// The soft prompt for notifications is showing. Raised once ever, at the
    /// moment it is earned — see `offerPushPromptIfEarned`.
    var isShowingPushPrompt = false

    /// The feed's navigation stack, held here rather than in the view so a
    /// push notification can drive it. Views own their own paths only until
    /// something outside the view has to navigate.
    var path = NavigationPath()
    /// Raised by `reset()` and by each `openEvent`; a tap that sees it change
    /// after an await has been replaced and must touch nothing.
    private var openGeneration = 0
    /// The path depth right after the tap in flight pushed its show, while that
    /// tap is still reloading. Lets a second tap take the first one back.
    private var tapOpenedDepth: Int?

    var filters: Filters {
        didSet {
            guard filters != oldValue else { return }
            FilterStore.save(filters)
            guard !isResetting else { return }
            Task { await load() }
        }
    }

    /// Raised when a feed read answers `needs_picks`. A closure for the same
    /// reason LocationModel's is: this model knows nothing about onboarding.
    var onNeedsPicks: (@MainActor () -> Void)?
    /// A save or unsave the server accepted. The container re-reads the Saved
    /// list on it, which is what keeps the widget's file current (CF-B46).
    var onSavesChanged: (@MainActor () -> Void)?
    /// The last response said there is nothing to scan. No scan was queued,
    /// so nothing will ever arrive by polling.
    private(set) var needsPicks = false
    /// The genre part of the feed stops before this venue-local day
    /// ("2006-01-02"); nil when nothing was cut.
    private(set) var genreHorizon: String?

    // MARK: Other cities (CF-B47)

    /// The account's extra cities, empty for an account that may not have any
    /// (every Spotify account) and until `loadCities` has answered. Nothing
    /// city-related is sent while this is empty, so the requests are exactly
    /// the ones builds before cities made.
    private(set) var cities: [City] = []
    /// What the feed shows. Meaningful only while `cities` is not empty.
    private(set) var citySelection: CitySelection = .all
    /// Each city's own state from the last read. Recorded for tests and parity
    /// with the site; the app applies every poll, so nothing is skipped on it.
    private(set) var cityStates: [FeedCity] = []
    /// `ConcertsResponse.stamp` of the last feed applied (tests and parity with
    /// the site; no poll is skipped on it).
    private(set) var lastStamp: String?
    /// Whether the signed-in account has Spotify; cities are for accounts
    /// without, and a Spotify account makes no `/me/cities` request at all.
    /// The default asks nothing: the container sets the real answer.
    var hasSpotify: () -> Bool = { true }
    /// Bumped by `reset()`, so an answer that lands after sign-out is dropped
    /// instead of repopulating a screen for the next account.
    private var sessionGeneration = 0

    /// The selection the requests carry; nil without cities.
    var requestSelection: CitySelection? { cities.isEmpty ? nil : citySelection }
    var showsCityPicker: Bool { !cities.isEmpty }
    /// "Home" has no name of its own in the feed, so the picker names it by
    /// the saved city when there is one.
    var homeLabel: String {
        if let origin = searchOrigin, !origin.usesFallback, let name = origin.displayName, !name.isEmpty {
            return name
        }
        return "Home"
    }

    private let api: APIClient
    private var pollTask: Task<Void, Never>?
    /// Which loop `pollTask` is, so a loop that ends by itself clears only its own.
    private var pollLoopID = 0
    /// Fires once, at `retryAfter`. See `setRetryAfter` for why a guard
    /// built on a bare `Date()` comparison needs one.
    private var throttleTask: Task<Void, Never>?
    private var pollCount = 0
    /// Guards the `filters` didSet during `reset()`. Clearing filters on
    /// sign-out would otherwise fire a fetch against a session that has just
    /// been thrown away.
    private var isResetting = false
    /// The user was asked where they are on first run and chose to go ahead
    /// without answering. Kept in memory only: it is an answer to one
    /// screen's question, not a preference, and the next launch reaching the
    /// same screen should ask again.
    private var didDeclineLocationStep = false

    /// The web client polls every 10s; matching it keeps the two clients'
    /// load profiles the same.
    private static let pollInterval: Duration = .seconds(10)

    /// A hard ceiling on polling — ~10 minutes. The web client bounds its
    /// loop and the app must too, or a scan that never completes turns into
    /// an indefinite timer.
    private static let maxPolls = 60

    init(api: APIClient) {
        self.api = api
        self.filters = FilterStore.load()
    }

    /// Events grouped into month sections, which is how the feed reads.
    var sections: [(key: String, heading: String, events: [Event])] {
        Self.monthSections(for: events)
    }

    /// Split out from `sections` and left free of model state so the ordering
    /// can be tested directly -- `events` is `private(set)`, so a test cannot
    /// stage one otherwise, and this got shipped backwards once.
    ///
    /// Sections are ordered by their earliest event rather than by `monthKey`,
    /// so the feed's order does not depend on the key's text format at all.
    nonisolated static func monthSections(
        for events: [Event]
    ) -> [(key: String, heading: String, events: [Event])] {
        Dictionary(grouping: events, by: { $0.date.monthKey })
            .map { key, items in
                let sorted = items.sorted { $0.date < $1.date }
                return (key: key, heading: sorted.first?.date.monthHeading ?? key, events: sorted)
            }
            .sorted {
                ($0.events.first?.date ?? .distantFuture)
                    < ($1.events.first?.date ?? .distantFuture)
            }
    }

    var isEmpty: Bool { events.isEmpty && !isLoading }

    /// Whether to show the first-run experience instead of the feed.
    ///
    /// Narrow on purpose. It is a genuine cold start — no snapshot has ever
    /// been served for this account — and either a scan is running or the
    /// flow has not yet asked where the user is. It must NOT fire for:
    ///
    /// - an established user whose feed is briefly empty (they have a
    ///   completed first run recorded);
    /// - someone in a quiet week with no upcoming shows (nothing is
    ///   refreshing, so there is nothing to wait for);
    /// - an offline launch (the cached snapshot renders instead).
    ///
    /// Getting this wrong the other way — showing "setting up" to a user who
    /// set up months ago — is worse than showing them an empty feed.
    var isFirstRun: Bool {
        guard !FirstRunTracker.hasCompleted else { return false }
        return isAwaitingLocation || isRefreshing || (isLoading && events.isEmpty)
    }

    /// The first-run flow is waiting on "where are you?" before it reads the
    /// feed at all.
    ///
    /// A feed read is what enqueues the scan now that login no longer
    /// pre-warms one, and a scan is up to five minutes and a chunk of a
    /// 250-call daily allowance. Spending that on the deployment's fallback
    /// city — which the user then replaces, producing a second `location_key`
    /// with no snapshot and a second full scan — means the user waits through
    /// a scan whose entire result is discarded. So on a genuine first run the
    /// question comes first and nothing is read until it is answered.
    ///
    /// Narrow deliberately. An established user who never set a location has
    /// `hasCompleted` and must still get their feed; a `/me/location` request
    /// that failed leaves `isUsingFallbackLocation` false, which loads, which
    /// is the safe direction.
    var isAwaitingLocation: Bool {
        guard !FirstRunTracker.hasCompleted else { return false }
        return isUsingFallbackLocation && !didDeclineLocationStep
    }

    /// "Search near a default city instead." The location step must not be a
    /// dead end for someone who declines location access and does not know
    /// what to type.
    func continueWithoutLocation() async {
        didDeclineLocationStep = true
        await load()
    }

    /// Records that the account has served a real feed at least once, so the
    /// first-run screen never returns.
    private func markFirstRunCompleteIfSettled(_ response: ConcertsResponse) {
        // "Settled" means a scan finished, not that it found anything: a user
        // whose area genuinely has no shows has still completed setup, and
        // showing them the waiting screen forever would be the worse failure.
        // `needs_picks` is not settled: nothing ran, and the account has not
        // been through setup -- marking it here would skip the first-run
        // screen for the scan its first pick starts.
        if !response.refreshing && !response.requiresPicks {
            FirstRunTracker.markCompleted()
        }
    }

    /// Whether this is the moment to ask about notifications.
    ///
    /// Static and pure so the rule can be tested without a scan: push is
    /// opt-in, defaults off, and a permission prompt is a one-shot — iOS
    /// shows the system dialog once and a decline is sticky. So it is asked
    /// exactly when it has been earned, which is when a scan has *finished*
    /// and actually found the user shows. Asking during the wait, or over an
    /// empty feed, is asking someone to be notified about something they have
    /// not yet seen work.
    nonisolated static func shouldOfferPushPrompt(
        scanSettled: Bool,
        hasResults: Bool,
        alreadyOffered: Bool
    ) -> Bool {
        scanSettled && hasResults && !alreadyOffered
    }

    private func offerPushPromptIfEarned(_ response: ConcertsResponse) {
        guard Self.shouldOfferPushPrompt(
            scanSettled: !response.refreshing,
            hasResults: !response.events.isEmpty,
            alreadyOffered: FirstRunTracker.hasOfferedPushPrompt
        ) else { return }
        // Recorded on *showing*, not on accepting. "Once ever" means the app
        // asks once and takes silence for an answer; re-raising it for a user
        // who dismissed it is the nagging the soft prompt exists to avoid.
        FirstRunTracker.markPushPromptOffered()
        isShowingPushPrompt = true
    }

    /// Renders the cached snapshot immediately so a cold launch shows content
    /// rather than a spinner, then goes to the network.
    func start() async {
        await restoreFromDisk()
        // Before `load()`, not after. The feed read is what enqueues the
        // scan, so asking whether the user has a location of their own has to
        // happen while the answer can still stop one — see
        // `isAwaitingLocation`.
        await refreshLocationState()
        // Before the feed, for the same reason: what the request carries
        // depends on it. A failure leaves the plain home-only request.
        await loadCities()
        // The first look was for the plain request; an account with cities
        // has its own entry, filed under its selection.
        if requestSelection != nil { await restoreFromDisk() }
        guard !isAwaitingLocation else { return }
        await load()
    }

    private func restoreFromDisk() async {
        let selection = requestSelection
        guard events.isEmpty, let cached = await SnapshotCache.shared.load(selection: selection) else { return }
        guard events.isEmpty, selection == requestSelection else { return }
        apply(cached)
    }

    // MARK: Other cities

    /// Reads the account's extra cities. Nothing is requested for a Spotify
    /// account. A failed read keeps what is known.
    func loadCities() async {
        guard !hasSpotify() else { return }
        let generation = sessionGeneration
        guard let info = try? await api.cities() else { return }
        guard generation == sessionGeneration else { return }
        applyCities(info.available ? info.list : [])
    }

    /// Fixes the choice after the list changed: a city that is gone, or no
    /// cities at all, goes back to All. What the requests carry can change
    /// with the choice staying put (the first city added, or the last removed
    /// while on All, moves between plain and `cities=all`), so it is the
    /// request's selection that decides whether to drop the old read.
    private func applyCities(_ list: [City]) {
        let before = requestSelection
        cities = list
        if list.isEmpty {
            citySelection = .all
        } else if case .city(let id) = citySelection, !list.contains(where: { $0.id == id }) {
            citySelection = .all
        }
        if requestSelection != before { abandonSelection() }
    }

    /// Moves the picker's choice, by the user or because its city is gone.
    private func changeSelection(to selection: CitySelection) {
        guard selection != citySelection else { return }
        citySelection = selection
        abandonSelection()
    }

    /// What every change of `requestSelection` does, `reset()` aside. It stops
    /// the poll first, so no loop started for the old selection can still be in
    /// `pollTask` when the read for the new one asks to start its own, in
    /// whichever order the two answer.
    private func abandonSelection() {
        stopPolling()
        clearForSelectionChange()
    }

    private func clearForSelectionChange() {
        events = []
        facets = .empty
        cityStates = []
        lastStamp = nil
        genreHorizon = nil
    }

    /// The picker.
    func select(_ selection: CitySelection) async {
        guard !cities.isEmpty, selection != citySelection else { return }
        changeSelection(to: selection)
        await load()
    }

    /// The location screen added or removed a city.
    func citiesDidChange(_ list: [City]) async {
        applyCities(list)
        await load()
    }

    /// The chosen city answered 404: it was removed elsewhere. Back to All,
    /// with the list read again, and no error shown. Only for a specific
    /// city, so All (which cannot 404) never loops here.
    private func cityGone(_ gone: CitySelection) async {
        guard citySelection == gone else { return }
        changeSelection(to: .all)
        let generation = sessionGeneration
        await loadCities()
        // This can run in a task sign-out does not cancel (see `read`).
        guard generation == sessionGeneration else { return }
        await load()
    }

    /// Asks the location endpoint whether the user has actually chosen one.
    /// Failure is silent: not knowing means not prompting, which is the safe
    /// direction — a spurious "set your location" banner over a location the
    /// user did set would be worse than no banner.
    func refreshLocationState() async {
        guard let current = try? await api.location() else { return }
        isUsingFallbackLocation = current.usesFallback
        searchOrigin = current
    }

    func load() async {
        await read()
    }

    /// `load`, saying whether the answer was applied: false for a failure, a
    /// cancellation and an answer dropped because it was stale.
    @discardableResult
    private func read() async -> Bool {
        var answered = false
        isLoading = events.isEmpty
        let sentAt = Date()
        let selection = requestSelection
        let generation = sessionGeneration
        do {
            let response = try await api.concerts(filters: filters, selection: selection)
            // Another city was chosen, or the session ended, while this was in
            // flight: it answers a question nobody is asking now.
            guard generation == sessionGeneration, selection == requestSelection else { return false }
            apply(response)
            answered = true
            readAt = sentAt
            await SnapshotCache.shared.store(response, selection: selection)
            markFirstRunCompleteIfSettled(response)
            offerPushPromptIfEarned(response)
            error = nil
            isShowingCachedData = false
            handlePollingState(refreshing: response.refreshing)
        } catch is CancellationError {
            // Switching tabs cancels the task this runs in. That is not a
            // failure to load anything: setting `error` here put "we couldn't
            // load your concerts" over a feed the user had simply navigated
            // away from, and stopped the poll that was tracking a live scan.
        } catch APIError.server(let status, _) where status == 404 && selection?.isSpecificCity == true {
            // In a task of its own, as the poll does: on pull-to-refresh,
            // emptying the list removes the view being pulled, and if that
            // cancels the caller these reads must still be made.
            if let selection { await Task { await self.cityGone(selection) }.value }
        } catch where generation != sessionGeneration || selection != requestSelection {
            // Another city was chosen, or the session ended: this failure
            // belongs to a question nobody is asking, and must not stop the
            // poll or set the error of the one that is.
        } catch let apiError as APIError {
            // A transient failure over cached content is a banner, not an
            // error screen: replacing already-loaded data with an error is
            // strictly worse than showing it with a note.
            if apiError.isTransient, !events.isEmpty {
                isShowingCachedData = true
            }
            error = apiError
            stopPolling()
        } catch {
            self.error = .unknown(error.localizedDescription)
            stopPolling()
        }
        isLoading = false
        return answered
    }

    /// Whether asking for a rescan can currently do anything.
    ///
    /// `retryAfter` outranks everything: it is the server's own statement that
    /// today's upstream allowance is spent, and a scan started before it lifts
    /// comes back capped by construction. It is retired by a timer rather
    /// than by this comparison noticing the clock — see `setRetryAfter`.
    var canRescan: Bool {
        guard !isRescanning, !isRefreshing else { return false }
        if let retryAfter = retryAfter, retryAfter > Date() { return false }
        return true
    }

    /// The explicit "search again" action.
    ///
    /// This is a real scan: it spends the user's daily Ticketmaster allowance
    /// and the server throttles it to one every 15 minutes. Pull-to-refresh
    /// deliberately does *not* come here — re-reading the snapshot is free,
    /// and it is what a pull actually means.
    func requestRescan() async {
        guard !isRescanning else { return }
        let selection = requestSelection
        isRescanning = true
        rescanRefusal = nil
        defer { isRescanning = false }
        do {
            try await api.refreshConcerts(selection: selection)
            error = nil
            await load()
        } catch APIError.server(let status, _) where status == 404 && selection?.isSpecificCity == true {
            if let selection { await cityGone(selection) }
        } catch APIError.throttled(let until, let reason) {
            // Expected, not exceptional. Kept out of `error` so the feed does
            // not present a refusal to spend quota as a failure to load.
            setRetryAfter(until ?? retryAfter)
            rescanRefusal = RescanRefusal(until: until, reason: reason)
        } catch is CancellationError {
            // Same reasoning as `load()`: a cancelled task is navigation, not
            // an error to report.
        } catch let apiError as APIError {
            error = apiError
        } catch {
            self.error = .unknown(error.localizedDescription)
        }
    }

    func dismissRescanRefusal() { rescanRefusal = nil }

    // MARK: - Throttle expiry

    /// The only way `retryAfter` is written, because every write has to arm
    /// the timer that retires it.
    ///
    /// `canRescan` compares `retryAfter` against `Date()`, and a clock
    /// reaching an instant is not a change Observation can see: the
    /// comparison happens inside a computed property, so the view is redrawn
    /// when some *other* observed value changes and not when the wait is
    /// actually over. The button sat disabled past its own deadline until a
    /// tab switch, a pull-to-refresh or a relaunch happened to redraw it —
    /// the user waited out the window and was told to keep waiting.
    ///
    /// An instant already in the past is stored as `nil` rather than kept:
    /// it guards nothing, and holding one puts "Daily limit reached" over a
    /// feed whose limit has already reset.
    private func setRetryAfter(_ value: Date?) {
        let effective = value.flatMap { $0 > Date() ? $0 : nil }
        guard effective != retryAfter else { return }
        retryAfter = effective
        armThrottleExpiry()
    }

    /// Schedules the single moment `retryAfter` stops meaning anything.
    private func armThrottleExpiry() {
        throttleTask?.cancel()
        throttleTask = nil
        guard let retryAfter else { return }
        let remaining = retryAfter.timeIntervalSinceNow
        guard remaining > 0 else { return expireThrottleIfElapsed() }
        throttleTask = Task { [weak self] in
            try? await Task.sleep(for: .seconds(remaining))
            guard let self, !Task.isCancelled else { return }
            self.expireThrottleIfElapsed()
        }
    }

    /// Re-reads the clock before unlocking anything.
    ///
    /// `Task.sleep` promises to wait *at least* the duration, not to wake at
    /// a given instant, and this guard must never fail open: a rescan asked
    /// for before the window lifts is capped by construction, so it spends a
    /// request to learn nothing and comes back as another 429. Waking early
    /// costs one more sleep; unlocking early costs the user their answer.
    private func expireThrottleIfElapsed() {
        guard let retryAfter else { return }
        guard retryAfter <= Date() else { return armThrottleExpiry() }
        throttleTask?.cancel()
        throttleTask = nil
        self.retryAfter = nil
        // The refusal banner names the same instant ("you can search again
        // after 14:32"), so leaving it up would contradict the button above
        // it. A refusal carrying no instant is the 15-minute interval with no
        // stated end, and stays for the user to dismiss.
        if let until = rescanRefusal?.until, until <= Date() {
            rescanRefusal = nil
        }
    }

    // MARK: - Deep links

    /// Resolves the event key a notification carried and pushes its card.
    ///
    /// The payload names a key and nothing else — APNs caps at 4KB — so it has
    /// to be matched against the feed. A key missing from the loaded feed is
    /// not yet proof of anything: the notification exists precisely because a
    /// show was announced since the last fetch, so the absence is fetched
    /// against once before it is believed.
    ///
    /// A show the feed holds opens at once and is then reloaded, because a
    /// status notice is about a change since the feed was loaded and the key
    /// does not change with it; the screen reads through the lists and
    /// updates. A failed reload leaves the loaded copy. A show the feed does
    /// not hold is looked for after the reload, then in All, then in Saved,
    /// before the banner is believed.
    ///
    /// An account with extra cities (CF-B47) is alerted about shows in any of
    /// them. So the cities are read first if they are not known yet (a tap that
    /// launches the app gets here before `start()` has them), and a show absent
    /// from Home or from one city moves the picker to All. Only after a reload
    /// that answered: offline, that would empty the screen for nothing.
    func openEvent(withKey key: String, saved: SavedModel? = nil) async {
        // A newer tap, or a sign-out, ends this one. The counter rather than
        // `Task.isCancelled` alone because `reset()` can run before SwiftUI
        // cancels the task, and a cancelled task still carries on past its
        // awaits unless it looks.
        openGeneration += 1
        let generation = openGeneration
        func superseded() -> Bool { generation != openGeneration || Task.isCancelled }

        // The previous tap's show is still opening under this one: take it
        // back, so two taps in a row leave only the second.
        if let depth = tapOpenedDepth, path.count == depth { path.removeLast() }
        tapOpenedDepth = nil
        missingDeepLinkEvent = false
        defer { if generation == openGeneration { tapOpenedDepth = nil } }

        // A show the feed holds opens at once; the screen reads through the
        // lists, so the reload below updates it in place instead of the tap
        // waiting on the network with nothing on screen.
        let heldAtOnce = push(eventWithKey: key)
        if heldAtOnce { tapOpenedDepth = path.count }
        // Without the cities the read below asks about home only. Nothing is
        // sent for a Spotify account.
        if cities.isEmpty {
            await loadCities()
            if superseded() { return }
        }
        let asked = requestSelection
        var answered = await read()
        if superseded() { return }
        func holdsKey() -> Bool { events.contains { $0.eventKey == key } }
        // `start()` runs beside this. If the selection moved while the read was
        // out, its answer was dropped or cleared, so the absence means nothing.
        if !holdsKey(), requestSelection != asked {
            answered = await read()
            if superseded() { return }
        }
        if heldAtOnce {
            // The reload dropped it from the feed: Saved may still hold it,
            // and the screen falls back to whichever list does. No banner,
            // the show is already open.
            if !holdsKey(), let saved {
                await saved.load()
            }
            return
        }
        if push(eventWithKey: key) { return }
        // It may be another city's show, which only All is sure to hold.
        if answered, let selection = requestSelection, selection != .all {
            changeSelection(to: .all)
            await load()
            if superseded() { return }
            if push(eventWithKey: key) { return }
        }
        if let saved {
            await saved.load()
            if superseded() { return }
            if let event = saved.event(withKey: key) {
                path.append(event)
                return
            }
        }
        // Filters are the other reason a key can be absent, and clearing
        // someone's filters to reveal a card would be a surprising thing to do
        // to their screen. Say so instead.
        missingDeepLinkEvent = true
    }

    func dismissMissingDeepLink() { missingDeepLinkEvent = false }

    private func push(eventWithKey key: String) -> Bool {
        guard let event = events.first(where: { $0.eventKey == key }) else { return false }
        path.append(event)
        return true
    }

    // MARK: - Sign-out

    /// Drops everything belonging to the signed-out account.
    ///
    /// Every field, not the obvious ones: a surviving `computedAt` puts
    /// "updated 3h ago" over the next account's cold feed, and a surviving
    /// poll task keeps fetching against a token that no longer exists.
    func reset() {
        stopPolling()
        sessionGeneration += 1
        cities = []
        citySelection = .all
        cityStates = []
        lastStamp = nil
        // Ends any tap still being opened; see `openEvent`. Before SwiftUI
        // has cancelled its task, which it may do after this runs.
        openGeneration += 1
        tapOpenedDepth = nil
        readAt = nil
        // Unconditionally, not via `setRetryAfter(nil)`: that returns early
        // when the value is already nil, which leaves this depending on the
        // invariant that no timer outlives its instant rather than saying so.
        throttleTask?.cancel()
        throttleTask = nil
        pollCount = 0
        path = NavigationPath()
        events = []
        facets = .empty
        location = nil
        isUsingFallbackLocation = false
        searchOrigin = nil
        computedAt = nil
        complete = true
        setRetryAfter(nil)
        isRefreshing = false
        isLoading = false
        isRescanning = false
        rescanRefusal = nil
        missingDeepLinkEvent = false
        isShowingPushPrompt = false
        didDeclineLocationStep = false
        needsPicks = false
        genreHorizon = nil
        error = nil
        isShowingCachedData = false
        isResetting = true
        filters = .empty
        isResetting = false
        FilterStore.clear()
    }

    private func apply(_ response: ConcertsResponse) {
        events = response.events
        facets = response.facets
        location = response.location
        computedAt = response.computedAt
        complete = response.complete
        setRetryAfter(response.retryAfter)
        isRefreshing = response.refreshing
        genreHorizon = response.genreHorizon
        cityStates = response.cities ?? []
        lastStamp = response.stamp
        let needed = response.requiresPicks
        needsPicks = needed
        if needed { onNeedsPicks?() }
    }

    private func apply(_ entry: SnapshotCache.Entry) {
        // A snapshot on disk is proof the account has been through setup, so
        // an offline cold launch shows the cached feed rather than "setting
        // up" over content we already have.
        FirstRunTracker.markCompleted()
        events = entry.events
        facets = entry.facets
        location = entry.location
        computedAt = entry.computedAt
        complete = entry.complete
        readAt = min(entry.cachedAt, Date())
        isShowingCachedData = true
    }

    // MARK: - Polling

    private func handlePollingState(refreshing: Bool) {
        if refreshing {
            startPollingIfNeeded()
        } else {
            stopPolling()
        }
    }

    private func startPollingIfNeeded() {
        guard pollTask == nil else { return }
        pollCount = 0
        pollLoopID += 1
        let id = pollLoopID
        pollTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: Self.pollInterval)
                guard let self, !Task.isCancelled else { return }
                let shouldContinue = await self.pollOnce()
                if !shouldContinue {
                    // Whatever made the loop end (a stale answer, a failure),
                    // a finished loop must not stay in `pollTask`: that makes
                    // every later start a no-op and the feed is never polled again.
                    self.pollLoopEnded(id)
                    return
                }
            }
        }
    }

    private func pollLoopEnded(_ id: Int) {
        if pollLoopID == id { pollTask = nil }
    }

    /// One poll. Returns whether to keep going.
    func pollOnce() async -> Bool {
        pollCount += 1
        guard pollCount <= Self.maxPolls else {
            stopPolling()
            return false
        }
        let sentAt = Date()
        let selection = requestSelection
        let generation = sessionGeneration
        do {
            let response = try await api.concerts(filters: filters, selection: selection)
            guard generation == sessionGeneration, selection == requestSelection else { return false }
            apply(response)
            readAt = sentAt
            await SnapshotCache.shared.store(response, selection: selection)
            markFirstRunCompleteIfSettled(response)
            offerPushPromptIfEarned(response)
            if !response.refreshing {
                stopPolling()
                return false
            }
            return true
        } catch {
            // Stopped, or answering for a choice that has moved: end quietly.
            // This must not touch `pollTask`, which may be the next loop's.
            guard !Task.isCancelled, generation == sessionGeneration, selection == requestSelection else { return false }
            if case APIError.server(404, _) = error, let selection, selection.isSpecificCity {
                // Removed elsewhere. A separate task: this one is the poll, and
                // stopping it cancels whatever it awaits next.
                stopPolling()
                Task { await self.cityGone(selection) }
                return false
            }
            // A transient error must not kill the loop or replace loaded
            // data with an error screen — the scan is probably still running.
            if let apiError = error as? APIError, apiError.isTransient {
                return true
            }
            stopPolling()
            return false
        }
    }

    private func stopPolling() {
        pollTask?.cancel()
        pollTask = nil
        isRefreshing = false
    }

    /// A 10-second timer that survives backgrounding is a battery complaint
    /// and an App Review question. The scene calls these on transition.
    func suspendPolling() {
        pollTask?.cancel()
        pollTask = nil
    }

    func resumePollingIfNeeded() {
        guard isRefreshing else { return }
        startPollingIfNeeded()
    }

    // MARK: - Per-act mutations

    /// Save and unsave are per act, and the change is applied optimistically
    /// so the bookmark responds immediately. On failure the state is put back
    /// — a control that silently lies about what it did is worse than a slow
    /// one.
    func toggleSave(act: Act) async {
        let target = !act.isSaved
        setSaved(target, for: act.dedupKey)
        do {
            if target {
                try await api.save(dedupKey: act.dedupKey)
            } else {
                try await api.unsave(dedupKey: act.dedupKey)
            }
            onSavesChanged?()
        } catch {
            setSaved(!target, for: act.dedupKey)
            self.error = error as? APIError ?? .unknown(error.localizedDescription)
        }
    }

    /// Subscribing patches the artist across *every* event in the list: one
    /// artist can appear on several bills, and leaving the others stale makes
    /// the bell look broken.
    func toggleSubscribe(act: Act) async {
        let target = !act.isSubscribed
        setSubscribed(target, forArtist: act.artist.id)
        do {
            if target {
                try await api.subscribe(artistID: act.artist.id, displayName: act.artist.name)
            } else {
                try await api.unsubscribe(artistID: act.artist.id)
            }
        } catch {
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

    func clearError() { error = nil }
}

/// See `SavedModel`'s conformance: `EventDetailView` is pushed from both lists
/// and has to read and write through whichever one holds the event.
extension FeedModel: EventStore {}
