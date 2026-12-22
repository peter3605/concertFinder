# More than one city (CF-B47)

An account has a **home** city (today's `user_locations` row, unchanged) and up to **two more**. Who may have them:
`docs/decisions/0003-extra-cities-without-spotify.md`; one function, `citiesAvailable(user)`, true when
`spotify_user_id` is empty.

## Storage (migration 0035)
`user_cities`: `id UUID PK DEFAULT gen_random_uuid()`, `user_id` → users ON DELETE CASCADE, `latitude`, `longitude` DOUBLE,
`radius_miles INT`, `label TEXT NOT NULL`, `created_at`. Index on `user_id`. At most `db.MaxExtraCities` (2) per user,
enforced inside the insert (as picks are), under a per-user lock so two adds can't both be the second. Additive; the down
file drops the table.

## API
All under `/api/me`, signed in, `no-store`. Unknown fields ignored. New fields never change existing responses.

- `GET /cities` → `{ "available": bool, "max": 2, "cities": [City] }`, `City = { id, label, latitude, longitude, radius_miles }`,
  oldest first. Listed even when not available, so a client can show and delete them.
- `POST /cities` with `query` or `latitude`+`longitude`, `radius_miles` (required), optional `label` → 201 `City`.
  Validation, geocoding, rounding and errors exactly as `PUT /location`, and it records a visit
  (`RecordLocationVisit`, 429 with `Retry-After` when over). `label`: the geocoder's display name for a query, else the
  trimmed `label` (at most 60 characters), else "<lat>, <lng>". Not available: 403 `{"error":"cities_not_available"}`.
  Full: 409 `{"error":"too_many_cities"}`. Neither spends a visit.
- `DELETE /cities/{id}` → 204; 404 when it is not this user's. Deletes that city's snapshot too.
- `GET`/`PUT /location` are unchanged and mean the home city.

## Feed
`GET /me/concerts` takes `cities=all` or `city=<home|id>`. With neither it is exactly today's home-only response, so builds
that know nothing of cities are unaffected. An unknown or not-this-user's `city` is 404. When cities are not available,
`cities=all` means home only.

- Each selected city is read, judged stale and enqueued **by today's rules, separately** (its own snapshot, `retry_after`,
  `complete`). Concerts are the union of their snapshots' `dedup_keys`, then filtered, faceted and grouped as today, so a show
  in range of two cities is one event and facets count what a click returns.
- Added fields (only when `cities` or `city` is given): `cities: [{ id ("home" or uuid), label?, location, computed_at?,
  refreshing, complete, retry_after? }]` for the cities read, and on each event `city_ids` (which selected cities found it). Top
  level: `refreshing` if any city is, `complete` if all are, `retry_after` the latest of the incomplete cities'. `location` stays
  the home city's.
- Also: top-level `computed_at` is the oldest snapshot read and `genre_horizon` the earliest; `city` wins over `cities`; an
  unknown `cities` value is ignored; `city=<id>` is 404 when cities are not available.
- `POST /me/concerts/refresh` takes the same parameters. Each city is refused or enqueued by today's rules. 202 if any was
  enqueued; else 429 with the soonest lift and that city's reason.

## Scans and jobs
- `ScanConcertsArgs` is unchanged: one scan per (user, location) is already the rule. An extra city's scan is an ordinary scan
  at its coordinates and spends the same per-user and account quota. A scan that runs out ends incomplete with a
  `retry_after`, as today, never as an empty feed.
- **Nightly:** `FanoutScanConcerts` enqueues one job per city an account may use (home, plus extras when available), all spread
  over the same window. `LoginPrewarm` stays home only.
- **Digest:** reads every usable city's snapshot and takes the union of their keys, deduplicated, in date order; a missing one
  is skipped. Everything after that is today's code.
- **Alerts and push:** a show two city scans find is sent once per channel. The final unsent filter, the send and the record
  run under a per-(user, channel) lock, so two jobs racing on one key cannot both send it (CFI-7).
- **Janitor:** `pruneStaleSnapshots` keeps every `user_cities` key as well as the home key. Snapshots of a city not usable (a
  Spotify account's) are not kept.
- **A snapshot is written only for a current place (CF-B49).** Every write to `user_concert_snapshots` locks the person's `users` row,
  reads their places, and skips the write unless the key is home's, a city's, or, for someone with no saved home, the server's
  fallback. `DELETE /cities/{id}` takes the same lock first, so a scan under way or queued cannot write a removed city's list back.
  A scan whose write is skipped ends quietly: no alerts, no baselines, no retry. The same lock and the same skip apply to a
  scan that used the Spotify profile once the account has disconnected (CF-B50).
- `DisconnectSpotify` keeps cities, as it keeps the home location.

## Clients
Shown only when `available` is true.

- **Site:** cities are managed where the home location is set (add by search, radius, delete). The feed asks with
  `cities=all` and shows a choice "All", "<home label or 'Home'>", each city; one city asks with `city=`. Cards in "All" need no
  city label.
- **iOS:** the same in the location screen and the feed. Golden fixtures: `cities-list.json` (GET /cities) and
  `cities-feed.json` (a `cities=all` feed with a show in two cities).

- **Privacy pages** (site and app) say an account may store up to three places. The text is a draft until Peter reads it
  (PLAN, "What people are told").

## Tasks
- **CF-B47a, server:** storage, the three routes, fanout, digest, the send lock, the janitor, goldens for GET /cities.
- **CF-B47b, server:** the feed and refresh parameters, `cities-feed.json`.
- **CF-B47c, site.** **CF-B47d, iOS.**
