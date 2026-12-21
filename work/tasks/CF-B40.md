# CF-B40: Remove Songkick as a concert source

Story: https://www.notion.so/438074d920fe815984afe226e2d1cffb
Depends on: none
Checks: scripts/test.sh

## Goal
Nothing calls Songkick any more. It has answered 401 to every production request since 2026-11-25, and
its site says it cannot process new API key applications (read 2026-12-21). Small artists go straight
from Ticketmaster to MusicBrainz and the artist's own site. Links already stored keep working.

## Context to read
- `CLAUDE.md`: "Retiring a source does not retire its stored links", "Bandsintown has been removed",
  "Per-user daily caps must exceed the cost of a cold scan", "Every outbound TM/Songkick call spends
  per-user quota", "Tier B resolves through MusicBrainz".
- `docs/design.md` wherever it names Songkick (§5 fallback, §8 limits, §9 schema, appendix A).
- `migrations/0015_*`: how the last source was removed.
- `internal/fallback/fallback.go`, `internal/fallback/songkick.go`, `internal/concerts/fallback_state.go`,
  `internal/concerts/search.go`, `internal/rate/ledger.go`, `internal/jobs/workers.go`
  (`quotaAttrs`), `internal/config/config.go`, `cmd/server/main.go`.

## What to build
**Goes.** `internal/fallback/songkick.go`; `trySongkick`, the `Songkick` field and its use in `Chain`;
`internal/concerts/fallback_state.go` (the per-scan gate has no other user) and its wiring in
`search.go`; `rate.SourceSongkick`, its place in `AllSources`, and the four Songkick fields and
switches in `rate.Caps`; `SONGKICK_API_KEY`, `RATE_CAP_SONGKICK_PER_USER_DAILY` and
`RATE_CAP_SONGKICK_ACCOUNT_DAILY` in config, `main.go` and `.env.example`; the prompt in
`scripts/set-secrets.sh`; `songkick_unauthorized` in the "fallback summary" log and the `songkick`
attribute in the two `scan_concerts` logs. The other fields of those lines stay, and the summary is
still logged on every scan.

**Migration** `0032_remove_songkick`: delete the `songkick` rows from `rate_ledger` and
`rate_ledger_account`. The down file changes nothing and says why (daily counters). Leave
`concerts.data` alone.

**Stays**, for stored links: the `songkick` source constant and its `sourcePriority` entry in
`internal/concerts/types.go` (comment it as retired, like Bandsintown's), the label in
`internal/email/render.go` and `web/src/lib/types.ts`, the iOS model case, and "songkick.com" in
`bravesearch.go`'s list of hosts that are not an artist's own site.

**Keep working for Ticketmaster**, unchanged: the per-user then account charge, refunds to both
ledgers, `ReserveAccount`, `Stats` before `Release`, and exhaustion meaning a refusal. Keep
`PrimaryExhausted` and rewrite its comment: today it is the same as "Ticketmaster refused", and it
exists so a later secondary source cannot mark a scan incomplete (CF-B30). Leave `AllowN` and `TakeN`
as they are, with their Songkick examples reworded.

**A leftover key.** `SONGKICK_API_KEY` still in the environment is ignored: startup, `config.Validate`
and rendering are unaffected. No warning is needed; Peter deletes the parameter.

**What people read.** `privacy.tsx`: remove Songkick from the third parties. `terms.tsx`: "Ticketmaster,
an artist's official site, or another ticket seller".

**Docs and comments.** Make every present-tense mention true: `CLAUDE.md` (keep the reasoning that
still applies to a future secondary source, briefly, and mark the rest as history), `docs/design.md`,
`docs/aws-deploy.md`, `docs/launch-runbook.md` §3 (only the Ticketmaster key is left to rotate),
`docs/ios-app-plan.md`, and code comments. `docs/production-plan.md` is history: leave it.

**Two leftover comments from CF-B38**: above `TestDeleteUserRemovesOnlyItsOwnInviteRequests` in
`internal/db/invite_requests_test.go`, and in `migrations/0031_invite_requests.up.sql` where it says
which requests account deletion removes. Both should say: those made with the account's confirmed
`email` identity, never `users.email`. 0031 has not been released, so its comment may change; its SQL
may not.

## Out of scope
A replacement source. The Brave code. Any Ticketmaster cap, the fallback budget or concurrency.
`ios/` (its label test is added in CF-B41).

## Done when
- [ ] `grep -rni songkick` over `internal cmd web/src scripts .env.example` finds only the stored-link
  items above, comments that say it is retired, the new migration and tests for stored links. Paste the
  result in the report.
- [ ] A small artist with no Ticketmaster result gets its show from MusicBrainz and JSON-LD, by a test
  that runs the chain with no Songkick tier, and `rate_ledger` gains no row for any other source.
- [ ] A stored concert with a `songkick` link and a Ticketmaster link still sorts Ticketmaster first,
  and Songkick before an unknown source, by test; its email label stays covered by the
  existing render test and golden.
- [ ] The migration deletes only `songkick` rows from both tables and leaves `ticketmaster` rows, by
  test.
- [ ] `config.Load` and `Validate` accept an environment with `SONGKICK_API_KEY` and both old caps set,
  by test.
- [ ] The "fallback summary" line is still logged on a scan with nothing to escalate, by test.
- [ ] A Ticketmaster refusal still makes a scan incomplete, by the existing tests.
- [ ] Docs and pages updated as listed. A full `scripts/test.sh` passes.

## After merge (Peter)
Delete the parameter, after the deploy. The orchestrator lists it.

## Tests this task may change or remove
Removed, because they pin only Songkick's behaviour:
- `internal/fallback/songkick_test.go`: `TestSongkickGetTransportErrorRedactsAPIKey`,
  `TestSongkickGetStatusErrorsRedactAPIKey`.
- `internal/fallback/songkick_gate_test.go`: `TestSongkick401StopsSongkickForTheScan`,
  `TestSongkickWorkingKeyIsNotGated`, `TestSongkickGateDoesNotOutliveTheScan`.
- `internal/fallback/fetch_guard_test.go`: `TestSongkickUserAgent`.
- `internal/fallback/retryafter_test.go`: `TestSongkickHonoursHTTPDateRetryAfter`. The MusicBrainz
  equivalent and the parser's own tests stay.
- `internal/concerts/fallback_state_test.go`: `TestSourceGate`, `TestFallbackSummaryReportsSongkickUnauthorized`.
  Keep its `summaryLine` helper for the always-logged test above.

Changed, keeping the rule each proves:
- `internal/rate/ledger_test.go`: `TestCapsLookup` drops the Songkick lines (keep "an unknown source has
  no cap entry"); `TestReservationsAnyExhausted` and `TestPrimaryExhaustedIgnoresSongkick` use a
  made-up secondary source, and the second is renamed to `TestPrimaryExhaustedIgnoresASecondarySource`.
  Its assertions that loop `AllSources` may go; that a secondary refusal is not incompleteness and a
  Ticketmaster one is must stay.
- `internal/rate/account_test.go`: `TestAccountCapLookup` drops the Songkick lines.
- `internal/rate/taken_test.go`: `TestTakeNOnUnlimitedAndNil` uses Ticketmaster.
- `internal/fallback/fetch_guard_test.go`: `TestPackageUserAgentDefaultsAgree` drops Songkick only.
- Setup or comments only: `picks_scan_test.go`, `config_test.go`, `retryafter_test.go`,
  `ticketmaster/events_test.go`.
Nothing else may be removed or weakened.

## Invariants
- CFI-4: Ticketmaster charging, caps and the meaning of running out do not change.
- CFI-10: the migration only deletes counters; the release before it keeps working, and may write a
  few more `songkick` rows, which the janitor removes at 90 days.
- CFI-11: a leftover variable changes nothing.

## Changes
Fix round 1, from the test report: the `SONGKICK_API_KEY` left in `CLAUDE.md`'s variable list; the reversed
comment in `internal/concerts/billing.go`; and `TestFallbackSummaryLoggedWithNothingToEscalate` renamed
to say what it proves (its artist does escalate), assertions unchanged.
