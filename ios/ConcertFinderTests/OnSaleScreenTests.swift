import Foundation
import SwiftUI
import Testing
import UIKit

@testable import ConcertFinder

/// CF-B44d, added by the tester: the site's words in the other US zones, the
/// line on the card, and the line on an open screen as its moment passes.
@Suite(.serialized)
struct OnSaleScreenTests {
    private static func date(_ s: String) -> Date { ISO8601DateFormatter().date(from: s)! }

    /// Expected values are what `Intl` in en-US prints, which is what the site shows.
    @Test(arguments: [
        ("America/Chicago", "12:00 PM CST", "1:00 PM CDT"),
        ("America/Denver", "11:00 AM MST", "12:00 PM MDT"),
        ("America/Boise", "11:00 AM MST", "12:00 PM MDT"),
        ("America/Detroit", "1:00 PM EST", "2:00 PM EDT"),
        ("America/Indiana/Indianapolis", "1:00 PM EST", "2:00 PM EDT"),
        ("America/Anchorage", "9:00 AM AKST", "10:00 AM AKDT"),
        ("Pacific/Honolulu", "8:00 AM HST", "8:00 AM HST"),
        ("America/Puerto_Rico", "2:00 PM AST", "2:00 PM AST"),
    ])
    func theOtherUSZonesReadAsOnTheSite(zone: String, winter: String, summer: String) {
        let now = Self.date("2027-01-02T12:00:00Z")
        func text(_ start: String) -> String? {
            SaleLine.next(sales: Sales(publicStart: start, timezone: zone), status: nil, now: now)?.text
        }
        #expect(text("2027-01-09T18:00:00Z") == "On sale Sat, Jan 9, \(winter)")
        #expect(text("2027-07-09T18:00:00Z") == "On sale Fri, Jul 9, \(summer)")
    }

    private func event(_ sales: Sales?, status: String? = nil) -> Event {
        var e = Event(eventKey: "e", date: Self.date("2030-03-01T20:00:00Z"), venue: "V", city: "C", state: nil,
                      country: nil, latitude: nil, longitude: nil,
                      acts: [Act(artist: Artist(id: "a", name: "A", genres: nil), dedupKey: "k")], links: [])
        e.sales = sales
        e.status = status
        return e
    }

    @MainActor private func height(_ view: some View) -> CGFloat {
        UIHostingController(rootView: view).sizeThatFits(in: CGSize(width: 360, height: 4000)).height
    }

    /// The card grows by the line when a sale is ahead, and only then.
    @MainActor
    @Test func theCardDrawsTheLineOnlyWithASaleAhead() {
        let ahead = Sales(publicStart: "2099-01-09T15:00:00Z", timezone: "America/New_York")
        let plain = height(EventCard(event: event(nil)))
        #expect(height(EventCard(event: event(ahead))) > plain)
        #expect(height(EventCard(event: event(Sales(publicStart: "2020-01-09T15:00:00Z")))) == plain)
        #expect(height(EventCard(event: event(ahead, status: "canceled")))
                == height(EventCard(event: event(nil, status: "canceled"))))
    }

    /// The wiring end to end: on screen, untouched, the line goes when its
    /// moment passes, and nothing is left to wake for on its account. The view reads the
    /// real clock, so this one takes a few real seconds.
    @MainActor
    @Test func theLineLeavesAnOpenScreenWhenItsMomentPasses() async throws {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let moment = Date().addingTimeInterval(8)
        let host = UIHostingController(rootView: SaleLineText(
            event: event(Sales(publicStart: f.string(from: moment), timezone: "America/New_York"))))
        // Without this the window's insets count as height.
        host.safeAreaRegions = []
        let scene = try #require(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = host
        window.isHidden = false
        defer { window.isHidden = true }
        window.layoutIfNeeded()

        let size = CGSize(width: 360, height: 4000)
        #expect(host.sizeThatFits(in: size).height > 0)
        for _ in 0..<500 where SaleClock.shared.nextMoment == nil { try await Task.sleep(for: .milliseconds(10)) }
        let watched = try #require(SaleClock.shared.nextMoment)
        #expect(abs(watched.timeIntervalSince(moment)) < 0.01)

        for _ in 0..<1000 where host.sizeThatFits(in: size).height > 0 { try await Task.sleep(for: .milliseconds(20)) }
        #expect(host.sizeThatFits(in: size).height == 0)
        #expect(Date() >= moment)
        #expect(SaleClock.shared.nextMoment != watched)
    }
}
