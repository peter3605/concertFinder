import CoreLocation
import Observation
import SwiftUI

/// One-shot CoreLocation wrapper.
///
/// "When in use" and a single fix, never continuous updates: the app needs to
/// know roughly where the user is once, and a background location capability
/// would be both unjustifiable at App Review and a battery cost for nothing.
@MainActor
@Observable
final class LocationProvider: NSObject, CLLocationManagerDelegate {
    enum Status: Equatable {
        case idle
        case requesting
        case denied
        case failed(String)
    }

    private(set) var status: Status = .idle

    private let manager = CLLocationManager()
    private var continuation: CheckedContinuation<CLLocationCoordinate2D, Error>?

    override init() {
        super.init()
        manager.delegate = self
        // City-level is all the server does anything with — it rounds saved
        // coordinates so a jittery GPS fix is one location rather than many.
        // Asking for best accuracy would spend battery to be discarded.
        manager.desiredAccuracy = kCLLocationAccuracyKilometer
    }

    func requestOnce() async throws -> CLLocationCoordinate2D {
        if manager.authorizationStatus == .denied || manager.authorizationStatus == .restricted {
            status = .denied
            throw APIError.unknown("Location access is off for ConcertFinder. You can turn it on in Settings, or type a city instead.")
        }
        status = .requesting
        return try await withCheckedThrowingContinuation { continuation in
            self.continuation = continuation
            if manager.authorizationStatus == .notDetermined {
                manager.requestWhenInUseAuthorization()
            } else {
                manager.requestLocation()
            }
        }
    }

    /// CLLocationManager is not Sendable, so the delegate parameter cannot
    /// cross into the main actor. The authorization status is a plain enum
    /// and can — everything past this point uses the instance's own manager.
    nonisolated func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        let authorization = manager.authorizationStatus
        MainActor.assumeIsolated {
            switch authorization {
            case .authorizedWhenInUse, .authorizedAlways:
                self.manager.requestLocation()
            case .denied, .restricted:
                status = .denied
                resume(throwing: APIError.unknown("Location access was declined. You can type a city instead."))
            case .notDetermined:
                break // Still waiting on the prompt.
            @unknown default:
                break
            }
        }
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        // The coordinate is a plain value; [CLLocation] is not Sendable, so
        // it is unwrapped before the hop rather than captured.
        let coordinate = locations.last?.coordinate
        MainActor.assumeIsolated {
            guard let coordinate else { return }
            status = .idle
            continuation?.resume(returning: coordinate)
            continuation = nil
        }
    }

    nonisolated func locationManager(_ manager: CLLocationManager, didFailWithError error: Error) {
        let description = error.localizedDescription
        MainActor.assumeIsolated {
            status = .failed(description)
            resume(throwing: APIError.unknown(description))
        }
    }

    private func resume(throwing error: Error) {
        continuation?.resume(throwing: error)
        continuation = nil
    }
}

@MainActor
@Observable
final class LocationModel {
    private(set) var location: UserLocation?
    private(set) var isSaving = false
    private(set) var error: APIError?

    var cityQuery = ""
    var radius: Double = 50

    /// Fired after the saved location actually changes.
    ///
    /// The feed reads `is_default` once, inside `start()`, which does not
    /// re-run when this pushed screen is popped — so the user did exactly what
    /// the "set your location" banner asked and came back to the same
    /// wrong-city results under the same banner. A closure rather than a
    /// reference to FeedModel, so this screen keeps knowing nothing about it.
    var onLocationChanged: (@MainActor () -> Void)?

    // MARK: Other cities (CF-B47)

    /// `GET /me/cities`, nil until read and always nil for a Spotify account,
    /// which makes no such request. The section shows only while `available`.
    private(set) var cityInfo: CitiesResponse?
    private(set) var isChangingCities = false
    /// Why the last add or remove did not happen, in words.
    private(set) var cityError: String?
    /// The Other cities add field; `cityQuery` is the home one.
    var newCityQuery = ""
    var cityRadius = 25

    /// Whether the signed-in account has Spotify. The default asks nothing;
    /// the container sets the real answer.
    var hasSpotify: () -> Bool = { true }
    /// The list after an add or a remove, so the feed can fix its choice and
    /// read again. A closure for the same reason `onLocationChanged` is.
    var onCitiesChanged: (@MainActor ([City]) -> Void)?
    /// Bumped by `reset()`; see `FeedModel.sessionGeneration`.
    private var sessionGeneration = 0

    nonisolated static let minCityRadius = 1
    nonisolated static let maxCityRadius = 500

    var showsCities: Bool { cityInfo?.available == true }
    var cities: [City] { cityInfo?.list ?? [] }
    var canAddCity: Bool { showsCities && cities.count < (cityInfo?.max ?? 2) }

    private let api: APIClient
    let provider = LocationProvider()

    init(api: APIClient) {
        self.api = api
    }

    func load() async {
        do {
            let current = try await api.location()
            location = current
            radius = Double(current.radiusMiles)
            // Do not prefill the field with a fallback city — it would read
            // as the user's own saved location.
            if !current.usesFallback, let name = current.displayName {
                cityQuery = name
            }
            error = nil
        } catch let apiError as APIError {
            error = apiError
        } catch {
            self.error = .unknown(error.localizedDescription)
        }
    }

    /// Two decimal places is roughly a kilometre, which is the resolution the
    /// feature actually uses.
    ///
    /// Not cosmetic and not redundant with `desiredAccuracy`: that limits
    /// what CoreLocation *spends* to get a fix, not what it hands back, and
    /// on a device with a recent GPS fix it hands back metres. The privacy
    /// manifest declares coarse location, so sending a precise coordinate
    /// would be collecting something the app says it does not. The server
    /// rounds too — this stops it being sent at all.
    /// `nonisolated` because `@MainActor` on the class covers its static
    /// members too, and this is a pure function the tests call directly.
    nonisolated static func coarse(_ value: Double) -> Double {
        (value * 100).rounded() / 100
    }

    func useCurrentLocation() async {
        isSaving = true
        defer { isSaving = false }
        do {
            let coordinate = try await provider.requestOnce()
            location = try await api.setLocation(
                latitude: Self.coarse(coordinate.latitude),
                longitude: Self.coarse(coordinate.longitude),
                radiusMiles: Int(radius)
            )
            cityQuery = location?.displayName ?? cityQuery
            error = nil
            onLocationChanged?()
        } catch let apiError as APIError {
            error = apiError
        } catch {
            self.error = .unknown(error.localizedDescription)
        }
    }

    /// The server geocodes the string — the app does not, so there is one
    /// geocoder, one rate limit, and one User-Agent honouring Nominatim's
    /// policy.
    func saveCity() async {
        let term = cityQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !term.isEmpty else { return }
        isSaving = true
        defer { isSaving = false }
        do {
            location = try await api.setLocation(query: term, radiusMiles: Int(radius))
            error = nil
            onLocationChanged?()
        } catch let apiError as APIError {
            error = apiError
        } catch {
            self.error = .unknown(error.localizedDescription)
        }
    }

    func saveRadius() async {
        guard let current = location else { return }
        isSaving = true
        defer { isSaving = false }
        // Assigned only on success. `location = try?` wiped the saved location
        // to nil whenever the write failed, which the view reads as "you
        // haven't set a location".
        guard let updated = try? await api.setLocation(
            latitude: current.latitude,
            longitude: current.longitude,
            radiusMiles: Int(radius)
        ) else { return }
        location = updated
        // The radius is applied upstream at fetch time, so a wider one is a
        // different result set, not a different filter over the same one.
        onLocationChanged?()
    }

    func loadCities() async {
        guard !hasSpotify() else { return }
        let generation = sessionGeneration
        guard let info = try? await api.cities() else { return }
        guard generation == sessionGeneration else { return }
        cityInfo = info
    }

    nonisolated static func clampRadius(_ value: Int) -> Int {
        min(maxCityRadius, max(minCityRadius, value))
    }

    func addCity() async {
        let term = newCityQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !isChangingCities, let info = cityInfo else { return }
        guard !term.isEmpty else {
            cityError = "Type a city to add."
            return
        }
        isChangingCities = true
        cityError = nil
        let generation = sessionGeneration
        defer { isChangingCities = false }
        let miles = Self.clampRadius(cityRadius)
        cityRadius = miles
        do {
            let city = try await api.addCity(query: term, radius: miles)
            guard generation == sessionGeneration else { return }
            newCityQuery = ""
            let list = info.list + [city]
            cityInfo = CitiesResponse(available: info.available, max: info.max, cities: list)
            onCitiesChanged?(list)
        } catch let apiError as APIError {
            guard generation == sessionGeneration else { return }
            cityError = Self.cityMessage(for: apiError)
        } catch {
            guard generation == sessionGeneration else { return }
            cityError = APIError.unknown(error.localizedDescription).userMessage
        }
    }

    func removeCity(id: String) async {
        guard !isChangingCities, let info = cityInfo else { return }
        isChangingCities = true
        cityError = nil
        let generation = sessionGeneration
        defer { isChangingCities = false }
        do {
            try await api.deleteCity(id: id)
        } catch let apiError as APIError {
            // Already gone is what was asked for.
            guard apiError.status == 404 else {
                if generation == sessionGeneration { cityError = Self.cityMessage(for: apiError) }
                return
            }
        } catch {
            if generation == sessionGeneration { cityError = APIError.unknown(error.localizedDescription).userMessage }
            return
        }
        guard generation == sessionGeneration else { return }
        let list = info.list.filter { $0.id != id }
        cityInfo = CitiesResponse(available: info.available, max: info.max, cities: list)
        onCitiesChanged?(list)
    }

    /// The words for each way adding or removing a city is refused, the same
    /// as the site's (web/src/components/other-cities.tsx).
    nonisolated static func cityMessage(for error: APIError, now: Date = Date()) -> String {
        switch error {
        case .throttled(let until, _):
            guard let until, until > now else {
                return "You've used a lot of different locations today. Try again tomorrow."
            }
            return "You've used a lot of different locations today. You can add another city after \(retryTime(until, now: now))."
        case .server(let status, let message):
            switch (status, message) {
            case (409, "too_many_cities"):
                return "You already have two other cities. Remove one to add another."
            case (403, "cities_not_available"):
                return "Other cities are not available for this account."
            case (404, _):
                return "We couldn't find that place. Try “City, State”."
            case (502, _):
                return "Looking up that city failed. Try again in a moment."
            case (413, _):
                return "That was too large to send."
            case (500..., _):
                return "Something went wrong on our end. Try again in a moment."
            default:
                return "That didn't work. Check what you entered and try again."
            }
        default:
            return error.userMessage
        }
    }

    /// "8:00 PM" for today, "Tuesday 8:00 PM" otherwise (the site's `formatRetry`).
    nonisolated static func retryTime(_ date: Date, now: Date, calendar: Calendar = .current,
                                      locale: Locale = .current) -> String {
        let time = DateFormatter()
        time.calendar = calendar
        time.locale = locale
        time.timeStyle = .short
        time.dateStyle = .none
        let clock = time.string(from: date)
        if calendar.isDate(date, inSameDayAs: now) { return clock }
        let day = DateFormatter()
        day.calendar = calendar
        day.locale = locale
        day.setLocalizedDateFormatFromTemplate("EEEE")
        return "\(day.string(from: date)) \(clock)"
    }

    /// Sign-out.
    func reset() {
        sessionGeneration += 1
        cityInfo = nil
        isChangingCities = false
        cityError = nil
        newCityQuery = ""
        cityRadius = 25
        location = nil
        isSaving = false
        error = nil
        cityQuery = ""
        radius = 50
    }
}

struct LocationView: View {
    @Environment(LocationModel.self) private var model

    var body: some View {
        @Bindable var model = model

        Form {
            Section {
                if let location = model.location, !location.usesFallback {
                    LabeledContent("Current", value: location.displayName ?? "Saved location")
                } else {
                    Text("You haven't set a location, so we're showing shows near a default city.")
                        .foregroundStyle(.secondary)
                }
            }

            Section("Use my location") {
                Button {
                    Task { await model.useCurrentLocation() }
                } label: {
                    Label("Use current location", systemImage: "location")
                }
                .disabled(model.isSaving)
                if model.provider.status == .denied {
                    Text("Location access is off. Turn it on in Settings, or type a city below.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }

            Section("Or type a city") {
                TextField("City, state", text: $model.cityQuery)
                    .textInputAutocapitalization(.words)
                    .autocorrectionDisabled()
                    .onSubmit { Task { await model.saveCity() } }
                Button("Save city") { Task { await model.saveCity() } }
                    .disabled(model.cityQuery.isEmpty || model.isSaving)
            }

            if model.showsCities {
                otherCities(model: model)
            }

            Section {
                VStack(alignment: .leading) {
                    Text("Within \(Int(model.radius)) miles")
                    Slider(value: $model.radius, in: 10...200, step: 10) { editing in
                        if !editing { Task { await model.saveRadius() } }
                    }
                }
            } header: {
                Text("Search radius")
            } footer: {
                Text("A wider radius finds more shows but takes longer to scan.")
            }

            if let error = model.error {
                Section {
                    Text(error.userMessage).foregroundStyle(.secondary)
                }
            }
        }
        .navigationTitle("Location")
        .navigationBarTitleDisplayMode(.inline)
        .task {
            await model.load()
            await model.loadCities()
        }
    }

    /// "Other cities", as on the site: up to two more places beside the home
    /// one. Shown only for an account that may have them (CF-B47).
    @ViewBuilder
    private func otherCities(model: LocationModel) -> some View {
        @Bindable var model = model
        Section {
            if model.cities.isEmpty {
                Text("Add up to \(model.cityInfo?.max ?? 2) more cities to see their shows beside your home city's.")
                    .foregroundStyle(.secondary)
            }
            ForEach(model.cities) { city in
                HStack {
                    VStack(alignment: .leading) {
                        Text("Within \(city.radiusMiles) mi").fontWeight(.medium)
                        Text("of \(city.label)").font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Remove", role: .destructive) {
                        Task { await model.removeCity(id: city.id) }
                    }
                    .buttonStyle(.borderless)
                    .disabled(model.isChangingCities)
                    .accessibilityLabel("Remove \(city.label)")
                }
                .accessibilityIdentifier("other-city-row")
            }
            if model.canAddCity {
                TextField("City, state", text: $model.newCityQuery)
                    .textInputAutocapitalization(.words)
                    .autocorrectionDisabled()
                    .onSubmit { Task { await model.addCity() } }
                    .accessibilityIdentifier("other-city-query")
                Stepper("Within \(model.cityRadius) miles", value: $model.cityRadius,
                        in: LocationModel.minCityRadius...LocationModel.maxCityRadius, step: 5)
                Button("Add city") { Task { await model.addCity() } }
                    .disabled(model.isChangingCities)
            }
            if let message = model.cityError {
                Text(message).foregroundStyle(.secondary)
            }
        } header: {
            Text("Other cities")
        }
    }
}
