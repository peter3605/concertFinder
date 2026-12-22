# CF-B47a: More than one city: storage, routes, nightly scans, digest, send lock, janitor

Story: https://www.notion.so/438074d920fe81cab3e9ef95ff3a7fa3 (part 1 of 4)
Checks: scripts/test.sh

## Goal
An account without Spotify can keep two cities besides home, and everything that runs at night covers them.

## Context to read
- `docs/specs/cities.md` (all but "Feed" and "Clients", which are later tasks) and `docs/decisions/0003-extra-cities-without-spotify.md`.
- `internal/http/location.go` (copy its validation, geocoding, rounding and visit cap), `internal/http/limits.go`,
  `internal/db/user_locations.go`, `internal/db/janitor.go`, `internal/jobs/workers.go` (`LocationKey`, `FanoutScanConcertsWorker`,
  `SendDigestWorker`, `JanitorWorker`, `sendAndRecord`), `internal/jobs/push.go`, `internal/db/picks*.go` (cap inside the insert),
  `internal/http/golden_contract_test.go`, `cmd/server/main.go` (routes).
- `CLAUDE.md`: the sent ledger, the location cap, per-user caps. `docs/invariants.md`: CFI-3, 4, 5, 7, 10, 11.

## What to build
- Migration 0035 `user_cities` and its `db` functions; `db.MaxExtraCities = 2`; `citiesAvailable`.
- `GET`/`POST /api/me/cities`, `DELETE /api/me/cities/{id}` as specified, mounted beside `/me/location`.
- Fanout, digest, janitor as specified. The send lock for email (both triggers, through `sendAndRecord`) and push.
- Golden `cities-list.json` through `TestGoldenFixtures`.
- `CLAUDE.md`: a short constraint paragraph on extra cities (who, the cost reason, the send lock, the janitor trap). `docs/conventions.md`: next migration 0036.

## Out of scope
`GET /me/concerts` and refresh (CF-B47b), clients, privacy text.

## Done when
- [ ] Routes: each status in the spec, including 403 for a Spotify account (connected and disconnected), 409 at three, the visit
  cap's 429, 404 for another user's city, label rules, and two concurrent adds at one free place give one 201 and one 409.
- [ ] Deleting a city deletes its snapshot; deleting the account deletes its cities.
- [ ] Fanout enqueues home plus each city for an account without Spotify, home only for a Spotify account that has cities rows.
- [ ] Digest: a show in two cities' snapshots is listed once; a city with no snapshot is skipped; a Spotify account's cities are ignored.
- [ ] Two concurrent instant-notify jobs (and two push jobs) holding the same key send it once and record it once.
- [ ] The janitor keeps an old snapshot of a current city and prunes one of a deleted city or a Spotify account's city.
- [ ] Existing responses unchanged: existing goldens unchanged.
- [ ] A full `scripts/test.sh` passes.

## After merge (Peter)
None for this part (the migration is additive; nothing changes until a client adds a city).

## Tests this task may change or remove
None.

## Invariants
CFI-3 (additive API), CFI-4 (no new Ticketmaster call except ordinary scans), CFI-5, CFI-7 (once per channel), CFI-10, CFI-11.

## Changes
- Fix round 1 (`work/reports/CF-B47a-test.md`): record the visit inside `AddUserCity`'s transaction, after the cap count and
  before the insert, so a refused add (racing or not) spends nothing; the tester's race test must pass unchanged. Also:
  `main.go` warns at startup when `DB_MAX_CONNS` is too small for the send lock (each waiting send holds a connection; say
  the number and why), and CLAUDE.md's cost line counts genre picks (up to ~15 calls per city) as well.
