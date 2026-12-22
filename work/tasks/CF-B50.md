# CF-B50: Stop a running scan writing Spotify data back after a disconnect

Story: https://app.notion.com/p/43e074d920fe81cfa4d3e59ec834b25f
Depends on: CF-B49 (done)
Checks: scripts/test.sh

## Goal
Once `DisconnectSpotify` commits, nothing derived from Spotify that it deleted comes back, and no digest is built from it. Today a scan or a
profile refresh already under way can write it back: home is still the person's place, so CF-B49's check lets it through. Found by reading.

## Context to read
- `CLAUDE.md`: "There are two account-lifecycle endpoints", "Extra cities (CF-B47 ...)" (its last part, "A scan outlives its city"), "Spotify's
  429 is two answers", and "Artist picks (CF-30)" (its last part, on a revoked connection).
- `internal/db/concert_snapshots.go`: `lockUserPlaces`, `writeSnapshot`, both writers. `internal/db/users.go`: `HasSpotifyCredential`,
  `DisconnectSpotify`, `UpdateRefreshToken`. `internal/db/affinity.go`. `internal/affinity/service.go`: `Compute`, `LoadOrCompute`.
  `internal/auth/access.go`: `AccessTokenFor`.
- `internal/jobs/workers.go`: `ScanConcertsWorker.Work`, `targetsFor`, `waitForSpotifyQuota`, `persistScanResults`, `RefreshAffinityWorker`,
  `SendDigestWorker.digest`.
- Patterns for the tests: `internal/db/snapshot_guard_test.go`, `snapshot_guard_verify_test.go`, `internal/jobs/removed_city_test.go`,
  `internal/jobs/affinity_quota_test.go`.

## What to build
"Connected" means `db.User.HasSpotifyCredential`'s rule: a Spotify identity and a non-empty credential.

1. **`DisconnectSpotify`** takes CF-B49's lock (`lockUserPlaces`) as its first statement. An unknown user is still `ErrNoRows`. Update that
   helper's comment, which names who takes it.
2. **Show lists.** Both snapshot writers are told whether the scan used the Spotify profile, as a required argument or field that no caller
   can leave out unnoticed. If it did, and the account is not connected as read under the lock, they write nothing and report false, as for
   a place that is gone. A scan that used no profile artists writes as today, connected or not.
3. **The scan.** `targetsFor` reports whether profile artists went into the scan; that reaches the writer. The Spotify quota wait always
   counts as using the profile. A skipped write ends the scan exactly as CF-B49's does (no alerts, baselines, retry or snooze; nil), and the
   log line must be true for both reasons. The next scan rebuilds from picks.
4. **The stored profile.** `SaveAffinityProfile` takes the same lock and writes nothing when the account is not connected. Without this the
   deleted profile comes back for up to 24 hours: the digest reads its reason lines from it, and the next scans would use it and then be
   skipped by (2) instead of rebuilding from picks. `Compute` then returns `auth.ErrSpotifyDisconnected`, not the artists, so a scan with
   picks carries on with picks only, through the branch `targetsFor` already has. `RefreshAffinityWorker` ends quietly on it.
5. **The credential.** `UpdateRefreshToken` never writes over a zeroed credential, or a token refresh under way reconnects the account
   behind the person's back. `AccessTokenFor` then returns `ErrSpotifyDisconnected` and caches nothing. Signing in again stores its
   credential another way and is unaffected.
6. **A digest under way.** Just before the send, where canceled shows are asked about again, read the account again: if it was connected
   when the digest started and is not now, send nothing, record nothing and return nil. An account already disconnected at the start,
   whose list is built from picks, is mailed as today.
7. **Docs.** `CLAUDE.md`: two or three sentences where `DisconnectSpotify` is described (the lock, what is skipped, that a new write of
   Spotify-derived data must do the same). `docs/specs/cities.md`, "A snapshot is written only for a current place": one sentence.
   Update `DisconnectSpotify`'s own comment.

## Out of scope
Saves, subscriptions, picks and what they hold (kept on purpose), alert baselines; the alert jobs; clients, routes, store or privacy text;
any migration; anything already stored in production.

## Done when
- [ ] Reproduced first: the disconnect-before-save test fails without the guard (give the failure line in the report).
- [ ] The race in both orders for the show list, made certain by holding the lock in a test transaction, not by sleeping: with a disconnect
  uncommitted, the write waits and then writes nothing; with a first-ever write uncommitted, the disconnect waits and then removes it.
- [ ] The same, disconnect first, for the stored profile and for the rotated credential.
- [ ] Through `ScanConcertsWorker.Work`: an account disconnected mid-scan is left with no snapshot, alert jobs or baselines, and Work returns nil,
  also when the scan is incomplete. With picks, the next scan writes a list whose `artist_refs` hold only `tm:` IDs.
- [ ] A disconnected account's picks-only scan, and one that was already running when it disconnected, still save.
- [ ] A connected account's scan saves as before; one that disconnected and signed in again saves too.
- [ ] The quota wait for a disconnected account writes no row and does not snooze.
- [ ] The digest: after a disconnect during a scan, `SendDigestWorker` sends nothing; after the picks-only rebuild it sends a mail with no Spotify
  artist ID, profile-only artist or profile reason line; a disconnect between its reads and the send stops it, with nothing recorded as sent.
- [ ] Docs updated as above.
- [ ] A full `scripts/test.sh` ends with `== all checks passed`.

## After merge (Peter)
None.

## Tests this task may change or remove
Setup only: calls follow changed signatures, and a test that stores a profile, a rotated credential or a profile-based list may first give
its user a Spotify identity and credential. No assertion is changed, weakened or removed. If one has to be, report BLOCKED.

## Invariants
CFI-1 and CFI-2 (the point), CFI-4 (quota still released, no extra calls), CFI-5, CFI-6 (nothing new logged), CFI-7, CFI-10 (no migration),
CFI-11 (nothing to set).
