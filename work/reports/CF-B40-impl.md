# CF-B40 implementation report

Status: DONE
Summary: Songkick is removed end to end: client, chain tier, per-scan gate, ledger source, caps, config, env, prompt, log fields. Stored-link items stay. Migration 0032 deletes the `songkick` counters. Pages and docs updated; two CF-B38 comments fixed.

Files changed:
- internal/fallback/songkick.go, songkick_test.go, songkick_gate_test.go (deleted): the client and its tests
- internal/concerts/fallback_state.go (deleted): per-scan gate had no other user
- internal/fallback/fallback.go: no Tier A, no `Songkick` field; comments fixed in doc.go, http.go, geocache.go
- internal/concerts/search.go: gate wiring and `songkick_unauthorized` removed; summary still logged every scan
- internal/rate/ledger.go: `SourceSongkick`, Caps fields/switches, `AllSources` entry removed; `PrimaryExhausted` comment rewritten
- internal/config/config.go, cmd/server/main.go, .env.example, scripts/set-secrets.sh: key and both caps removed; `songkick` log attrs gone (quotaAttrs derives from sources)
- internal/concerts/types.go: constant and priority kept, commented retired
- migrations/0032_remove_songkick.{up,down}.sql (new); migrations/0031 comment only
- internal/db/remove_songkick_migration_test.go, internal/fallback/chain_test.go, tests in config_test.go, dedup_test.go, fallback_state_test.go (new tests)
- web/src/pages/privacy.tsx, terms.tsx; CLAUDE.md, docs/design.md, aws-deploy.md, launch-runbook.md, ios-app-plan.md
- Comments only: billing.go, dedup.go, genres.go, jobs/workers.go, ticketmaster/events.go and its test, picks_scan_test.go (also drops the removed Caps fields), invite_requests_test.go

Done when:
- grep: remaining hits in non-test code are `SourceSongkick` + priority + retired comment (types.go), `songkick.com` host (bravesearch.go), label (email/render.go, web/src/lib/types.ts), email golden (digest_preview.{txt,html}), `ledger.go:525` history comment, `main.go:361` history comment. Tests: ledger_test (made-up secondary only), dedup_test, render_test, config_test, chain_test, migration test, fallback_state_test (asserts the field is absent).
- Small artist via the chain: `TestChainFindsASmallArtistWithoutSongkick` (fake resolver stands in for MusicBrainz, TLS test server serves JSON-LD, `rate_ledger` has no non-ticketmaster row, Stats lists only ticketmaster)
- Link sort: `TestRetiredSongkickLinksStillSortBetweenTicketmasterAndUnknown`; label by existing render test and golden (unchanged)
- Migration: `TestRemoveSongkickMigrationDeletesOnlySongkickCounters`
- Leftover env: `TestLeftoverSongkickSettingsChangeNothing`
- Summary logged with nothing to escalate: `TestFallbackSummaryLoggedWithNothingToEscalate`
- TM refusal incomplete: existing tests, plus `TestPrimaryExhaustedIgnoresASecondarySource` keeps the TM half
- Docs and pages: done; full run below

Checks: scripts/test.sh: 837 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: 0032_remove_songkick: deletes `songkick` rows from rate_ledger and rate_ledger_account; down is a no-op `SELECT 1` with the reason (daily counters)
Golden files regenerated: none
Tests changed or removed: the brief's list was followed. Removed: TestSongkick* (songkick_test, gate tests, TestSongkickUserAgent, TestSongkickHonoursHTTPDateRetryAfter), TestSourceGate, TestFallbackSummaryReportsSongkickUnauthorized (replaced by the always-logged test). Changed: TestCapsLookup, TestAccountCapLookup, TestReservationsAnyExhausted (made-up source), TestPrimaryExhaustedIgnoresSongkick renamed ...ASecondarySource, TestTakeNOnUnlimitedAndNil, TestPackageUserAgentDefaultsAgree. In the renamed test I dropped the `AnyExhausted` assertion: it loops `AllSources`, so it cannot see a made-up source (brief allows dropping AllSources-looping assertions).
Deviations from the brief: none
Questions for the orchestrator: none. After merge, Peter deletes the SSM parameter `SONGKICK_API_KEY` (and, if present, the two Songkick cap parameters).

## Fix round 1

- CLAUDE.md: removed `SONGKICK_API_KEY` from the Phase 2 variable list.
- internal/concerts/billing.go: comment now reads "JSON-LD carries no ordered lineup either".
- internal/concerts/fallback_state_test.go: renamed `TestFallbackSummaryLoggedWithNothingToEscalate` to `TestFallbackSummaryCarriesEveryField`, comment corrected to point at `TestFallbackSummaryLoggedWhenNoArtistIsEligible`.
- Checks: scripts/test.sh, last line "== all checks passed"
