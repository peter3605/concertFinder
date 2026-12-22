# CF-B43b implementation report

Status: DONE
Summary: The site shows canceled, postponed and rescheduled labels (with "Rescheduled from <day>") and drops ticket buttons on canceled events. Server: one ordered lock for listed and fallback-only keys, `MoveSaves` resolves its target in its transaction, three unused parameters/fields removed.

Files changed:
- web/src/lib/types.ts (changed): `status`, `rescheduled_from` on `Act` and `Event`
- web/src/lib/show-status.ts (new): label text; venue day formatted from its parts, so no time-zone shift; unknown status gives nothing
- web/src/components/event-card.tsx (changed): text badge on the event, else on each act; canceled event shows plain "Event page" links (source-named when several); controls untouched, so save/unsave still works. Feed, saved and discover all render through this card
- internal/db/concerts.go (changed): `lockShown` locks every key of the batch (listed and fallback-only) in one ordered FOR UPDATE; `upsertListed` takes the result
- internal/db/show_status.go (changed): `MoveSaves` calls `ResolveSuperseded` in its transaction, no-op if that is the old key; `MoveCandidates` loses `exceptKey`; `OwedNotice.ArtistRef` removed
- internal/concerts/moved.go, internal/jobs/workers.go (changed): `RowOf` loses `now`; unused `now` removed
- internal/db/upsert_crossing_test.go (new): two crossing upserts, 60 rounds; move onto a replaced row lands on the live one; move that resolves to the old key changes nothing (saves, superseded_by, generation)
- internal/concerts/*_test.go, internal/jobs/*_test.go (changed): callers of `RowOf`

Done when:
- Statuses, mixed event, rescheduled_from, unknown status on feed/saved/discover: met by reading event-card.tsx and show-status.ts (no site test runner); label is text in a badge
- Canceled event has no ticket button: met by reading (links branch on `event.status === 'canceled'`); mixed event has no event status, so buttons stay
- Crossing upserts: TestUpsertConcertsCrossingBatchesDoNotDeadlock
- Move onto replaced row / old key: TestMoveSavesResolvesItsTargetInsideTheTransaction
- Leftovers gone; full run passes: scripts/test.sh

Checks: scripts/test.sh: 922 passed, 0 failed, 1 skipped, last line "== all checks passed" (final full run). Two earlier full runs failed with 921 passed, 1 failed, last line "== checks failed at: go test": TestScanCachedConcerts, which reads the shared database's `tm:` cache rows and was not touched here (my new tests use testdb.Isolated). It passed alone and in the next full run; I take it for a flake in the shared database, not proven. Narrowed run of the two new tests: 2 passed. Site type check (`tsc --noEmit`) clean.
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none (no API change)
Tests changed or removed: only the `RowOf` call sites, for the signature; none removed
Deviations from the brief: none. I did not run the crossing test against the old code, so I have not seen it fail there.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- Site: `web/src/components/event-card.tsx` now shows an act's own label when its status differs from the event's; an act matching the event shows none (was: hidden whenever the event had a label).
- `TestScanCachedConcerts` (`internal/db/concert_cache_test.go`) now uses an isolated database. testdb imports db, so the file moved to `package db_test` (dot-import of db, same `testPool` helper as invite_requests_test.go). Assertions unchanged.
Checks: scripts/test.sh: first two runs failed at go vet (missing import, then an import cycle in package db), both fixed; final full run last line "== all checks passed"
Tests changed or removed: TestScanCachedConcerts: isolated DB, package name only
Deviations: none
