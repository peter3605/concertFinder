# CF-B44a implementation report

Status: DONE
Summary: the public on-sale and presales are decoded, merged with the status votes, stored (`on_sale_at`, body `sales`)
and served as `Event.sales`. No Ticketmaster call or setting added.

Files changed:
- internal/ticketmaster/events.go (changed): `PublicStart`, `Presales`, `Timezone`; `sales_test.go` (new)
- internal/concerts/sales.go (new): `Sales` type and the one merge rule; `sales_test.go` (new)
- internal/concerts/{types,search,events,moved}.go (changed): votes carry sales; `Concert`/`Event.sales`; `RowOf`
- internal/db/concerts.go (changed): column, fallback keeps body and column, generation rule; `on_sale_test.go` (new)
- internal/http/golden_contract_test.go, show-status.json fixture (changed); internal/http/on_sale_test.go (new)
- migrations/0038_on_sale.{up,down}.sql (new); CLAUDE.md, docs/design.md (changed)

Done when:
- Decoding: TestPublicOnSaleIsDecodedOrUnknown, TestPresalesAreDecodedWithoutCodesDescriptionsOrLinks, TestSalesAreOmittedFromTheCachedBlobWhenEmpty
- Old listing unknown, vote unchanged: TestAListingCachedBeforeSalesIsUnknownAndVotesAsBefore
- Merging (every order, and merged merges): TestMergeTakesTheEarliestPublicStart, TestMergeKeepsTheNewestCopyOfOneEventsSales, TestMergeLeavesCanceledListingsOutOfTheOnSale, TestMergeUnionsSortsAndCutsPresales, TestEventSalesMergeOverItsActs
- Storage: TestStoredOnSaleFollowsTheNewestListing
- Cache: TestACachedFeedShowsAChangedOnSaleAtTheNextRead, TestShowGenerationMovesWhenKnownSalesChange
- API and fixtures: TestFeedSavedAndDiscoverCarrySales, TestCitiesFeedCarriesSales, TestDiscoverCarriesSales, TestGoldenFixtures
- Keys: TestSalesAreNotPartOfTheKeys
- 0038 and previous upsert: TestOnSaleMigrationAndThePreviousReleasesUpsert
- Full run: below

Checks: scripts/test.sh: 1126 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: 243 tests passed, last line "== ios checks passed" (a fixture changed)
Migrations: 0038_on_sale: `concerts.on_sale_at` and a partial index; down drops both
Golden files regenerated: show-status.json only: `sales` added to its one normal event
Tests changed or removed: golden_contract_test.go: `goldenShowStatus` gains `sales` on one event
Deviations from the brief: none. Choices where the spec is silent: two answers about one event ID at the same instant
with the same status settle by a fixed ordering of their sales; if the listing with the earliest public start has no
timezone, the first presale's is used. No Swift decoding test (the app is CF-B44d).
Note: a first-learned on-sale does not bump the generation, so a cached feed shows it from that person's next snapshot.
Questions for the orchestrator: none
