# CF-B44d implementation report

Status: DONE
Summary: Feed, saved, discover and detail say when tickets next go on sale, in the venue's zone, until that moment passes.
The notifications footer mentions the reminder, with or without an email address. Not looked at on screen.

Files changed (under ios/):
- ConcertFinder/Core/Models/OnSale.swift (new): `Sales` (decoding never throws) and `SaleLine.next(sales:status:now:)`
- ConcertFinder/Features/Feed/SaleLineText.swift (new): the line, and one app-wide `SaleClock` (one one-shot sleep, plus on becoming active)
- ConcertFinder/Core/Models/Models.swift (changed): optional `Event.sales`
- EventCard.swift, SavedView.swift, EventDetailView.swift (changed): the line under the date, inside the combined VoiceOver element
- ConcertFinder/Features/Settings/SettingsView.swift (changed): footer text, as `notificationsFooter(hasEmail:)`
- ConcertFinder/Core/Storage/SnapshotCache.swift (changed): `init(filename:)` so a test can round-trip without the shared file
- ConcertFinderTests/OnSaleTests.swift (new)

Done when (all in OnSaleTests):
- Decoding and disk feed: `theFixtureDecodes`, `absentNullAndWrongTypesDecodeWithNoLine`, `oneBadMemberDoesNotLoseTheRest`, `anEventRoundTripsThroughTheDiskFeed`
- Which sale: `theEarliestLaterStartThenTheNextThenNothing`, `thePublicSaleWinsATie`, `aPresaleWithoutANameIsAPresale`
- Status: `canceledAndPostponedSayNothing`, `aStatusOnlyAnotherListKnowsHidesTheLine`
- Zone: `theVenuesZone`, `aMissingOrUnknownZoneReadsUTC`, `anotherYearThereAddsTheYear`, `thePhonesZoneChangesNothing`
  (the 24-hour setting cannot be toggled in a test; the format is fixed in en_US_POSIX)
- Refresh: `theLineExpiresAtItsOwnStartAndThereIsNoneWhenNothingIsAhead`, `theClocksNextMomentIsTheSoonestLineAndNilWhenNoneIsAhead`,
  `theClockTicksWhenTheMomentPasses`, `comingBackToTheFrontRedraws`
- Existing tests unchanged, full run passes: below

Checks: scripts/test.sh: not needed
        scripts/ios-test.sh: full run, 258 tests passed, last line "== ios checks passed"
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: the footer's first sentence with an address now reads "... artists you follow here and shows you saved.",
because "only artists you follow" would contradict the reminder for saved shows.
Questions for the orchestrator: none
