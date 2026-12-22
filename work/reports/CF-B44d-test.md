# CF-B44d test report

Status: PASS (one half-item, the 24-hour setting, is checked by reading and not by a test; see below)
Checks: scripts/test.sh: not needed
        scripts/ios-test.sh: full run, "260 tests passed", last line "== ios checks passed"

Done when (tests in OnSaleTests unless marked; "Screen" is OnSaleScreenTests):
- Decoding and disk feed: proven by `theFixtureDecodes`, `absentNullAndWrongTypesDecodeWithNoLine`, `oneBadMemberDoesNotLoseTheRest`,
  `anEventRoundTripsThroughTheDiskFeed`
- Which sale: proven by `theEarliestLaterStartThenTheNextThenNothing`, `thePublicSaleWinsATie`, `aPresaleWithoutANameIsAPresale`
- Canceled and postponed: proven by `canceledAndPostponedSayNothing`, `aStatusOnlyAnotherListKnowsHidesTheLine`. The second joins
  `labelled` to the function; that the detail screen passes the labelled event is checked by reading `EventDetailView.swift`.
- Zone: proven by `theVenuesZone`, `aMissingOrUnknownZoneReadsUTC`, `anotherYearThereAddsTheYear`, `thePhonesZoneChangesNothing`, and
  Screen `theOtherUSZonesReadAsOnTheSite`
- 24-hour setting: NOT proven by a test; checked by reading `OnSale.swift`. The format is fixed and the locale is `en_US_POSIX`, which
  is Apple's documented way to be immune to it. I tried setting the preference inside the test process, but a control formatter did not
  react, so such a test would prove nothing and I removed it. Worth one look on a phone with 24-hour time on.
- Refresh moment: proven by `theLineExpiresAtItsOwnStartAndThereIsNoneWhenNothingIsAhead`,
  `theClocksNextMomentIsTheSoonestLineAndNilWhenNoneIsAhead`; the wiring by Screen `theLineLeavesAnOpenScreenWhenItsMomentPasses`
- Existing tests unchanged (`git status`: no tracked test file modified); full run passes.
- Also: the footer by `theFooterMentionsTheReminderWithOrWithoutAnAddress`; one shared one-shot sleep, no repeating timer, and the line
  inside the combined VoiceOver element on all three surfaces, by reading. VoiceOver itself and the look were not checked.

Tests added (ios/ConcertFinderTests/OnSaleScreenTests.swift):
- Eight more US zones, winter and summer, against the output of the site's `Intl` format (run in node)
- `EventCard` grows by the line only with a sale ahead, not when it has passed or the show is canceled
- A line in a real window disappears by itself when its moment passes (real clock, about 4 s, because the view reads `Date()`)

Failures: none

Beyond the brief:
- Low: outside the US the words can differ from the site: `Europe/London` in winter is "GMT" here and "GMT+0" there, and a zone sent as
  "GMT" is "GMT" here and "UTC" there. The app is US-only.
Notes:
- `thePhonesZoneChangesNothing` changes the process-wide `NSTimeZone.default` while other suites run in parallel. A test using
  `Calendar.current` (`FeedSectionsTests`) could in principle see it for a few milliseconds. No failure seen in two full runs.
- My first version of the window test failed because it counted the window's safe-area insets as height. That was the test, not the app.
