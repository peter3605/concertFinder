import Foundation

/// Where the app's credential lives, abstracted so APIClient can clear it on
/// a 401 without importing the auth layer.
protocol TokenStore: Sendable {
    func currentToken() async -> String?
    func clear() async
}

/// Notified when the session is rejected. One place, not thirteen (plan §5.3).
protocol SessionInvalidationHandler: AnyObject, Sendable {
    func sessionDidExpire() async
}

/// The single HTTP entry point.
///
/// An actor because the token, the shared URLSession, and the decoder are
/// mutable state touched from every screen — under Swift 6 strict
/// concurrency, that has to be isolated somewhere, and one actor is simpler
/// than making each caller reason about it.
actor APIClient {
    private let baseURL: URL
    private let session: URLSession
    private let tokens: TokenStore
    /// Strong. A weak reference here made the handler's lifetime a property of
    /// whoever happened to hold it, and the answer was "nobody" — it was gone
    /// before the first request and every 401 went unreported. The cycle this
    /// would otherwise close (client → handler → controller → client) is
    /// broken at the controller instead, where it is visible.
    private var invalidationHandler: (any SessionInvalidationHandler)?

    /// Identifies the client on every request, e.g. "ios/1.0.0 (build 42)".
    /// The server logs it; when something breaks for app users only, this is
    /// what separates them from browser traffic.
    private let clientHeader: String

    init(
        baseURL: URL,
        tokens: any TokenStore,
        session: URLSession = .shared,
        bundle: Bundle = .main
    ) {
        self.baseURL = baseURL
        self.tokens = tokens
        self.session = session
        let version = bundle.infoDictionary?["CFBundleShortVersionString"] as? String ?? "0.0.0"
        let build = bundle.infoDictionary?["CFBundleVersion"] as? String ?? "0"
        self.clientHeader = "ios/\(version) (build \(build))"
    }

    func setInvalidationHandler(_ handler: any SessionInvalidationHandler) {
        self.invalidationHandler = handler
    }

    /// This build's number, for the minimum-version check on launch.
    static func currentBuild(bundle: Bundle = .main) -> Int {
        Int(bundle.infoDictionary?["CFBundleVersion"] as? String ?? "0") ?? 0
    }

    // MARK: - Decoding

    /// The Go server emits RFC 3339. Some timestamps carry fractional
    /// seconds and some do not, and ISO8601DateFormatter accepts only the
    /// variant it was configured for — so both are tried rather than letting
    /// a `computedAt` with milliseconds fail the whole response.
    private static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        let withFraction = ISO8601DateFormatter()
        withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        d.dateDecodingStrategy = .custom { decoder in
            let raw = try decoder.singleValueContainer().decode(String.self)
            if let date = withFraction.date(from: raw) ?? plain.date(from: raw) {
                return date
            }
            throw DecodingError.dataCorrupted(
                .init(codingPath: decoder.codingPath, debugDescription: "unparseable date: \(raw)")
            )
        }
        return d
    }()

    private static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.keyEncodingStrategy = .convertToSnakeCase
        return e
    }()

    // MARK: - Request plumbing

    /// - Parameters:
    ///   - authenticated: whether to attach the bearer token. `false` is for
    ///     the endpoints that must work with no session at all — a stranger
    ///     on the first-run screen has one, an expired one, or none, and
    ///     sending a dead token would turn a public read into a 401 that
    ///     signs the app out.
    ///   - timeout: overrides URLSession's 60-second default. Only worth
    ///     setting where waiting the full minute is itself the failure.
    private func makeRequest(
        _ method: String,
        _ path: String,
        query: [URLQueryItem] = [],
        body: (any Encodable & Sendable)? = nil,
        authenticated: Bool = true,
        timeout: TimeInterval? = nil
    ) async throws -> URLRequest {
        guard var components = URLComponents(
            url: baseURL.appendingPathComponent(path),
            resolvingAgainstBaseURL: false
        ) else {
            throw APIError.unknown("Bad URL for \(path)")
        }
        if !query.isEmpty { components.queryItems = query }
        guard let url = components.url else {
            throw APIError.unknown("Bad URL for \(path)")
        }

        var request = URLRequest(url: url)
        request.httpMethod = method
        if let timeout { request.timeoutInterval = timeout }
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue(clientHeader, forHTTPHeaderField: "X-CF-Client")
        if authenticated, let token = await tokens.currentToken() {
            // Bearer, never a cookie. This is also what makes the server skip
            // its CSRF check — a native client has no token to double-submit.
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            request.httpBody = try Self.encoder.encode(body)
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        return request
    }

    /// Runs a request and maps every failure onto APIError.
    @discardableResult
    private func perform(_ request: URLRequest, retryAfterFromHeader: Bool = false) async throws -> Data {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch let error as URLError {
            switch error.code {
            case .notConnectedToInternet, .networkConnectionLost, .dataNotAllowed:
                throw APIError.offline
            case .timedOut:
                throw APIError.timedOut
            case .cancelled:
                throw CancellationError()
            default:
                throw APIError.unknown(error.localizedDescription)
            }
        }
        guard let http = response as? HTTPURLResponse else {
            throw APIError.unknown("Not an HTTP response")
        }

        switch http.statusCode {
        case 200...299:
            return data

        case 401 where request.value(forHTTPHeaderField: "Authorization") == nil:
            // No session was presented, so none can have expired. The sign-in
            // routes answer 401 for a credential they could not verify (an
            // Apple identity token, say), and routing that through the expiry
            // path below stamped "your session expired" over a sign-in screen.
            throw APIError.server(status: 401, message: Self.serverMessage(data))

        case 401:
            // Session expired, account deleted, or the Spotify grant was
            // revoked. Handled here so no caller has to.
            await tokens.clear()
            await invalidationHandler?.sessionDidExpire()
            throw APIError.unauthorized

        case 403:
            // Development Mode rejection arrives as a 403 with an
            // explanatory body. It is a configuration state the user cannot
            // fix by retrying, so it keeps the server's own wording.
            let message = Self.serverMessage(data) ?? ""
            if message.localizedCaseInsensitiveContains("development mode") {
                throw APIError.notOnSpotifyAllowlist(message)
            }
            throw APIError.server(status: 403, message: message.isEmpty ? nil : message)

        case 429:
            let throttled = try? Self.decoder.decode(RefreshThrottled.self, from: data)
            var until = throttled?.retryAfter
            // The location routes answer a plain-text 429 and say when it lifts
            // in the header only (CF-B47).
            if until == nil, retryAfterFromHeader,
               let seconds = http.value(forHTTPHeaderField: "Retry-After").flatMap(Double.init), seconds > 0 {
                until = Date().addingTimeInterval(seconds)
            }
            throw APIError.throttled(retryAfter: until, reason: throttled?.reason)

        default:
            throw APIError.server(status: http.statusCode, message: Self.serverMessage(data))
        }
    }

    /// The human half of an error body. The auth routes answer
    /// `{"error": "..."}` while the `/api/me` handlers answer plain text, and
    /// showing a user the raw JSON of the first is no better than a status
    /// code. Internal so the parsing is testable.
    static func serverMessage(_ data: Data) -> String? {
        if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let error = object["error"] as? String {
            let trimmed = error.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? nil : trimmed
        }
        let text = String(data: data, encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return text?.isEmpty == false ? text : nil
    }

    private func decode<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        do {
            return try Self.decoder.decode(T.self, from: data)
        } catch {
            throw APIError.decoding("\(T.self): \(error)")
        }
    }

    private func get<T: Decodable>(
        _ path: String,
        query: [URLQueryItem] = [],
        authenticated: Bool = true,
        timeout: TimeInterval? = nil,
        as type: T.Type
    ) async throws -> T {
        let data = try await perform(
            try await makeRequest("GET", path, query: query, authenticated: authenticated, timeout: timeout)
        )
        return try decode(T.self, from: data)
    }

    // MARK: - Auth

    func exchangeMobileCode(code: String, verifier: String) async throws -> MobileExchangeResponse {
        struct Body: Encodable, Sendable {
            let code: String
            let verifier: String
        }
        // Deliberately not through `get`: this is the one call that must not
        // attach a bearer token, since acquiring one is its purpose.
        let request = try await makeRequest(
            "POST", "api/auth/mobile/exchange",
            body: Body(code: code, verifier: verifier)
        )
        let data = try await perform(request)
        return try decode(MobileExchangeResponse.self, from: data)
    }

    /// POST /api/auth/apple/native, with the credential from
    /// ASAuthorizationAppleIDCredential. `nonce` is the raw value whose
    /// SHA-256 the request carried; Apple only ever saw the hash. The name
    /// arrives on the first authorization only, so it is sent whenever
    /// present and the server keeps it.
    func signInWithApple(
        identityToken: String,
        authorizationCode: String,
        nonce: String,
        givenName: String?,
        familyName: String?,
        invite: String?
    ) async throws -> MobileExchangeResponse {
        struct Body: Encodable, Sendable {
            let identityToken: String
            let authorizationCode: String
            let nonce: String
            let givenName: String?
            let familyName: String?
            let invite: String?
        }
        // Unauthenticated for the same reason as the mobile exchange: a stale
        // token on the sign-in screen would turn this into a 401.
        let request = try await makeRequest(
            "POST", "api/auth/apple/native",
            body: Body(identityToken: identityToken, authorizationCode: authorizationCode, nonce: nonce,
                       givenName: givenName, familyName: familyName, invite: invite),
            authenticated: false
        )
        return try decode(MobileExchangeResponse.self, from: try await perform(request))
    }

    /// POST /api/auth/email/start. Always a 202 for a well-formed address,
    /// whether or not it has an account; the mail carries a link back to this
    /// app and a 6-digit code. `appChallenge` binds the session to this app,
    /// so a link forwarded to anyone else is useless without the verifier.
    func startEmailSignIn(email: String, invite: String?, appChallenge: String) async throws {
        struct Body: Encodable, Sendable {
            let email: String
            let invite: String?
            let client: String
            let appChallenge: String
        }
        _ = try await perform(try await makeRequest(
            "POST", "api/auth/email/start",
            body: Body(email: email, invite: invite, client: "ios", appChallenge: appChallenge),
            authenticated: false
        ))
    }

    /// POST /api/invite-requests: ask for an invite (CF-B38b). Public, so no
    /// session is attached: a stale token would turn a stranger's request
    /// into a 401, which `perform` treats as a session expiry.
    func requestInvite(email: String) async throws {
        struct Body: Encodable, Sendable { let email: String }
        _ = try await perform(try await makeRequest(
            "POST", "api/invite-requests",
            body: Body(email: email),
            authenticated: false
        ))
    }

    /// What POST /api/auth/email/consume answered: a session for a sign-in
    /// link, or a bare confirmation for an address-verification link (which
    /// needs no session and no verifier).
    enum EmailLinkResult: Sendable {
        case signedIn(MobileExchangeResponse)
        case addressVerified
    }

    func consumeEmailLink(token: String, verifier: String?) async throws -> EmailLinkResult {
        struct Body: Encodable, Sendable {
            let token: String
            let verifier: String?
        }
        struct Verified: Decodable { let verified: Bool? }
        let data = try await perform(try await makeRequest(
            "POST", "api/auth/email/consume",
            body: Body(token: token, verifier: verifier),
            authenticated: false
        ))
        if let v = try? Self.decoder.decode(Verified.self, from: data), v.verified == true {
            return .addressVerified
        }
        return .signedIn(try decode(MobileExchangeResponse.self, from: data))
    }

    /// POST /api/auth/email/code: the 6-digit code, for a mail opened on
    /// another device or a link that did not reach the app.
    func signInWithEmailCode(email: String, code: String, verifier: String) async throws -> MobileExchangeResponse {
        struct Body: Encodable, Sendable {
            let email: String
            let code: String
            let verifier: String
        }
        let data = try await perform(try await makeRequest(
            "POST", "api/auth/email/code",
            body: Body(email: email, code: code, verifier: verifier),
            authenticated: false
        ))
        return try decode(MobileExchangeResponse.self, from: data)
    }

    func me() async throws -> Me {
        try await get("api/auth/me", as: Me.self)
    }

    func logout() async throws {
        _ = try await perform(try await makeRequest("POST", "api/auth/logout"))
    }

    /// The minimum-build check runs before anything else on launch, so its
    /// deadline is the launch screen's. URLSession's default is 60 seconds:
    /// on a captive portal that is a minute of `ProgressView` before an app
    /// that would have worked offline against its cached snapshot. The check
    /// fails open, so a short deadline costs nothing but the check.
    static let siteInfoTimeout: TimeInterval = 5

    func siteInfo() async throws -> SiteInfo {
        try await get("api/site-info", timeout: Self.siteInfoTimeout, as: SiteInfo.self)
    }

    /// What kind of invite a code is (CF-B33), with no session, for the same
    /// reason as `discover`: it runs on the sign-in screen, where a stale
    /// token turning a public read into a 401 would sign the user out.
    /// Read-only on the server; it never reserves or spends the code.
    func checkInvite(_ code: String) async throws -> InviteCheck {
        try await get(
            "api/auth/invite",
            query: [URLQueryItem(name: "code", value: code)],
            authenticated: false,
            timeout: Self.siteInfoTimeout,
            as: InviteCheck.self
        )
    }

    // MARK: - Discover

    /// "Popular shows near you", with no session.
    ///
    /// `authenticated: false` is load-bearing rather than tidy. This is the
    /// backdrop of the first screen a stranger sees, and it runs while the
    /// app may hold a token that is expired or belongs to a deleted account —
    /// attaching it turns a public read into a 401, which `perform` treats as
    /// a session expiry and which would sign the user out from the sign-in
    /// screen.
    func discover(latitude: Double, longitude: Double, radiusMiles: Int) async throws -> DiscoverResponse {
        try await get(
            "api/discover",
            query: [
                URLQueryItem(name: "lat", value: String(latitude)),
                URLQueryItem(name: "lng", value: String(longitude)),
                URLQueryItem(name: "radius", value: String(radiusMiles)),
            ],
            authenticated: false,
            as: DiscoverResponse.self
        )
    }

    // MARK: - Feed

    /// `selection` is nil for an account with no extra cities, which asks
    /// exactly what builds before cities did (CF-B47).
    func concerts(filters: Filters, selection: CitySelection? = nil) async throws -> ConcertsResponse {
        try await get(
            "api/me/concerts",
            query: filters.queryItems + (selection.map { [$0.queryItem] } ?? []),
            as: ConcertsResponse.self
        )
    }

    /// Manual refresh. Throws `.throttled` with the instant it lifts when the
    /// server refuses — a manual tap must never bypass the quota guard.
    func refreshConcerts(selection: CitySelection? = nil) async throws {
        _ = try await perform(try await makeRequest(
            "POST", "api/me/concerts/refresh",
            query: selection.map { [$0.queryItem] } ?? []
        ))
    }

    // MARK: - Other cities

    func cities() async throws -> CitiesResponse {
        try await get("api/me/cities", as: CitiesResponse.self)
    }

    func addCity(query: String, radius: Int) async throws -> City {
        struct Body: Encodable, Sendable {
            let query: String
            let radiusMiles: Int
        }
        let request = try await makeRequest(
            "POST", "api/me/cities", body: Body(query: query, radiusMiles: radius)
        )
        return try decode(City.self, from: try await perform(request, retryAfterFromHeader: true))
    }

    func addCity(lat: Double, lng: Double, radius: Int, label: String? = nil) async throws -> City {
        struct Body: Encodable, Sendable {
            let latitude: Double
            let longitude: Double
            let radiusMiles: Int
            let label: String?
        }
        let request = try await makeRequest(
            "POST", "api/me/cities",
            body: Body(latitude: lat, longitude: lng, radiusMiles: radius, label: label)
        )
        return try decode(City.self, from: try await perform(request, retryAfterFromHeader: true))
    }

    func deleteCity(id: String) async throws {
        _ = try await perform(try await makeRequest("DELETE", "api/me/cities/\(Self.pathSegment(id))"))
    }

    // MARK: - Saved

    func savedConcerts() async throws -> SavedConcertsResponse {
        try await get("api/me/saved-concerts", as: SavedConcertsResponse.self)
    }

    func save(dedupKey: String) async throws {
        struct Body: Encodable, Sendable { let dedupKey: String }
        _ = try await perform(try await makeRequest("POST", "api/me/saved-concerts", body: Body(dedupKey: dedupKey)))
    }

    func unsave(dedupKey: String) async throws {
        let escaped = dedupKey.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? dedupKey
        _ = try await perform(try await makeRequest("DELETE", "api/me/saved-concerts/\(escaped)"))
    }

    // MARK: - Artists

    func subscribedArtists() async throws -> [SubscribedArtist] {
        struct Response: Decodable, Sendable { let artists: [SubscribedArtist]? }
        let response = try await get("api/me/subscribed-artists", as: Response.self)
        return response.artists ?? []
    }

    func searchArtists(query: String) async throws -> [SubscribedArtist] {
        struct Response: Decodable, Sendable { let artists: [SubscribedArtist]? }
        let response = try await get(
            "api/me/artists/search",
            query: [URLQueryItem(name: "q", value: query)],
            as: Response.self
        )
        return response.artists ?? []
    }

    // MARK: - Picks

    func artistPicks() async throws -> ArtistPicksResponse {
        try await get("api/me/picks", as: ArtistPicksResponse.self)
    }

    /// Ticketmaster search, charged to the caller's daily allowance. The only
    /// artist search an account without a Spotify identity may use.
    func searchPicks(query: String) async throws -> [PickSearchResult] {
        let response = try await get(
            "api/me/picks/search",
            query: [URLQueryItem(name: "q", value: query)],
            as: PickSearchResponse.self
        )
        return response.results ?? []
    }

    /// Only the ID is sent: the server takes the name from Ticketmaster,
    /// because it becomes part of the shared dedup key.
    @discardableResult
    func addPick(attractionID: String) async throws -> ArtistPick {
        struct Body: Encodable, Sendable { let attractionId: String }
        let data = try await perform(try await makeRequest(
            "POST", "api/me/picks", body: Body(attractionId: attractionID)
        ))
        return try decode(ArtistPick.self, from: data)
    }

    /// Always with `alerts=off` (CF-B42): nothing searches for an artist who
    /// is no longer picked, so a bell left on would promise alerts that cannot
    /// come.
    func removePick(attractionID: String) async throws {
        _ = try await perform(try await makeRequest(
            "DELETE", "api/me/picks/\(Self.pathSegment(attractionID))",
            query: [URLQueryItem(name: "alerts", value: "off")]
        ))
    }

    /// Turns alerts on, or off, for every current pick.
    func setPickAlerts(enabled: Bool) async throws {
        struct Body: Encodable, Sendable { let enabled: Bool }
        _ = try await perform(try await makeRequest("POST", "api/me/picks/alerts", body: Body(enabled: enabled)))
    }

    func genrePicks() async throws -> GenrePicksResponse {
        try await get("api/me/genres", as: GenrePicksResponse.self)
    }

    func availableGenres() async throws -> [TMGenre] {
        try await get("api/me/genres/available", as: GenreCatalogResponse.self).genres ?? []
    }

    @discardableResult
    func addGenre(genreID: String) async throws -> GenrePick {
        struct Body: Encodable, Sendable { let genreId: String }
        let data = try await perform(try await makeRequest(
            "POST", "api/me/genres", body: Body(genreId: genreID)
        ))
        return try decode(GenrePick.self, from: data)
    }

    func removeGenre(genreID: String) async throws {
        _ = try await perform(try await makeRequest("DELETE", "api/me/genres/\(Self.pathSegment(genreID))"))
    }

    /// One path segment, with `/` escaped too -- `.urlPathAllowed` keeps it.
    private static func pathSegment(_ raw: String) -> String {
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove("/")
        return raw.addingPercentEncoding(withAllowedCharacters: allowed) ?? raw
    }

    /// The name is sent because the server cannot look it up: the ID is
    /// Spotify's or a `tm:` one, and the Artists screen lists whatever was
    /// stored here. A POST without it stores a blank row (CF-42), which the
    /// next `load()` renders with no name. Re-subscribing with a name fills a
    /// blank row in, since the server keeps the existing name only when the
    /// new one is empty.
    func subscribe(artistID: String, displayName: String) async throws {
        struct Body: Encodable, Sendable { let displayName: String }
        _ = try await perform(try await makeRequest(
            "POST", "api/me/subscribed-artists/\(artistID)",
            body: Body(displayName: displayName)
        ))
    }

    func unsubscribe(artistID: String) async throws {
        _ = try await perform(try await makeRequest("DELETE", "api/me/subscribed-artists/\(artistID)"))
    }

    // MARK: - Location

    func location() async throws -> UserLocation {
        try await get("api/me/location", as: UserLocation.self)
    }

    func setLocation(latitude: Double, longitude: Double, radiusMiles: Int) async throws -> UserLocation {
        struct Body: Encodable, Sendable {
            let latitude: Double
            let longitude: Double
            let radiusMiles: Int
        }
        let request = try await makeRequest(
            "PUT", "api/me/location",
            body: Body(latitude: latitude, longitude: longitude, radiusMiles: radiusMiles)
        )
        return try decode(UserLocation.self, from: try await perform(request))
    }

    func setLocation(query: String, radiusMiles: Int) async throws -> UserLocation {
        struct Body: Encodable, Sendable {
            let query: String
            let radiusMiles: Int
        }
        let request = try await makeRequest(
            "PUT", "api/me/location",
            body: Body(query: query, radiusMiles: radiusMiles)
        )
        return try decode(UserLocation.self, from: try await perform(request))
    }

    // MARK: - Profile and email address

    /// PUT /api/me/profile. Offered only to accounts without a Spotify
    /// identity: a Spotify account's name is rewritten at each sign-in.
    func setDisplayName(_ name: String) async throws -> String {
        struct Body: Codable, Sendable { let displayName: String }
        let data = try await perform(try await makeRequest(
            "PUT", "api/me/profile", body: Body(displayName: name)
        ))
        return try decode(Body.self, from: data).displayName
    }

    /// POST /api/me/email: mails a confirmation link and code. Nothing about
    /// the account changes until one of them is used.
    func requestEmailVerification(email: String) async throws {
        struct Body: Encodable, Sendable { let email: String }
        _ = try await perform(try await makeRequest("POST", "api/me/email", body: Body(email: email)))
    }

    /// POST /api/me/email/verify: the code from that mail. Success makes the
    /// address the account's email and a way to sign in.
    func verifyEmail(email: String, code: String) async throws {
        struct Body: Encodable, Sendable {
            let email: String
            let code: String
        }
        _ = try await perform(try await makeRequest(
            "POST", "api/me/email/verify", body: Body(email: email, code: code)
        ))
    }

    // MARK: - Preferences and account

    func updatePreferences(digest: Bool? = nil, instantNotify: Bool? = nil, push: Bool? = nil) async throws {
        struct Body: Encodable, Sendable {
            let digestOptIn: Bool?
            let instantNotifyOptIn: Bool?
            let pushOptIn: Bool?
        }
        _ = try await perform(try await makeRequest(
            "PUT", "api/me/email-prefs",
            body: Body(digestOptIn: digest, instantNotifyOptIn: instantNotify, pushOptIn: push)
        ))
    }

    /// Deletes the account. `confirmName` must match the signed-in user's
    /// display name, case- and whitespace-insensitively.
    ///
    /// The body is not optional and its absence was a real defect: this method
    /// used to send none at all, and the handler decodes one unconditionally,
    /// so every in-app deletion failed with 400 "invalid body: EOF". Nothing on
    /// the client distinguished that from any other error, and account
    /// deletion has to work in-app for App Store Guideline 5.1.1(v) -- so the
    /// one path a reviewer is guaranteed to exercise was the broken one.
    func deleteAccount(confirmName: String) async throws {
        struct Body: Encodable, Sendable {
            let confirmName: String
        }
        _ = try await perform(try await makeRequest(
            "DELETE", "api/me/account", body: Body(confirmName: confirmName)
        ))
    }

    /// Disconnects Spotify without deleting the account: the credential and
    /// the profile derived from it go, saves and subscriptions stay. Every
    /// session ends, so the caller must sign out locally afterwards.
    func disconnectSpotify() async throws {
        _ = try await perform(try await makeRequest("DELETE", "api/me/spotify-connection"))
    }

    // MARK: - Devices

    func registerDevice(token: String, environment: String) async throws {
        struct Body: Encodable, Sendable {
            let deviceToken: String
            let environment: String
        }
        _ = try await perform(try await makeRequest(
            "POST", "api/me/devices",
            body: Body(deviceToken: token, environment: environment)
        ))
    }

    func deregisterDevice(token: String) async throws {
        _ = try await perform(try await makeRequest("DELETE", "api/me/devices/\(token)"))
    }
}
