# CF-B44d review report

Verdict: PASS
Summary: Does what the brief asks, on all four surfaces, with the site's rules and words. One pure function, one shared one-shot clock,
decoding that cannot fail the feed. No unreported deviation. One should-fix, in a test.
Read only: I ran no scripts. Test results are from the tester's report and `.loop/ios-test.log`.

The time zone test (`thePhonesZoneChangesNothing`): **it cannot make another suite fail as the project runs today, slow runner or not.**
- The generated scheme has `parallelizable = "NO"` for both test targets, and `ios.yml` and `scripts/ios-test.sh` pass no flag that
  changes it. The log of the full run agrees: unit suites start and finish one after another (even during the 4 s window test nothing
  else starts), except `InviteRequestWireTests`, which is nested in `SessionLifecycleTests`. The tester's note that other suites run in
  parallel is not right for this setup.
- The test has no `await`, and `defer` restores the zone before the next test starts.
- It would become a real race if parallel testing were turned on: `FeedSectionsTests.eventsInsideASectionRunSoonestFirst` builds noon
  dates and reads the day back through `Calendar.current`; on a UTC runner, a switch to Auckland in between moves each day by one.

Findings:
- [Should fix] ios/ConcertFinderTests/OnSaleTests.swift:158: the test changes process-wide state for no extra proof, and is safe only
  because of an XcodeGen default nobody has written down. `theVenuesZone` expects New York, Los Angeles and Phoenix times in one process,
  so it already fails if the phone's zone leaks in, whatever that zone is. Fix: delete the `NSTimeZone.default` lines and the loop. Keep
  the test's name and assert, for "America/New_York" and "Asia/Tokyo", the exact text of `2027-01-09T21:00:00Z` up to the zone name
  ("Sat, Jan 9, 4:00 PM" and "Sun, Jan 10, 6:00 AM"); one process zone cannot satisfy both. Reword the comment to say so.
- [Note] ios/ConcertFinderTests/OnSaleScreenTests.swift:77: the likelier one to fail on a slow runner. The line must be drawn and
  registered within 4 real seconds, and the wait for `nextMoment` gives up after about 1 s (100 x 10 ms). It waits on conditions, so it
  is within the conventions. If touched, use a moment 8 s ahead, 500 rounds in the first wait and 1000 in the second.
- [Note] ios/ConcertFinder/Features/Feed/SaleLineText.swift:53: the sleep has no upper limit, where the site caps its timer. I did not
  check how `Task.sleep` treats a delay of centuries (a placeholder year such as 9999; the server only drops years before 2000). If it
  returned at once, `refresh` would loop. `min(delay, 86_400)` rules it out: an early wake finds nothing due and sleeps again.
- [Note] ios/ConcertFinder/Features/Settings/SettingsView.swift:169: "We only notify you about artists you follow here and shows you
  saved" is a reasonable, reported change. "Only" was already loose, since the weekly digest also lists genre and Spotify matches.
- [Note] The feed and saved cards use their own list's status; only the detail settles it across lists. That is how the status badge
  already works, and what the brief asks.

Invariants checked: CFI-1, CFI-2 (Ticketmaster text only; the widget file is untouched), CFI-3 (`sales` optional both ways, old disk
feeds decode), CFI-7 (words only, nothing sent), CFI-8 (no key touched), CFI-12 (no network in the new tests). All hold.
For the orchestrator: `docs/checklists/after-merge.md` covers this line on the site only. Add one item for the app: the card, saved and
detail line on a phone with 24-hour time on, and once with VoiceOver. Neither was checked by a test or by eye.
