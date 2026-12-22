# CF-B47b: More than one city: the feed and refresh across cities

Story: https://www.notion.so/438074d920fe81cab3e9ef95ff3a7fa3 (part 2 of 4)
Depends on: CF-B47a (done)
Checks: scripts/test.sh, scripts/ios-test.sh (fixtures only)

## Goal
The feed can cover every city at once, or one at a time, and a show in range of two cities appears once.

## Context to read
- `docs/specs/cities.md`, "Feed" (and the rest for context). `work/reports/CF-B47a-review.md`, "For the orchestrator" and "Should fix".
- `internal/http/concerts.go` (read, stale rule, enqueue, `SnapshotCache`, facets, refresh, `refreshRefusal`),
  `internal/db/user_cities.go`, `internal/jobs/workers.go` (`SendDigestWorker`'s union), `internal/http/golden_contract_test.go`.
- `CLAUDE.md`: SWR read pattern, facets, event grouping, artist refs overlay. `docs/invariants.md`: CFI-3, CFI-5.

## What to build
- `cities=all` and `city=<home|id>` on `GET /me/concerts` and `POST /me/concerts/refresh`, exactly as the spec says. Without them,
  byte-for-byte today's response.
- A `db.GetUserCity(user, id)` that finds only the user's own city; one helper from a city to `concerts.Location`, used by the
  places that now spell it out; one shared function for the union of snapshots used by both the feed and the digest, so they
  cannot disagree about which artist a show carries.
- Golden `cities-feed.json` (a `cities=all` feed with one show in two cities, and one city refreshing).
- From the CF-B47a review: reject control characters in a city label (and the geocoder's name) with 400; one constant for the
  worker count, used by both the River config and the `DB_MAX_CONNS` warning.

## Out of scope
Clients.

## Done when
- [ ] Without the parameters, every existing golden and handler test is unchanged.
- [ ] `cities=all`: union, one event for a show in two cities with both `city_ids`, facets equal to what a click returns,
  per-city stale and enqueue, top-level `refreshing`, `complete`, `retry_after` as specified; a Spotify account gets home only.
- [ ] `city=`: home, a city, 404 for unknown or another user's.
- [ ] Refresh with each parameter: 202 when any city is enqueued, 429 with the soonest lift and its reason when none.
- [ ] Artist refs: the overlay still applies per viewer across a union (a show in two snapshots carries this viewer's ref).
- [ ] The digest uses the shared union and its tests are unchanged.
- [ ] A city label with a control character is a 400.
- [ ] Full `scripts/test.sh` passes; `scripts/ios-test.sh` passes with the new fixture in place.

## After merge (Peter)
None for this part.

## Tests this task may change or remove
None.

## Invariants
CFI-3 (additive), CFI-5 (one viewer's refs only).

## Changes
- Fix round 1 (`work/reports/CF-B47b-test.md` "Beyond the brief", `work/reports/CF-B47b-review.md`):
  1. The union read's cache key must change whenever any selected city's snapshot does: key on every city's location key and
     `computed_at` (and the generation). Test: one city rewritten with a `computed_at` at or below another's reaches `cities=all`.
  2. `selectCities` fails closed when the full user is not in context: home only.
  3. The golden `cities-feed.json`: Chicago gets an older `computed_at` and keeps `refreshing: true`; top-level `computed_at` is
     that older time. Regenerate the fixture; the iOS decode test stays.
  4. A geocoder name with control characters: 502 like any other unusable geocoder answer, not a 400 about the user's label.
