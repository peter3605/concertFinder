# CF-B40 test report

Status: FAIL (two wrong lines of documentation; the code behaves as the brief says)
Checks: scripts/test.sh: 840 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Done when:
- grep finds only stored-link items: checked by my own grep. Besides those: "retired/removed" comments (types.go, ledger.go:525, main.go:361) and tests. `fallback_state_test.go` names the old log field to assert it is gone
- Small artist via MusicBrainz and JSON-LD, no other ledger row: proven by `TestSearchFindsASmallArtistThroughMusicBrainz` (added); `TestChainFindsASmallArtistWithoutSongkick` uses a fake resolver
- Link order: proven by `TestRetiredSongkickLinksStillSortBetweenTicketmasterAndUnknown`; email label by `render_test.go` and the golden, both unchanged
- Migration deletes only `songkick` rows: proven by `TestRemoveSongkickMigrationDeletesOnlySongkickCounters`
- Leftover key and caps accepted: proven by `TestLeftoverSongkickSettingsChangeNothing`
- Summary with nothing to escalate: proven by `TestFallbackSummaryLoggedWhenNoArtistIsEligible` (added). The implementer's `TestFallbackSummaryLoggedWithNothingToEscalate` does not prove it: its artist escalates (score 3.0, no attraction)
- Ticketmaster refusal is incomplete: proven by `TestPrimaryExhaustedIgnoresASecondarySource`, `TestIsOnlyRateCapped`, and through `Search` by `TestSearchTicketmasterRefusalIsIncomplete` (added)
- Docs and pages: NOT MET, see Failures. `privacy.tsx` and `terms.tsx` checked by reading, typecheck and build

Tests removed or changed, compared with the brief's list: all 9 removals are on it, and every changed test is on it.
Kept rules: unknown source has no cap; secondary refusal is not incomplete and a Ticketmaster one is; `TakeN` on nil allows; User-Agent defaults agree; MusicBrainz date-form Retry-After. All still asserted.
The dropped `AnyExhausted` assertion loops `AllSources`, which the brief allows.

Tests added:
- internal/fallback/chain_test.go: `Search` to the real MusicBrainz client (stubbed transport) to JSON-LD, with exact ledger rows
- internal/concerts/fallback_state_test.go: the summary with eligible 0; a refused Ticketmaster permit through `Search`

Failures:
- CLAUDE.md:1193: still lists `SONGKICK_API_KEY` as a Phase 2 variable. Nothing reads it. Fix: remove it from the list
- internal/concerts/billing.go:20: the comment now reads "because JSON-LD carries an ordered lineup either", the opposite of the truth. Fix: "because JSON-LD carries no ordered lineup either"

Beyond the brief: none
Notes: `TestFallbackSummaryLoggedWithNothingToEscalate` should be renamed (its name and comment are wrong; its field checks are useful). The skipped test is the opt-in viability measurement. An earlier full run, before my last test, also passed (839). No test was seen to fail against broken code: I may not edit non-test code, so that is by reading.

## Fix round 1

Status: PASS
Checks: scripts/test.sh: 840 tests passed, 0 failed, 1 skipped, last line "== all checks passed" (final tree; one earlier full run this round gave the same)

- CLAUDE.md:1193 no longer lists `SONGKICK_API_KEY`: checked by reading. My repeated grep finds only stored-link items, history, the migration and tests
- billing.go:20 now says JSON-LD carries no ordered lineup: checked by reading
- `TestFallbackSummaryCarriesEveryField` is the renamed test, same field checks; no reference to the old name is left in the code. "Nothing to escalate" is still proven by `TestFallbackSummaryLoggedWhenNoArtistIsEligible`
- "Docs and pages updated" is now met; the other items stand as proven above

Tests changed: only the comment above `TestFallbackSummaryLoggedWhenNoArtistIsEligible`, which the rename made wrong.
Failures: none
Beyond the brief: none
Notes: CF-B40-impl.md's "Done when" list above its fix-round section still uses the old test name.
