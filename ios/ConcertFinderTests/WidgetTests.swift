import Foundation
import Testing

@testable import ConcertFinder

/// CF-B46: the next-saved-show widget. Everything the widget decides lives in
/// `Shared/NextShows.swift`, which both targets compile, so it is tested here.
/// The tests that drive a model through the stubbed API are in
/// `WidgetSyncTests.swift`, as part of the serialized session suite that owns
/// the stub.
struct WidgetLogicTests {
    // MARK: - Helpers

    static func calendar(_ zone: String) -> Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: zone)!
        return c
    }

    static func instant(_ iso: String) -> Date {
        ISO8601DateFormatter().date(from: iso)!
    }

    static func show(_ key: String, day: String, status: String? = nil, title: String = "Phoebe Bridgers",
                     venue: String = "The Anthem", city: String = "Washington") -> SharedShow {
        SharedShow(eventKey: key, title: title, venue: venue, city: city,
                   date: instant("2027-03-04T20:00:00Z"), localDate: day, status: status)
    }

    static func file(_ shows: [SharedShow], spotify: Bool = false) -> SharedShows {
        SharedShows(writtenAt: instant("2027-01-01T00:00:00Z"), spotify: spotify, shows: shows)
    }

    static let eastern = calendar("America/New_York")
    /// Noon on Mar 4 in New York.
    static let noon = instant("2027-03-04T12:00:00-05:00")

    static func chosen(_ shows: [SharedShow], now: Date = noon, calendar: Calendar = eastern) -> String? {
        NextShow.choose(from: file(shows), now: now, calendar: calendar)?.show.eventKey
    }

    // MARK: - Choosing the next show

    @Test func choosesTheFirstShowNotBeforeToday() {
        #expect(Self.chosen([Self.show("past", day: "2027-03-03"), Self.show("today", day: "2027-03-04"),
                             Self.show("later", day: "2027-03-09")]) == "today")
        #expect(Self.chosen([Self.show("past", day: "2027-03-03"), Self.show("tomorrow", day: "2027-03-05")]) == "tomorrow")
    }

    @Test func todayAndTomorrowAreCountedInCalendarDays() throws {
        let today = try #require(NextShow.choose(from: Self.file([Self.show("a", day: "2027-03-04")]),
                                                 now: Self.noon, calendar: Self.eastern))
        #expect(today.days == 0 && today.countText == "Today")
        let tomorrow = try #require(NextShow.choose(from: Self.file([Self.show("a", day: "2027-03-05")]),
                                                    now: Self.noon, calendar: Self.eastern))
        #expect(tomorrow.days == 1 && tomorrow.countText == "Tomorrow")
        let later = try #require(NextShow.choose(from: Self.file([Self.show("a", day: "2027-03-09")]),
                                                 now: Self.noon, calendar: Self.eastern))
        #expect(later.countText == "In 5 days")
    }

    @Test func aCanceledShowIsSkipped() {
        #expect(Self.chosen([Self.show("c", day: "2027-03-04", status: "canceled"), Self.show("next", day: "2027-03-06")]) == "next")
        #expect(Self.chosen([Self.show("c", day: "2027-03-04", status: "cancelled")]) == nil)
    }

    @Test func aPostponedShowSaysPostponedInsteadOfTheCount() throws {
        let choice = try #require(NextShow.choose(from: Self.file([Self.show("p", day: "2027-03-09", status: "postponed")]),
                                                  now: Self.noon, calendar: Self.eastern))
        #expect(choice.show.eventKey == "p")
        #expect(choice.countText == "Postponed")
        let shown = ShowDisplay.make(choice, family: .small, spotify: false, locale: Locale(identifier: "en_US"))
        #expect(shown.countText == "Postponed")
    }

    @Test func emptyListAndAllPastChooseNothing() {
        #expect(Self.chosen([]) == nil)
        #expect(Self.chosen([Self.show("a", day: "2027-03-01"), Self.show("b", day: "2027-03-03")]) == nil)
        #expect(WidgetContent.make(file: Self.file([Self.show("a", day: "2027-03-01")]), family: .small,
                                   now: Self.noon, calendar: Self.eastern) == .empty)
    }

    @Test func aShowWithNoReadableDayIsSkippedNotCrashed() {
        #expect(Self.chosen([Self.show("bad", day: "soon"), Self.show("ok", day: "2027-03-06")]) == "ok")
    }

    /// The venue's day is a string, so a phone far west or far east of the
    /// venue counts from its own today and never reinterprets the venue's.
    @Test func deviceFarWestAndFarEastOfTheVenueUseTheirOwnToday() throws {
        // A show on the 4th, venue-local. The instant is 05:00Z on the 5th.
        let shows = [Self.show("show", day: "2027-03-04")]
        let instant = Self.instant("2027-03-05T05:00:00Z")
        let west = Self.calendar("Pacific/Pago_Pago")   // UTC-11: still the 4th, 18:00
        let east = Self.calendar("Pacific/Auckland")    // UTC+13: the 5th, 18:00
        let ny = Self.calendar("America/New_York")      // the 5th, 00:00
        #expect(NextShow.choose(from: Self.file(shows), now: instant, calendar: west)?.countText == "Today")
        #expect(NextShow.choose(from: Self.file(shows), now: instant, calendar: east) == nil)
        #expect(NextShow.choose(from: Self.file(shows), now: instant, calendar: ny) == nil)

        // The next show's count moves with the device's day, the venue's does not.
        let two = [Self.show("a", day: "2027-03-06")]
        #expect(NextShow.choose(from: Self.file(two), now: instant, calendar: west)?.days == 2)
        #expect(NextShow.choose(from: Self.file(two), now: instant, calendar: east)?.days == 1)
        // And the displayed day is the venue's, whatever the phone's zone.
        let choice = try #require(NextShow.choose(from: Self.file(shows), now: instant, calendar: west))
        let display = ShowDisplay.make(choice, family: .small, spotify: false, locale: Locale(identifier: "en_US"))
        #expect(display.dayText == "Thu, Mar 4")
    }

    // MARK: - Day count and timeline

    @Test func dayCountAcrossDaylightSavingAndMonthEnd() {
        func days(_ from: String, _ to: String) -> Int? {
            VenueDay.days(from: VenueDay.parse(from)!, to: VenueDay.parse(to)!)
        }
        // US spring forward is Mar 14 2027, fall back Nov 7 2027.
        #expect(days("2027-03-13", "2027-03-15") == 2)
        #expect(days("2027-03-14", "2027-03-15") == 1)
        #expect(days("2027-11-06", "2027-11-08") == 2)
        #expect(days("2027-01-31", "2027-03-01") == 29)
        #expect(days("2027-02-28", "2027-03-01") == 1)
        #expect(days("2028-02-28", "2028-03-01") == 2)
        #expect(days("2027-12-31", "2028-01-01") == 1)

        // Through the device's calendar, late on the evening before the change.
        let now = Self.instant("2027-03-13T23:30:00-05:00")
        let choice = NextShow.choose(from: Self.file([Self.show("a", day: "2027-03-15")]), now: now, calendar: Self.eastern)
        #expect(choice?.days == 2)
    }

    @Test func timelineIsNowPlusSevenLocalMidnights() {
        let now = Self.instant("2027-03-10T15:30:00-05:00")
        let dates = NextShow.entryDates(now: now, calendar: Self.eastern)
        #expect(dates.count == 8)
        #expect(dates[0] == now)
        // The window crosses the spring-forward change: every entry after the
        // first is still a local midnight, one calendar day on from the last.
        for (earlier, later) in zip(dates.dropFirst(), dates.dropFirst().dropFirst()) {
            let a = Self.eastern.dateComponents([.year, .month, .day], from: earlier)
            let next = Self.eastern.date(byAdding: .day, value: 1, to: Self.eastern.date(from: a)!)!
            #expect(later == next)
        }
        for date in dates.dropFirst() {
            let c = Self.eastern.dateComponents([.hour, .minute, .second], from: date)
            #expect(c.hour == 0 && c.minute == 0 && c.second == 0)
        }
        #expect(Self.eastern.dateComponents([.month, .day], from: dates[1]) == DateComponents(month: 3, day: 11))
        #expect(Self.eastern.dateComponents([.month, .day], from: dates[7]) == DateComponents(month: 3, day: 17))
    }

    @Test func timelineEntriesChooseDifferentlyAsDaysPass() {
        let file = Self.file([Self.show("first", day: "2027-03-11"), Self.show("second", day: "2027-03-20")])
        let dates = NextShow.entryDates(now: Self.instant("2027-03-10T15:30:00-05:00"), calendar: Self.eastern)
        let picks = dates.map { NextShow.choose(from: file, now: $0, calendar: Self.eastern)?.show.eventKey }
        #expect(picks.first == "first")
        #expect(picks.last == "second")
        let counts = dates.prefix(3).compactMap { NextShow.choose(from: file, now: $0, calendar: Self.eastern)?.countText }
        #expect(counts == ["Tomorrow", "Today", "In 8 days"])
    }

    // MARK: - Spotify

    @Test func spotifyRuleInEachFamily() {
        let choice = NextShowChoice(show: Self.show("k", day: "2027-03-06", title: "Phoebe Bridgers, Waxahatchee"), days: 2)
        let en = Locale(identifier: "en_US")
        func lines(_ d: ShowDisplay) -> [String] { [d.heading, d.subheading, d.dayText, d.countText] }

        // A Spotify account: names and the full logo only where the logo fits.
        let medium = ShowDisplay.make(choice, family: .medium, spotify: true, locale: en)
        #expect(medium.heading == "Phoebe Bridgers, Waxahatchee")
        #expect(medium.showsAttribution)
        for family in [WidgetFamilyKind.small, .accessoryRectangular] {
            let d = ShowDisplay.make(choice, family: family, spotify: true, locale: en)
            #expect(d.heading == "The Anthem", "venue heads a \(family) widget")
            #expect(d.subheading == "Washington")
            #expect(!d.showsAttribution)
            #expect(!lines(d).contains { $0.contains("Phoebe") || $0.contains("Waxahatchee") })
        }

        // No Spotify identity: names everywhere and no mark.
        for family in [WidgetFamilyKind.small, .medium, .accessoryRectangular] {
            let d = ShowDisplay.make(choice, family: family, spotify: false, locale: en)
            #expect(d.heading == "Phoebe Bridgers, Waxahatchee")
            #expect(!d.showsAttribution)
        }
    }

    @Test func contentThroughTheFileCarriesTheSpotifyFlag() throws {
        let shows = [Self.show("k", day: "2027-03-06", title: "Phoebe Bridgers")]
        guard case .show(let small) = WidgetContent.make(file: Self.file(shows, spotify: true), family: .small,
                                                         now: Self.noon, calendar: Self.eastern) else {
            Issue.record("expected a show"); return
        }
        #expect(small.heading == "The Anthem")
        guard case .show(let medium) = WidgetContent.make(file: Self.file(shows, spotify: true), family: .medium,
                                                          now: Self.noon, calendar: Self.eastern) else {
            Issue.record("expected a show"); return
        }
        #expect(medium.heading == "Phoebe Bridgers" && medium.showsAttribution)
    }

    @Test func noFileIsSignedOutAndTheTextsAreTheSpecs() {
        #expect(WidgetContent.make(file: nil, family: .small, now: Self.noon, calendar: Self.eastern) == .signedOut)
        #expect(WidgetContent.signedOutText == "Sign in to ConcertFinder to see your next saved show")
        #expect(WidgetContent.emptyText == "No saved shows coming up")
    }

    // MARK: - Tap

    @Test func tapURLRoundTripsTheEventKey() throws {
        let url = try #require(WidgetLink.url(eventKey: "a b/c&d"))
        #expect(WidgetLink.eventKey(from: url) == "a b/c&d")
        #expect(WidgetLink.eventKey(from: URL(string: "https://concertfinder.app/?event_key=x")!) == nil)
        #expect(WidgetLink.eventKey(from: URL(string: "concertfinder://show")!) == nil)
    }

    @MainActor @Test func aTapURLOpensTheShowThroughPendingEventKey() throws {
        let container = AppContainer()
        #expect(container.pendingEventKey == nil)
        container.handle(url: try #require(WidgetLink.url(eventKey: "evt-42")))
        #expect(container.pendingEventKey == "evt-42")
    }

    // MARK: - The file

    static func event(_ key: String, day: String?, acts: [String] = ["Phoebe Bridgers"], saved: Bool = true,
                      status: String? = nil, date: Date = instant("2099-06-01T20:00:00Z")) -> Event {
        Event(eventKey: key, date: date, venue: "The Anthem", city: "Washington", state: "DC", country: "US",
              latitude: 38.9, longitude: -77.0,
              acts: acts.enumerated().map { i, name in
                  Act(artist: Artist(id: "spotify-\(key)-\(i)", name: name, genres: ["indie"]),
                      dedupKey: "dedup-\(key)-\(i)", saved: saved, reason: "You follow them")
              },
              links: [], status: status, localDate: day)
    }

    @MainActor @Test func theFileHoldsSavedShowsSoonestFirstAndNoMoreThanEight() {
        let now = Self.noon
        var events = (1...10).map { Self.event("e\($0)", day: String(format: "2027-04-%02d", 20 - $0)) }
        events.append(Self.event("past", day: "2027-03-01"))
        events.append(Self.event("canceled", day: "2027-03-20", status: "canceled"))
        events.append(Self.event("unsaved", day: "2027-03-21", saved: false))
        events.append(Self.event("postponed", day: "2027-03-22", status: "postponed"))
        let file = WidgetShare.build(events: events, spotify: true, now: now, calendar: Self.eastern)
        #expect(file.shows.count == 8)
        #expect(file.shows.first?.eventKey == "postponed")
        #expect(file.shows.first?.status == "postponed")
        #expect(file.shows.map(\.eventKey).contains("past") == false)
        #expect(file.shows.map(\.eventKey).contains("canceled") == false)
        #expect(file.shows.map(\.eventKey).contains("unsaved") == false)
        #expect(file.shows.map(\.localDate) == file.shows.map(\.localDate).sorted())
        #expect(file.spotify)
        #expect(file.shows.last?.eventKey == "e4")
    }

    @MainActor @Test func theFileUsesTheVenueDayAndFallsBackToTheInstantsUTCDay() {
        let file = WidgetShare.build(events: [
            Self.event("fallback", day: nil, date: Self.instant("2099-06-01T03:00:00Z")),
            Self.event("given", day: "2099-05-31", date: Self.instant("2099-06-01T03:00:00Z")),
        ], spotify: false, now: Self.noon, calendar: Self.eastern)
        #expect(file.shows.map(\.localDate) == ["2099-05-31", "2099-06-01"])
    }

    @MainActor @Test func theFileHoldsNoTokenArtistIDOrReason() throws {
        let events = [Self.event("e1", day: "2099-06-01", acts: ["Phoebe Bridgers", "Waxahatchee"])]
        let file = WidgetShare.build(events: events, spotify: true, now: Self.noon, calendar: Self.eastern)
        let data = try SharedShows.encoder.encode(file)
        let text = String(decoding: data, as: UTF8.self)
        for forbidden in ["spotify-e1", "dedup-e1", "You follow", "indie", "token", "session", "artist"] {
            #expect(!text.localizedCaseInsensitiveContains(forbidden), "\(forbidden) must not be in the file")
        }
        let root = try #require(JSONSerialization.jsonObject(with: data) as? [String: Any])
        #expect(Set(root.keys) == ["version", "written_at", "spotify", "shows"])
        let show = try #require((root["shows"] as? [[String: Any]])?.first)
        #expect(Set(show.keys) == ["event_key", "title", "venue", "city", "date", "local_date"])
        #expect(show["title"] as? String == "Phoebe Bridgers, Waxahatchee")
        #expect(root["version"] as? Int == 1)
    }

    // MARK: - The container

    static func temporaryDirectory() throws -> URL {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("widget-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        return url
    }

    @Test func fileRoundTripsAndDeletes() throws {
        let dir = try Self.temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        #expect(store.read() == nil)
        let file = Self.file([Self.show("a", day: "2027-03-06")], spotify: true)
        #expect(store.write(file))
        #expect(store.read() == file)
        #expect(store.delete())
        #expect(store.read() == nil)
        #expect(store.delete(), "deleting a file that is not there is not a failure")
    }

    @Test func aFileOfAnotherVersionReadsAsNothing() throws {
        let dir = try Self.temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        let json = #"{"version":2,"written_at":"2027-01-01T00:00:00Z","spotify":false,"shows":[]}"#
        try Data(json.utf8).write(to: try #require(store.fileURL))
        #expect(store.read() == nil)
    }

    @Test func aMissingContainerIsANoOp() {
        let store = SharedShowsStore(directory: nil)
        #expect(store.fileURL == nil)
        #expect(!store.write(Self.file([])))
        #expect(!store.delete())
        #expect(store.read() == nil)
    }

    @MainActor @Test func publishingAndClearingWithoutAContainerNeitherCrashesNorSkipsTheReload() {
        var reloads = 0
        let share = WidgetShare(store: SharedShowsStore(directory: nil), reload: { reloads += 1 },
                                now: { Self.noon }, calendar: Self.eastern)
        share.open()
        share.publish(events: [Self.event("e1", day: "2099-06-01")], spotify: false, generation: share.generation)
        share.clear()
        #expect(reloads == 2)
    }

    @MainActor @Test func publishWritesTheFileAndClearDeletesItEachAskingForAReload() throws {
        let dir = try Self.temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: dir) }
        let store = SharedShowsStore(directory: dir)
        var reloads = 0
        let share = WidgetShare(store: store, reload: { reloads += 1 }, now: { Self.noon }, calendar: Self.eastern)
        share.open()
        share.publish(events: [Self.event("e1", day: "2099-06-01")], spotify: true, generation: share.generation)
        #expect(store.read()?.shows.map(\.eventKey) == ["e1"])
        #expect(store.read()?.spotify == true)
        #expect(reloads == 1)
        share.publish(events: [], spotify: true, generation: share.generation)
        #expect(store.read()?.shows.isEmpty == true, "an account with nothing saved has a file that says so")
        share.clear()
        #expect(store.read() == nil)
        #expect(reloads == 3)
    }
}
