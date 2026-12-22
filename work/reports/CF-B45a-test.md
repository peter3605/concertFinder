# CF-B45a test report

Status: FAIL
Checks: scripts/test.sh (full, once): 949 passed, 4 failed (2 tests, one with 2 subtests), 1 skipped, last line "== checks failed at: go test".
        It stopped there, so I ran the rest alone: `--web` and `--config`, each "== partial run passed (not a full pass)"
        scripts/ios-test.sh: not needed
Done when:
- Stored show renders; each artist once: proven by TestShowPageRendersAStoredShow, TestShowPageSingleActShowsItsTime
- Open Graph and twitter tags: proven by TestShowPageOpenGraphAndTwitterTags
- Hostile text and link URLs, head and body: proven by TestShowPageHostileTextComesOutHarmless (parses the HTML)
- 404 page: proven by TestShowPageNotFoundIsTheFriendlyPage; registration ahead of the SPA by reading cmd/server/main.go
- Canceled, moved: proven by TestShowPageCanceledHasItsLabelAndNoTicketButton, TestShowPageMovedShowRedirectsOnceToTheLiveOne
- Discover-only show: proven by TestShowPageServesAShowOnlyDiscoverHolds
- No artist ID, genre, reason, "Spotify": those four proven by TestShowPageHoldsNothingFromSpotify; CFI-1 is still broken, failure 1
- No cookie, same with a session: proven by TestShowPageSetsNoCookieAndIgnoresTheSession; the handler reads no session or user table (by reading)
- noindex, cache, HEAD, 429: proven by TestShowPageHeadersHeadAndLimit
- event_key upsert, fill, migration: upsert, fill twice, failure, down/up proven by the implementer's tests; NOT harmless beside a scan, failure 2
- Site share button: checked by reading share.ts, event-card.tsx (used by feed, saved, discover), plus typecheck and build. Look: after-merge.md
- Leftovers: checked by reading. "A full scripts/test.sh passes": NOT MET
Tests added:
- internal/http/show_name_test.go: concerts.Search on a Spotify target against a stub Ticketmaster, stored, then the page fetched
- internal/concerts/event_keys_race_test.go: the fill's lock order (no timing), and that the fill never overwrites a scan's key
Failures:
1. TestShowPageNamesTheArtistAsTicketmasterDoes (CFI-1): expected Ticketmaster's "Kelly Band" / "Machine Kelly Band", got the profile's "kelly band"
   / "mkb". Cause: `tmEventToConcert` stores `Target.Name`, which is Spotify's for a profile artist, and the page prints it (heading, list, og:title).
   Differs in case on a fresh match, and by any amount after a Spotify rename, as resolutions are kept for good. By reading: a show only the
   fallback chain found has no Ticketmaster name at all, so its name is always Spotify's. The row did this before; the public page is new.
   `Artist.Name` feeds DedupKey, so changing it there would break CFI-8; the page needs a separate source for the name.
2. TestFillEventKeysLocksRowsInTheOrderScansDo: expected no later row held while waiting for the first, got 29 (70 in an earlier run).
   Cause: `SetEventKeys` updates in map/join order, while `UpsertConcerts` locks in dedup_key order. An earlier stress version (removed; 60 rounds,
   400 rows, two fills beside one scan upsert) gave 33 deadlocks (40P01): 3 killed the scan's write, 30 a fill. A killed fill does not resume until
   the next start, so old links 404 until then. Fix: lock the batch in key order first.
Beyond the brief:
- Needs a decision (CFI-1, CFI-5): a stored show lists only acts some user's scan matched, not the bill. "Alpha and 2 more" on a 40-act festival
  is what users follow, and with few users close to one person's taste. The key is a plain hash of day, venue and city, so a stranger can
  also test whether a small show is stored. The spec's step 2 asks for this. Ticketmaster's lineup would fix the first part and failure 1's TM case.
- Minor: "Ask for an invite" opens /login on its Sign in tab; the form is on Create an account, only while invites are required.
- Minor: a discover read error answers 404 "isn't listed anymore", not 503. `/shows/<key>/` with a trailing slash falls to the SPA (by reading).
Notes: narrowed runs: the stress run and both new tests failed as above; the other ShowPage and event key tests passed.

## Round 2 (after fix round 1, against the rewritten spec)

Status: FAIL
Checks: scripts/test.sh (full, once, with my tests in): 978 passed, 4 failed, 1 skipped, last line "== checks failed at: go test". It
        stopped there, so I then ran `--web` and `--config` alone: each "== partial run passed (not a full pass)".
        Before it, one narrowed run (`--go ./internal/http -run ShowPage`): 44 passed, the same 4 failed. scripts/ios-test.sh: not needed
Both round 1 failures are fixed: TestShowPageNamesTheArtistAsTicketmasterDoes and TestFillEventKeysLocksRowsInTheOrderScansDo pass.
All 4 failing tests are new, in internal/http/show_round2_test.go. The implementer's tests all pass.

Done when:
- Rendering, OG/twitter tags, hostile text, 404s, canceled, moved (also twice, partly), discover-only, no Spotify data, no cookie, event_key,
  fill, migration: proven by the tests named in the implementation report; I read each. Exceptions: failures 1 to 3.
- "noindex in both places, cache headers, HEAD, and the 429": NOT MET for the 429's cache header, failure 4
- Site share button, `/login?ask=1`, the three leftovers: checked by reading share.ts, event-card.tsx, login.tsx, invite-request.tsx, types.ts and
  the comments, plus typecheck and build. There is no web test runner. Look: after-merge.md
- "A full scripts/test.sh passes": NOT MET
Spec rules also proven: stale rows, lineup column and merging, 12 then "and n more", one-name time, trailing slash, discover backoff 503. By reading:
  route before the SPA and limiter rate (main.go), 302 never to the same key, index built once, seat packages dropped at decode.

Tests added: show_round2_test.go: the 4 below; and a closed database is a plain-text 503 while a malformed key is still a 404 (passes)

Failures (all in internal/http/show.go but the last):
1. TestShowPageOfALiveShowIsNotNamedOrTimedAfterACanceledAct: a canceled "Gone Act" row (7 PM) beside a live "Alpha" (8 PM). Expected title "Alpha at
   Crystal Ballroom" and no 7 PM; got the title "Gone Act" and 7:00 PM as Alpha's time. The preview names an act that is not playing. Cause: `billOf`
   skips canceled rows, `titleOf` and the time do not. The spec states the exclusion only under "Lineup" and its title rule taken alone allows
   this title, so the spec needs the same words for title and time.
2. TestShowPageKeepsATitleBesideOneThatRepeatsAnAct: rows titled "Alpha" (an act) and "Spring Fest". Expected "Spring Fest", got "Alpha and 1 more at ...".
   Spec: a title is "dropped only when it equals a lineup name". Cause: `titleOf` returns "" at the first repeat instead of trying the next
   row. My reading of "the rows' raw EventName"; if only the first row's title was meant, the spec should say so and this test goes.
3. TestShowPageListsAnActWhoseNameIsAllPunctuation: lineup "!!!", "Alpha", "Beta" lists only the last two. Spec: only duplicates are dropped. Cause:
   `billOf` skips a name that `Normalize` empties ("!!!" is a real band). Low impact.
4. TestShowPageRefusalForTooManyRequestsIsNoStore: 429 has no Cache-Control. Spec: "everything else `no-store`"; CLAUDE.md now claims it too. Cause: the
   shared `tooManyRequests` in internal/auth/ratelimit.go does not set it. Low impact.
No invariant found broken.

Beyond the brief (none of these is why it fails):
- Needs a decision, low: a newer listing with no lineup keeps the old names (the implementer disclosed this and tests it). "Newest answer" could mean clear them.
- Low, by reading: on a live show, a canceled row's ticket link still shows as a ticket button; the spec bars it only for a canceled show.
- Minor, by reading: with no promoter title the share button reads "Share Concert at <venue>", so two nights at one venue sound the same.

## Round 3 (after fix round 2, against the spec as amended)

Status: PASS
Checks: scripts/test.sh (full, once, last, with my new tests in): 992 passed, 0 failed, 1 skipped, last line "== all checks passed"
        Before it, two narrowed runs (`--go ./internal/http -run 'ShowPage|SiteShare|ZZProbe'`), both failed: the first did not build (my own typo in
        the new test file); the second had 59 passed and 1 failed, a temporary probe written to fail so it prints the page (see "Beyond"), since deleted.
        scripts/ios-test.sh: not needed
Round 2's four failures and the review's blocker are fixed; their tests are unchanged and pass.

Done when:
- Rendering, tags, hostile text, 404s, canceled, moved, discover-only, no Spotify data, no cookie, event_key, fill, migration: proven by the
  tests named in rounds 1 and 2. noindex, cache headers, HEAD, 429: now met, TestShowPageRefusalForTooManyRequestsIsNoStore.
- Site share button and the three leftovers: by reading, plus typecheck and build. There is no web test runner. Look: after-merge.md.
- "A full scripts/test.sh passes": met.
Spec, rule by rule:
- Stored columns: proven (lineup_test, event_keys_test, event_key_migration_test, event_keys_race_test).
- Whose names: lineup, canceled rows, rows without a lineup, title, neither: proven (show_lineup_test, show_round2_test, show_round3_test).
- Finding the show: 1 to 5, trailing slash and 503s proven. By reading: before the SPA, never to the same key, index built once.
- Page and head: label, time, links, credit, ways in, 404 page: proven. Light and dark, phone: by reading. No script: proven.
- Headers and limit: proven; the rate equals discover's (2/s, burst 20) by reading main.go.
- Share action, site: title has no artist (source check); button name is the card's heading and day, on all three lists; copy, cancel and failure: by reading.
  `/login?ask=1` opens Create an account with the form open, or just the tab with invites off: by reading.

Tests added: internal/http/show_round3_test.go (all pass): lineup order by start then key, duplicates by Normalize, combined lead; link order, and
  a canceled show's several links named by source, none a button; earliest start, and no time for a UTC instant; the Rescheduled label.

Failures: none. No invariant found broken.

Beyond the brief:
- Low, the spec can be read either way: `render` drops rows that started before 00:00 UTC before working out the status. A bill's page can so change
  during its own evening. Probe: a 1 PM "Matinee" row on sale and a canceled 8 PM "Evening" row, one Portland venue. At noon the page is
  "Matinee at Crystal Ballroom"; at 6 PM it is "Evening at Crystal Ballroom", Canceled. The feed drops the same rows, and the spec says "by the
  feed's own rule", but also "status first, from all rows". To settle it: 404 only when every row has passed, else use all rows.
- Low: a newer listing naming nobody keeps the old lineup; the spec now says so. Closed.
Notes: narrowed output is noisy; nothing flaky seen. After round 2 I ran no mutations: that each new test fails without its fix is the implementer's claim.
