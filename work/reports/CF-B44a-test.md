# CF-B44a test report

Status: PASS
Checks: scripts/test.sh: 1130 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not run (the brief names scripts/test.sh only); the implementer reports a pass

Done when:
- Decoding: proven by TestPublicOnSaleIsDecodedOrUnknown, TestPresalesAreDecodedWithoutCodesDescriptionsOrLinks
- Old cached listing is unknown, vote unchanged: proven by TestAListingCachedBeforeSalesIsUnknownAndVotesAsBefore,
  TestSalesAreOmittedFromTheCachedBlobWhenEmpty
- Merging: proven by the four TestMerge* tests in sales_test.go; each tries every order and every split into two
  partial merges
- Storage: proven by TestStoredOnSaleFollowsTheNewestListing (reads the column and the body at each step)
- Cached feed and generation: proven by TestACachedFeedShowsAChangedOnSaleAtTheNextRead,
  TestShowGenerationMovesWhenKnownSalesChange
- `sales` in feed, saved, cities, discover, absent when none: proven by TestFeedSavedAndDiscoverCarrySales,
  TestCitiesFeedCarriesSales. Fixtures: TestGoldenFixtures; the diff touches show-status.json only, one event
- Keys: proven by TestSalesAreNotPartOfTheKeys
- 0038 and the previous upsert: proven by TestOnSaleMigrationAndThePreviousReleasesUpsert. I compared its two SQL
  statements with HEAD's internal/db/concerts.go: verbatim
- Full scripts/test.sh: passed, before and after my tests

Tests added:
- internal/concerts/sales_test.go: event sales from stored rows are the same in every act order (live, canceled and
  postponed acts); a changed presale alone moves the generation; a fallback answer keeps presales and does not move it
- internal/ticketmaster/sales_test.go: `sales` null, and null members inside it

Failures: none

Beyond the brief (found by reading, not run):
- Low, matters for CF-B44b: after a rollback to the previous release without the down migration, its upserts rewrite
  the body without `sales` but leave `on_sale_at`. After rolling forward, column and body disagree until that show's
  next accepted listing, so a reminder could use an old time.
- Very low: a Ticketmaster listing with no event ID goes through the fallback insert, so a new row could hold `sales`
  in the body with a null `on_sale_at`. Ticketmaster events have always had IDs.
Notes: none
