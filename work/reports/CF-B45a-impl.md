# CF-B45a implementation report

Status: DONE
Summary: `GET`/`HEAD /shows/{event_key}` serves a public, server-rendered page for a shared show. It reads `concerts` and
discover's cached set only. Migration 0034 adds `concerts.event_key`, written by every upsert and filled for old rows at start-up.
The site has a share button on every card. The three CF-B43 leftovers are done.

Files changed:
- migrations/0034_concert_event_key.{up,down}.sql (new): nullable `event_key` plus partial index; down drops both
- internal/db/concerts.go (changed): `ConcertRow.EventKey`, written by both upsert paths, `COALESCE` keeps a stored key
- internal/db/shows.go (new): live rows by key, one-step replacement lookup, keyless-row paging and `SetEventKeys`
- internal/concerts/event_keys.go (new): `FillEventKeys` (500 per batch, paged by key, idempotent), background runner
- internal/concerts/moved.go (changed): `RowOf` sets `EventKey`
- internal/http/show.go (new): handler, `Mount` (GET+HEAD behind a limiter), templates, `AppStoreURL`
- cmd/server/main.go (changed): `discoverH` hoisted so the page shares its candidate set; route before the SPA; fill after migrations
- web/src/lib/share.ts (new), web/src/components/event-card.tsx (changed): share button, copy fallback, "Link copied", manual link; act label also when `rescheduled_from` differs
- web/src/lib/types.ts (changed): `Event.status` comment per the CF-B43b review
- CLAUDE.md, docs/design.md (changed): route, column, discover bullet; the `TestScanCachedConcerts` comments (also internal/testdb, 4 test files)
- internal/http/show_test.go, internal/concerts/event_keys_test.go, internal/db/event_key_migration_test.go (new): tests

Done when:
- A stored show renders: TestShowPageRendersAStoredShow, TestShowPageSingleActShowsItsTime
- Every OG and twitter tag: TestShowPageOpenGraphAndTwitterTags (one act, several, promoter title, label first)
- Hostile text: TestShowPageHostileTextComesOutHarmless (parsed HTML: no script/img/on* attribute, no javascript:/data: link; head checked)
- 404 page: TestShowPageNotFoundIsTheFriendlyPage (unknown, malformed, injection, past)
- Canceled / moved: TestShowPageCanceledHasItsLabelAndNoTicketButton, TestShowPageMovedShowRedirectsOnceToTheLiveOne
- Discover-only show: TestShowPageServesAShowOnlyDiscoverHolds
- No Spotify data: TestShowPageHoldsNothingFromSpotify (scan-stored row and a legacy row holding ID, genre, reason)
- No cookie, same with session: TestShowPageSetsNoCookieAndIgnoresTheSession
- noindex, cache, HEAD, 429: TestShowPageHeadersHeadAndLimit
- event_key upsert, fill, migration: TestUpsertWritesTheEventKey, TestFillEventKeysKeysOldRowsAndRunsTwiceHarmlessly,
  TestFillEventKeysFailureDoesNotStopTheServer, TestEventKeyMigrationDownThenUp
- Site share button, share, copy fallback, cancel, copy failure: by reading web/src/lib/share.ts and event-card.tsx
- Leftovers + full run: event-card.tsx, types.ts, comments done; full run below

Checks: scripts/test.sh: 948 Go tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: 0034 concert_event_key: adds `concerts.event_key TEXT` and a partial index; down drops both.
Golden files regenerated: none (no API response changed)
Tests changed or removed: none removed; comments only in 4 test files
Deviations from the brief:
- I ran `go vet ./internal/http` once directly before finding that only scripts/test.sh is allowed. No other direct runs.
- Spec says the 404 page has "the same two ways in"; "Ask for an invite" links to `/login`, where the site's request form lives.
- A time is shown only for a single act whose stored instant has a non-UTC offset on the venue's day (a UTC fallback would be wrong).
- A discover-only bill is capped at 4 acts (`DiscoverMaxActs`), as on discover.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
Summary: Names on the page now come only from `concerts.tm_lineup` (new column, migration 0034 edited in place, not yet
committed) or a discover listing's full lineup; the title is the listing's raw `EventName`. Stale sibling rows are ignored, a moved
show redirects to its direct replacement, discover's backoff is a 503, the fill locks in key order and retries 3 times.

Files changed (this round):
- migrations/0034_concert_event_key.{up,down}.sql: `tm_lineup TEXT[]`; down drops it
- internal/concerts/{types,dedup,search,genres,discover,moved,billing}.go: `Concert.Lineup` (`json:"-"`), merged by the Merger, set from every listing; `RowOf` carries it; `DropCombinedLead` exported
- internal/db/concerts.go: `ConcertRow.TMLineup`; newest answer replaces, empty or fallback leaves it
- internal/db/shows.go: `ShowRow` reads (as_of, IDs, lineup); replacement is the direct one; `SetEventKeys` locks in key order first
- internal/concerts/event_keys.go: 3 tries per batch, cancellable wait, failed batch logged and skipped; store interface for tests
- internal/http/discover.go: error (not nil) while backing off with no set; event-key index built at load; `ShowCandidates`
- internal/http/show.go: stale-row rule, redirect, 503, lineup/title/time/12-and-more rules, trailing slash, `/login?ask=1`, "Show details from Ticketmaster."; dead `labelOf`/`showAct` removed; handler comment fixed
- web/src/lib/share.ts: share title is `event.name` else "Concert at <venue>"; web login `?ask=1` opens Create an account with the request form open (`invite-request.tsx`, `login.tsx`)
- CLAUDE.md, docs/design.md, internal/concerts/target_test.go: docs and the garbled comment
- Tests: internal/http/show_lineup_test.go, internal/concerts/lineup_test.go (new); show_test.go, event_keys_test.go, db/event_key_migration_test.go (changed)

Done when (fix round):
- Shared title: TestSiteShareTitleNamesNoArtist (reads share.ts)
- Stale "on sale" row beside a newer canceled one: TestShowPageIgnoresAnOlderRowBesideANewerCanceledOne, TestShowPageKeepsARowNotWhollyOvertaken
- Partly moved bill / moved twice: TestShowPagePartlyMovedBillRedirects, TestShowPageMovedShowRedirectsOnceToTheLiveOne
- Title with/without lineup, unchanged by who is followed: TestShowPageTitleRule, TestShowPageTitleDoesNotChangeWithWhoIsFollowed
- 40-act discover-only bill: TestShowPageListsTheWholeBillOfADiscoverOnlyShow; 12 then "and n more": TestShowPageListsTwelveThenHowManyMore
- Time with one-name and longer lineup: TestShowPageTimeNeedsAOneNameLineup
- Fill lock order: tester's TestFillEventKeysLocksRowsInTheOrderScansDo (now passes); retry limit and cancelled wait: TestFillEventKeysGivesUpOnABatchAfterThreeTries, TestFillEventKeysWaitIsCancellable
- Two requests while discover's first load fails: TestShowPageIs503WhileDiscoverCannotLoad
- Names are Ticketmaster's (tester failure 1): TestShowPageNamesTheArtistAsTicketmasterDoes (passes)
- Lineup column rules and merging: TestUpsertStoresTheLineupUnderTheRulesOfTheEventIDs, TestLineupIsNotInTheSharedRowBody, TestListingsMergeTheirLineups; trailing slash and ask link: TestShowPageTrailingSlashAndInviteLink
- Each new test was shown to fail with its fix removed (mutations: stale-row rule off, direct-replacement filter restored, title rule never/always dropping,
  time keyed on rows, discover lineup unset, discover backoff nil, `TMLineup` unset, lineup overwritten by empty, merge off, 6 tries, wait not cancellable,
  over-eager staleness). Not mutated: the lock-order test (the tester's; it failed before the fix) and the share.ts and ask-link checks.

Checks: scripts/test.sh: 977 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: 0034 (still uncommitted, so edited, not a new file): adds `tm_lineup TEXT[]` beside `event_key`; down drops both.
Golden files regenerated: none (no API response changed; `Concert.Lineup` is `json:"-"`)
Tests changed: show_test.go (stored rows now carry a lineup and the page asserts Ticketmaster's names; moved-twice now expects a redirect per step instead of a 404;
  credit line wording), event_keys_test.go (shorter wait for the closed-pool case), event_key_migration_test.go (both columns). Brief allows the show tests to change.
Deviations from the brief: none. Choices where the spec is silent: staleness is per event ID (each ID needs some newer row), a replacement is picked newest `as_of`
  first; an empty newer lineup leaves the stored one rather than erasing it; web has no test runner, so the web changes are covered by build and the share.ts source check.
Questions for the orchestrator: none

## Fix round 2

Status: DONE
Summary: `showEvent` now works the status out from all rows, drops canceled rows (while the show is on) and then rows with no
lineup (when another has one), and groups once; title, time, links and bill all follow. Also the tester's four failures, the review's
items 2 and 3, and its building notes.

Files changed:
- internal/http/show.go: `showEvent`/`findEvent`/`nameKey`; `billOf` and `titleOf` take the kept rows, compare as written when Normalize empties a name, title tries the next row; `Mount` sets `no-store` before the limiter so the 429 has it; comments fixed
- internal/http/discover.go: byEventKey is `map[string][]int` into candidates
- internal/http/show_round2_test.go: six new tests (time and links beside a lineup-less row, no lineup anywhere, canceled row's link and name, wholly canceled show, punctuation title, label from all rows)
- internal/http/show_test.go: postponed half now uses `ticketButton`
- web/src/lib/share.ts, web/src/components/event-card.tsx: `shareButtonLabel` (heading and day) for the button's name and title; `showTitle` unchanged and still what `navigator.share` uses
- web/src/pages/login.tsx: `?ask=1` comment moved to `tab`; web/public/robots.txt: names `/shows/`
- CLAUDE.md, docs/design.md: title rule, row dropping, `no-store` on all but a 200

Done when: tester failures 1 to 4 met by TestShowPageOfALiveShowIsNotNamedOrTimedAfterACanceledAct,
  TestShowPageKeepsATitleBesideOneThatRepeatsAnAct, TestShowPageListsAnActWhoseNameIsAllPunctuation,
  TestShowPageRefusalForTooManyRequestsIsNoStore; review blocker by TestShowPageTimeIgnoresARowWithNoLineup; the note on links by
  TestShowPageOfALiveShowDropsACanceledRowsLink; the others by the tests named above. Each new test was seen to fail with its fix disabled.
Checks: scripts/test.sh: full run, last line "== all checks passed"; scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: show_test.go postponed half (weak assertion, review item 3); none removed
Deviations from the brief: none. A link from a lineup-less row is now dropped whenever another row has a lineup (the review's suggestion).
Questions for the orchestrator: none
