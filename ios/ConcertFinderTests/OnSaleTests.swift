import Foundation
import Testing
import UIKit

@testable import ConcertFinder

/// CF-B44d: the next on-sale time.
struct OnSaleTests {
    private static func date(_ s: String) -> Date { ISO8601DateFormatter().date(from: s)! }

    private let now = date("2027-01-02T12:00:00Z")

    private func text(_ sales: Sales?, status: String? = nil, now: Date? = nil) -> String? {
        SaleLine.next(sales: sales, status: status, now: now ?? self.now)?.text
    }

    private func sale(_ start: String, zone: String? = "America/New_York") -> Sales {
        Sales(publicStart: start, timezone: zone)
    }

    private func decode(_ salesJSON: String?) throws -> Event {
        let sales = salesJSON.map { #","sales":\#($0)"# } ?? ""
        let json = #"{"event_key":"e","date":"2027-03-01T20:00:00Z","venue":"V","city":"C","acts":[],"links":[]\#(sales)}"#
        return try ModelDecodingTests.decoder.decode(Event.self, from: Data(json.utf8))
    }

    // MARK: - Decoding

    @Test func theFixtureDecodes() throws {
        let response = try ModelDecodingTests.decode(ConcertsResponse.self, "show-status")
        let sales = try #require(response.events.last?.sales)
        #expect(sales.publicStart == "2026-08-28T14:00:00Z")
        #expect(sales.timezone == "America/New_York")
        #expect(sales.presales == [.init(name: "Artist Presale", start: "2026-08-27T14:00:00Z", end: "2026-08-28T02:00:00Z")])
        #expect(text(sales, now: Self.date("2026-08-01T00:00:00Z")) == "Artist Presale: Thu, Aug 27, 10:00 AM EDT")
        #expect(response.events.dropLast().allSatisfy { $0.sales == nil })
    }

    @Test(arguments: [
        nil, "null", "{}", #""soon""#, "7", "[]", "true",
        #"{"public_start":null,"presales":null,"timezone":null}"#,
        #"{"public_start":7,"presales":"none","timezone":[]}"#,
        #"{"public_start":"not a time","presales":{}}"#,
        #"{"presales":[null,3,"x",{}]}"#,
        #"{"presales":[{"name":4,"start":true,"end":{}}]}"#,
    ] as [String?])
    func absentNullAndWrongTypesDecodeWithNoLine(json: String?) throws {
        let event = try decode(json)
        #expect(text(event.sales) == nil)
    }

    @Test func oneBadMemberDoesNotLoseTheRest() throws {
        let event = try decode(#"{"public_start":5,"presales":[null,{"name":9,"start":"2027-01-08T15:00:00Z"}],"timezone":1}"#)
        #expect(text(event.sales) == "Presale: Fri, Jan 8, 3:00 PM UTC")
    }

    @Test func anEventRoundTripsThroughTheDiskFeed() async throws {
        let response = try ModelDecodingTests.decode(ConcertsResponse.self, "show-status")
        let cache = SnapshotCache(filename: "on-sale-test.json")
        await cache.store(response)
        let entry = await cache.load()
        await cache.clear()
        #expect(entry?.events == response.events)
        #expect(entry?.events.last?.sales?.presales?.count == 1)
    }

    // MARK: - Which sale

    private let both = Sales(
        publicStart: "2027-01-09T15:00:00Z",
        presales: [
            .init(name: "Later", start: "2027-01-08T15:00:00Z"),
            .init(name: "  Artist Presale ", start: "2027-01-07T15:00:00Z"),
        ],
        timezone: "America/New_York")

    @Test func theEarliestLaterStartThenTheNextThenNothing() {
        #expect(text(both) == "Artist Presale: Thu, Jan 7, 10:00 AM EST")
        // Its own moment is no longer "later".
        #expect(text(both, now: Self.date("2027-01-07T15:00:00Z")) == "Later: Fri, Jan 8, 10:00 AM EST")
        #expect(text(both, now: Self.date("2027-01-08T15:00:01Z")) == "On sale Sat, Jan 9, 10:00 AM EST")
        #expect(text(both, now: Self.date("2027-01-09T15:00:00Z")) == nil)
    }

    @Test func thePublicSaleWinsATie() {
        let tie = Sales(publicStart: "2027-01-09T15:00:00Z",
                        presales: [.init(name: "Fan", start: "2027-01-09T15:00:00Z")],
                        timezone: "America/New_York")
        #expect(text(tie) == "On sale Sat, Jan 9, 10:00 AM EST")
    }

    @Test(arguments: [nil, "", "   "] as [String?])
    func aPresaleWithoutANameIsAPresale(name: String?) {
        let sales = Sales(presales: [.init(name: name, start: "2027-01-08T15:00:00Z")], timezone: "America/New_York")
        #expect(text(sales) == "Presale: Fri, Jan 8, 10:00 AM EST")
    }

    // MARK: - Status

    @Test func canceledAndPostponedSayNothing() {
        let sales = sale("2027-01-09T15:00:00Z")
        for status in ["canceled", "cancelled", "postponed"] {
            #expect(text(sales, status: status) == nil, "\(status)")
        }
        for status in [nil, "rescheduled", "mystery"] as [String?] {
            #expect(text(sales, status: status) != nil)
        }
    }

    @Test func aStatusOnlyAnotherListKnowsHidesTheLine() {
        let act = Act(artist: Artist(id: "a", name: "A", genres: nil), dedupKey: "k")
        var own = Event(eventKey: "e", date: now, venue: "V", city: "C", state: nil, country: nil,
                        latitude: nil, longitude: nil, acts: [act], links: [])
        own.sales = sale("2027-01-09T15:00:00Z")
        for status in ["canceled", "postponed"] {
            var other = own
            other.sales = nil
            other.acts[0].status = status
            other.status = status
            let shown = EventStores.labelled(own, among: [
                ListCopy(event: own, readAt: now, sendsMovedDay: false),
                ListCopy(event: other, readAt: now.addingTimeInterval(60), sendsMovedDay: true),
            ])
            #expect(shown.sales == own.sales)
            #expect(text(own.sales, status: own.status) != nil)
            #expect(text(shown.sales, status: shown.status) == nil, "\(status)")
        }
    }

    // MARK: - Zone

    @Test func theVenuesZone() {
        #expect(text(sale("2027-01-09T15:00:00Z")) == "On sale Sat, Jan 9, 10:00 AM EST")
        #expect(text(sale("2027-07-09T14:00:00Z")) == "On sale Fri, Jul 9, 10:00 AM EDT")
        #expect(text(sale("2027-01-09T18:00:00Z", zone: "America/Los_Angeles")) == "On sale Sat, Jan 9, 10:00 AM PST")
        #expect(text(sale("2027-07-09T17:05:00Z", zone: "America/Phoenix")) == "On sale Fri, Jul 9, 10:05 AM MST")
        #expect(text(sale("2027-07-09T21:00:00Z")) == "On sale Fri, Jul 9, 5:00 PM EDT")
    }

    @Test(arguments: [nil, "", "Mars/Olympus_Mons", "UTC"] as [String?])
    func aMissingOrUnknownZoneReadsUTC(zone: String?) {
        #expect(text(sale("2027-01-09T15:00:00Z", zone: zone)) == "On sale Sat, Jan 9, 3:00 PM UTC")
    }

    @Test func anotherYearThereAddsTheYear() {
        #expect(text(sale("2028-01-07T15:00:00Z")) == "On sale Fri, Jan 7, 2028, 10:00 AM EST")
        // 03:00Z on New Year's Day is still the old year in New York.
        let eve = sale("2027-01-01T03:00:00Z")
        #expect(text(eve, now: Self.date("2026-12-30T00:00:00Z")) == "On sale Thu, Dec 31, 10:00 PM EST")
        // And "now" is judged there too: 02:00Z on Jan 1 is still 2026.
        #expect(text(sale("2027-01-09T15:00:00Z"), now: Self.date("2027-01-01T02:00:00Z"))
                == "On sale Sat, Jan 9, 2027, 10:00 AM EST")
    }

    /// The formatter is pinned, so the phone's zone does not reach it: one
    /// instant reads in each show's own zone, and no single process zone could
    /// give both. The 24-hour setting acts only on locale-derived formats,
    /// which a fixed format in en_US_POSIX is not.
    @Test func thePhonesZoneChangesNothing() {
        let start = "2027-01-09T21:00:00Z"
        #expect(text(sale(start, zone: "America/New_York"))?.hasPrefix("On sale Sat, Jan 9, 4:00 PM ") == true)
        #expect(text(sale(start, zone: "Asia/Tokyo"))?.hasPrefix("On sale Sun, Jan 10, 6:00 AM ") == true)
    }

    // MARK: - Refresh

    @Test func theLineExpiresAtItsOwnStartAndThereIsNoneWhenNothingIsAhead() {
        #expect(SaleLine.next(sales: both, status: nil, now: now)?.expires == Self.date("2027-01-07T15:00:00Z"))
        #expect(SaleLine.next(sales: both, status: nil, now: Self.date("2027-02-01T00:00:00Z")) == nil)
    }

    @MainActor
    @Test func theClocksNextMomentIsTheSoonestLineAndNilWhenNoneIsAhead() {
        var current = now
        let clock = SaleClock(center: NotificationCenter(), now: { current })
        #expect(clock.nextMoment == nil)
        #expect(clock.sleeper == nil)
        let early = UUID(), late = UUID()
        clock.watch(late, until: now.addingTimeInterval(7200))
        clock.watch(early, until: now.addingTimeInterval(3600))
        #expect(clock.nextMoment == now.addingTimeInterval(3600))
        current = now.addingTimeInterval(3600)
        clock.refresh()
        #expect(clock.nextMoment == now.addingTimeInterval(7200))
        clock.unwatch(late)
        #expect(clock.nextMoment == nil)
        #expect(clock.sleeper == nil)
    }

    @Test func theClockNeverSleepsLongerThanADay() {
        func seconds(_ ahead: TimeInterval) -> TimeInterval {
            SaleClock.sleepSeconds(until: now.addingTimeInterval(ahead), from: now)
        }
        #expect(seconds(3600) == 3600)
        #expect(seconds(-5) == 0)
        #expect(seconds(8000 * 365 * 86_400) == 86_400)
    }

    @MainActor
    @Test func theClockTicksWhenTheMomentPasses() async throws {
        let clock = SaleClock(center: NotificationCenter())
        clock.watch(UUID(), until: Date().addingTimeInterval(0.05))
        let sleeper = try #require(clock.sleeper)
        await sleeper.value
        #expect(clock.tick >= 1)
    }

    @MainActor
    @Test func comingBackToTheFrontRedraws() async throws {
        let center = NotificationCenter()
        var current = now
        let clock = SaleClock(center: center, now: { current })
        clock.watch(UUID(), until: now.addingTimeInterval(3600))
        current = now.addingTimeInterval(7200)
        center.post(name: UIApplication.didBecomeActiveNotification, object: nil)
        for _ in 0..<200 where clock.tick == 0 { try await Task.sleep(for: .milliseconds(5)) }
        #expect(clock.tick == 1)
        #expect(clock.nextMoment == nil)
    }

    // MARK: - Settings

    @Test func theFooterMentionsTheReminderWithOrWithoutAnAddress() {
        for hasEmail in [true, false] {
            let footer = SettingsView.notificationsFooter(hasEmail: hasEmail)
            #expect(footer.contains("reminder before tickets go on sale for shows you saved and artists you get alerts for"))
        }
    }
}
