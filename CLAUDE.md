# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Repository Status

Phases 1–3 are implemented **and deployed**, serving at `https://concertfinder.app`: Go backend under `/cmd` + `/internal`, React SPA under `/web`, SQL migrations in `/migrations`, native iOS client under `/ios`. Production runs on apps-infra's shared box (see Deployment); the retired old box's Terraform (`/infra`) and its other files were deleted in CF-B29.

```
go build ./...      # backend
go test ./...       # backend tests
go vet ./...
cd web && npm run build
```

The iOS app is a **second client of the same API** — same binary, same handlers, same database, no mobile BFF (`docs/ios-app-plan.md` §1.1). Its `.xcodeproj` is generated, not committed:

```
cd ios && xcodegen generate
xcodebuild test -project ConcertFinder.xcodeproj -scheme ConcertFinder \
  -destination 'platform=iOS Simulator,name=iPhone 17' CODE_SIGNING_ALLOWED=NO
```

Two consequences of having two clients, both of which are cheap now and expensive later: `/api/me/*` responses are **additive-only** — a field rename is a breaking change for builds already on someone's phone — and `/api/site-info` carries `min_ios_build` as the escape hatch when that rule has to be broken.

**`docs/ios-app-plan.md` §0 is the current status of the iOS work and what is left.** Read it before acting on anything else in that document: the body below §0 is the plan as originally written, its tense is aspirational, and most of it is already built. What remains is gated on Spotify and Apple accounts, not on code. One trap it records, still true on the shared box: `scripts/render-env.sh` refuses to render while any `/concertfinder/*` parameter holds the `REPLACE_ME` sentinel, so a placeholder `APNS_P8_KEY` fails the next deploy.

`docs/design.md` remains the authoritative source of truth for architecture decisions, API choices, schema, and phased scope — read it before implementing anything non-trivial. Where this file and the design doc disagree about what the code does *today*, this file wins; the design doc describes intent.

## What ConcertFinder Is

A web app — and, since `/ios`, a native iOS app against the same API — that builds a personalized concert feed from a user's Spotify listening data by fanning out across ticketing APIs for shows by artists the user already engages with. Ticketmaster is the only primary source; the Phase 2 fallback chain (MusicBrainz → official artist site → JSON-LD) is the only secondary. US-only. Phase 1 is single-user local; multi-user AWS deployment is Phase 3.

## Planned Architecture

Three-tier: React+TS+Vite SPA → Go 1.25 API (chi router) → PostgreSQL 16. The Go backend mediates **all** third-party API access; the frontend never contacts Spotify or ticketing APIs directly. Reasons this is non-negotiable: API keys can't live in browser code, Spotify refresh tokens must be encrypted at rest, and concert search is a server-side fan-out with shared caching and rate-limit pooling.

Planned Go layout (see design §2.3):

```
/cmd/{server,worker}    entrypoints
/internal/spotify       Spotify client + affinity scoring
/internal/ticketmaster  TM client
/internal/concerts      aggregation, dedup, scoring
/internal/auth          PKCE, token storage, refresh middleware
/internal/db            sqlc-generated code
/internal/http          handlers, middleware
/migrations             SQL migrations
/web                    React+TS frontend
```

Each external API has its own package with its own types — **do not introduce a shared "models" package**. External schemas drift independently.

## Architectural Constraints That Are Easy to Violate

These come from the design doc and from third-party ToS; getting them wrong has real consequences:

- **No long-term caching of Spotify Content.** Raw listening data (saved tracks, top artists, recently played, etc.) is held in memory only and discarded after profile construction. Only the *derived* affinity profile (artist IDs + scores) is persisted, with a 24-hour TTL. Do not add tables that store raw Spotify response data.
- **No ML training on Spotify data.** This includes embeddings and similarity learning.
- **There are two account-lifecycle endpoints and they are not the same.**
  `DELETE /me/account` is irreversible and cascades everything; `DELETE
  /me/spotify-connection` (`db.DisconnectSpotify`) revokes the Spotify
  credential and the data derived from it while keeping saves, subscriptions,
  location and email preferences, so signing in again restores the account. The
  second exists because App Store Guideline 5.1.1(v) wants a revoke mechanism
  inside the app and deletion was the only one. Two non-obvious things hold it
  together. It **must** delete `user_concert_snapshots`: `FanoutSendDigestWorker`
  selects on `digest_opt_in` and a non-empty email with no session or connection
  check, so a surviving snapshot means a disconnected user keeps getting a
  weekly digest built from the profile they just revoked, silently. And the
  credential is *zeroed*, not NULLed (the column is NOT NULL), which makes
  `AccessTokenFor`'s empty-value check mandatory rather than cosmetic —
  `gcm.Open` **panics** on a wrong-length nonce, so without it the next job for
  that user crashes its goroutine instead of returning
  `auth.ErrSpotifyDisconnected`. Deleting our copy does not revoke the grant at
  Spotify's end; both clients link to spotify.com/account/apps rather than
  implying otherwise. **Deleting is not enough while work is under way
  (CF-B50):** `DisconnectSpotify` takes `lockUserPlaces` first, and afterwards
  the show list of a scan that used the profile, the profile save and a
  rotated credential are all skipped (a digest already composed is not sent).
  A new write of Spotify-derived data must take that lock and check
  `HasSpotifyCredential` under it, or a running job puts the data back.
- **Refresh tokens are AES-256-GCM encrypted at rest** with a per-token nonce. Key comes from the `ENCRYPTION_KEY` env var, which production renders from SSM `/concertfinder/ENCRYPTION_KEY`. Never log or return tokens.
- **Spotify redirect URI is `https://127.0.0.1:3000/api/auth/callback`** for local dev (`https://<domain>/api/auth/callback` in prod) — `http://localhost` is rejected by Spotify as of Nov 2025. The path is not `/callback`: the handler is mounted under `/api/auth`, and a dashboard entry pointing at `/callback` hits the SPA catch-all instead, so login silently completes into a logged-out app.
- **PKCE flow only.** Implicit Grant is deprecated. Authorization Code without PKCE is not used.
- **Ticketmaster artist resolution is two-stage:** resolve name → `attractionId` via `/discovery/v2/attractions.json`, then query events filtered by that attraction ID. Naive keyword search produces false positives (cover bands, tribute acts). Positive resolutions are cached in `artist_resolutions` indefinitely; **negative** ones expire after `concerts.NegativeResolutionTTL` (30d), because resolution needs an exact name match and an artist can sign to TM later — a permanent negative cache silently excludes them forever.
- **Per-user daily caps must exceed the cost of a *cold* scan, which is `spotify.MaxScoredArtists` (200) × `ticketmaster.CallsPerArtistColdScan` (2) = 400.** Ticketmaster resolution is two-stage, so a warm cache costs ~1 call per artist and a first-ever scan costs ~2. A cap below that means a new user can *never* cover their own profile: the scan spends the allowance partway and reports itself incomplete. This has been undersized twice, in the same direction. TM=100 was below even the warm number. TM=250 cleared it and looked generous — and the first real scan died at exactly 250/250 having covered ~125 artists, writing a snapshot with 65 shows and `complete = false`. Neither failure raises an error; both present as a concert list quietly holding a fraction of the shows it should. **Check against the cold cost, not the artist count** — comparing against 200 is precisely what let 250 pass. The TM default is now 700: the 400 cold scan plus ~200 for one same-day location change (a second scan at a new `location_key`, warm, ~1 call per artist) plus headroom. At 500 the scan a new user starts by naming their city got ~100 permits, came back `complete = false` and locked refresh until midnight UTC; `config_test` now asserts the default covers both. `config_test` asserts on TM alone, because only Ticketmaster exhaustion makes a scan incomplete (`rate.Reservations.PrimaryExhausted`, CF-B30). That rule outlives its cause: Songkick was the fallback's first tier with a 100/day cap that a normal scan's ~70 escalations (2 permits each) overran, and until CF-B30 that refusal marked the whole scan `rate_capped` with Ticketmaster under its own cap. Songkick was removed in CF-B40 (it answered 401 from 2026-11-25 and takes no new keys), but a future secondary source must be capped by refusing, with the refusal logged and never counted as incompleteness. `main.go` warns at startup when the TM cap drops below the cold-scan cost. The counterweight is `DefaultCacheTTL` (12h, `CONCERT_CACHE_TTL_HOURS`): it must stay **above** `SNAPSHOT_STALE_AFTER_HOURS` so SWR refreshes are cache-served, and **below** the janitor's 7-day `concert_cache` prune. `internal/config` tests pin all three relationships.
- **Per-user caps multiply; the account ceiling is what the upstream enforces.**
  Ticketmaster's 5000/day is per API key, not per user of ours, so seven users
  at `RATE_CAP_TM_PER_USER_DAILY=700` is nearly the entire allowance and the
  eighth user's scan gets upstream 403s — which arrive looking exactly like artists
  with no shows. `rate_ledger_account` (migration 0017) is a second counter
  keyed `(source, day)` with no `user_id` and no FK, charged in `Reserve` after
  the per-user block and for no more than that block already allowed. An
  overdraw is refunded to **both** ledgers: returning it only to the account
  would leave a user charged for calls they were never granted, draining their
  personal cap on days someone else was busy. `Release` likewise refunds both,
  account first — leaving the shared counter high starves everyone, leaving one
  user's high costs only them. `CheckAndIncrement` checks it too, or it would
  be an unbounded path to the upstream sitting beside the bounded one.
  `RATE_CAP_TM_ACCOUNT_DAILY` defaults to
  5000; unset (0) disables the ceiling and restores the old behaviour exactly.
  Exhaustion reuses the existing `retry_after` path, which is correct because
  the remedy is the same: wait for the UTC day to roll over.
- **Signups are gated on an invite code; logins are not.** `docs/admission-policy.md`
  is the decision and the runbook. The gate fires in `db.UpsertUserWithAdmission`
  only when a callback would **create** a user, which is what grandfathers every
  pre-0021 account and means a returning user never needs a code. Three things
  hold it together. `INVITE_REQUIRED` **defaults to true, including when unset** —
  the opposite of every other flag, because both directions of a wrong default are
  silent and this is the recoverable one: a gate wrongly on is a message to one
  person, while a gate wrongly off spends the shared Ticketmaster allowance and
  presents to everyone as a thinner feed (`main.go` logs the mode at startup in
  both directions, since the operator already has an account and is the last to
  notice either). Redemption and user creation share **one transaction** —
  split apart, redeem-then-insert burns a code and insert-then-redeem admits a
  user for free, both silently. And the `/login` check is deliberately
  **read-only**: most logins are abandoned at Spotify's consent screen, which
  sits between it and `/callback`, so reserving there would let a curious click
  burn somebody's invite. The resulting race — two people passing the pre-check
  on a one-use code — resolves at the redemption, whose guard is in the `WHERE`
  clause rather than a read-then-write. The arithmetic behind all of it: a cold
  scan reserves `artists * 2` = 400 permits, so `RATE_CAP_TM_ACCOUNT_DAILY`
  (5000) is ~12 cold scans/day and the nightly fanout spends one per active user.
  For Spotify sign-ins, the Spotify app's User Management list is a second,
  stricter gate in front of this one. Since Spotify's platform change of
  2026-12-08 (terms apply to existing apps from 2027-01-07) the app is on the
  **Personal** tier: the owner plus up to five others. The **Business** tier
  no longer needs 250k MAU, but needs a registered business, business
  verification (KYB) and Spotify's approval, and is **not being pursued**
  (dated note at the top of `docs/public-path.md`; CF-09 was re-scoped on
  2026-11-08). Growth past the Spotify allowance comes through sign-ins that
  are not Spotify, and this gate is what bounds those.
  **A Spotify signup redeems only a Spotify invite** (`invite_codes.spotify`,
  migration 0030, CF-B33), minted after the operator adds the person to the
  dashboard allowlist; an ordinary code admits email and Apple signups, and a
  Spotify code admits all three. The kind is checked read-only at `/login`
  (`invite_not_spotify`) and again in `UpsertUserWithAdmission` before
  `redeemInviteTx`, so a refusal spends nothing; an unknown code stays
  `invite_invalid`, and a blank one still passes `/login` for returning users.

- **Invite requests (CF-B38) ask for a code; they admit nobody.**
  `POST /api/invite-requests` answers 202 for every well-formed address and
  writes after answering, so neither status nor timing says whether an address
  has an account; with the gate off, for a known email identity, or at
  `db.MaxPendingInviteRequests` (500) it writes nothing, and it never mails or
  logs the address. Approval on `/admin` mints an ordinary single-use code
  (`db.BeginInviteApproval`) under a row lock and a 2-minute lease, **stores it
  on the row before sending**, sends once, then marks the row approved; a failed
  send leaves it pending and the retry reuses the code, and a redeemed code
  means the first mail arrived. Everything is in `docs/specs/invite-requests.md`.
  SMTP errors can quote the recipient, so `redactAddress` strips it before any
  log line. Retention is 90 days unanswered, 30 after a decision, and
  `db.DeleteUser` deletes the requests made with the address of the account's confirmed `email` identity (never `users.email`).

- **Spotify stays at five accounts, and nobody else reaches Spotify (CF-32,
  `docs/public-path.md` §7).** `SPOTIFY_MAX_USERS` (default 5, counting the
  operator's own account; the Personal tier allows the owner plus five, so 6
  would be the ceiling; `0` means no new Spotify accounts, not "unlimited") is checked in `db.UpsertUserWithAdmission`
  on the signup branch only, **before** `redeemInviteTx`, so a refused signup
  spends no code and a returning Spotify user is never refused, even after the
  cap is lowered beneath them. A disconnected account keeps its
  `spotify_user_id` and so keeps its place. The count-then-insert runs under a
  transaction-scoped advisory lock, or two signups racing for the last place
  both count four. The dashboard allowlist remains the real gate; this makes
  the refusal ours, with a message. The other half is that **no Spotify request
  is ever made for an account without a Spotify connection**, and it is
  structural: every `spotify.Client` method takes an access token, the only
  sources of one are the callback's `ExchangeCode` (the Spotify sign-in itself)
  and `TokenService.AccessTokenFor`, and `AccessTokenFor` refuses an empty
  `spotify_user_id` with `ErrSpotifyDisconnected` before touching the network.
  `internal/auth/spotify_gate_test.go` walks the source to keep the call sites
  and token sources to that list, so a new Spotify call fails CI until someone
  has looked at it. On top of that the paths refuse early rather than error:
  `GET /me/artists/search` is a 403 (never a 502) without a connection, the
  nightly `FanoutAffinityRefresh` selects only accounts with
  `db.User.HasSpotifyCredential` (spelled in SQL there) — without it every
  picks- or genre-only account was a failing job per night —
  `RefreshAffinityWorker` no-ops for one that slipped through, and the login
  pre-warm (`jobs.LoginPrewarm`) skips them. Gate on the **identity**, never on
  "has picks": genre-only accounts (CF-31) are a second non-Spotify scan source.

- **Email sign-in (CF-33) consumes on POST only, and says nothing about who
  has an account.** `auth.EmailLogin`; migration 0028; design in
  `docs/public-path.md` §4.2. `POST /api/auth/email/start` answers 202 for
  every well-formed address and does the lookup and send *after* answering,
  so neither status nor latency distinguishes a known address from a stranger
  (an unknown address with no invite is simply not mailed). The link lands on
  `GET /app/auth/email`, which renders a button and consumes nothing — the
  unsubscribe rule again, because mail gateways fetch every URL, and a
  consuming GET would sign the scanner in or burn the link unseen. Only
  hashes are stored (`HashEmailLoginToken`; `db.EmailCodeHash` salts the
  6-digit code with the token hash); tokens are single-use, 15 minutes, five
  code guesses. An unknown address is a signup: the invite rides in the token
  row and is redeemed by `db.ConsumeEmailLoginToken` in the transaction that
  marks the token used and creates the user, so an unclicked link spends
  nothing. Accounts are **never** linked by matching `users.email` — only an
  `email` identity counts, and a signed-in user adds one through
  `POST /api/me/email` + confirm, which is also what replaced the old 400
  "log in again to grant email access" (now 409 `email_required`). The
  consume form POST checks Origin, or a page elsewhere could sign a browser
  into the attacker's account. Limits: the `/api/auth` IP bucket, a tighter
  IP bucket on `start`, 3 per address per hour, and `EMAIL_LOGIN_DAILY_CAP`
  (200) across everyone, because SES reputation is shared with the digests.
  `/app/auth/email` is in apple-app-site-association ahead of any app build
  that handles it, because iOS caches that file.
- **Sign in with Apple (CF-35) verifies the token the client presents and
  revokes on deletion.** `internal/apple`; `auth.AppleLogin`; migration 0029;
  design in `docs/public-path.md` §4.1. Both routes check signature, `iss`,
  `aud`, `exp` and `nonce`, and each accepts only its own audience — the
  Services ID on `POST /api/auth/apple/callback`, the bundle ID
  (`APNS_BUNDLE_ID`) on `POST /api/auth/apple/native` — so a token minted for
  one client cannot sign in through the other. The nonce claim is
  `apple.HashNonce(raw)`; Apple never sees the raw value. The web flow's
  handshake cookie is its **own**, `cf_apple_handshake`, `SameSite=None`,
  scoped to `/api/auth/apple`: requesting name or email makes Apple return by
  a cross-site form POST, and the shared Lax `cf_handshake` would never come
  back. The code is then exchanged for the refresh token, and the exchanged
  token's `sub` must equal the verified one, or a code from someone else's
  authorization would attach their grant to this account. Apple sends the
  name **once**, so it is read and stored on the first authorization, and a
  signup refused for want of an invite has already spent it (onboarding asks;
  removing the app under Apple ID settings resets it). The refresh token is
  kept in `apple_tokens` with the **client ID that obtained it**, because only
  that client can revoke it. `DELETE /me/account` goes through `db.DeleteUser`,
  which moves the token to `apple_revocations` (no FK to `users`, so it
  outlives the account) and inserts `RevokeAppleTokenArgs` with `InsertTx` in
  the same transaction; the worker deletes the row on success or
  `invalid_grant` and retries everything else. The `APPLE_*` set is optional
  and all-or-nothing; a key that will not parse logs an error and leaves the
  routes unmounted rather than stopping the process. The web redirect cannot
  run against a local stack: Apple rejects localhost and IP return URLs.
- **`users.is_admin` is the only authorization tier, and the gate is welded to
  the routes rather than to the call site.** Before migration 0022 there was no
  role, no permission and no `is_admin` anywhere: `auth.RequireUser` was the
  only gate and every signed-in user was exactly equivalent. What sits behind
  the new one is an invite mint, so a route that misses it is not a
  slightly-too-open page — it is an unauthenticated signup path, i.e. the exact
  hole the invite gate above exists to close. That is why `auth.RequireAdmin`
  is installed by `webhttp.AdminHandler.Mount` itself, as its first statement,
  instead of by `main.go`: mounting at the `r.Route` level would already make a
  later route inherit it, but installing it inside the function that registers
  the routes means there is no call site that *could* register one beside them
  without it. `internal/http/admin_gate_test.go` walks the subtree with
  `chi.Walk` and asserts a 403 for a signed-in non-admin on every route it
  finds, so a route added later is covered without anyone remembering to
  extend the test. Three further things hold it together. The flag is read off
  the `db.User` the session join already produced, which makes
  `sessionUserColumns` load-bearing in a way that fails silently — drop
  `is_admin` from that const and nothing errors, every admin request 403s
  forever, and it is indistinguishable from never having been granted the flag
  (`invited_with` is *already* missing from it, so partial population is a live
  precedent, not a hypothetical). `RequireAdmin` fails closed when it is
  mounted outside `RequireUser`, because `FullUserFromContext` returns a zero
  `db.User` and a zero user is not an admin. And the first admin cannot be
  granted through the console — reaching it requires the flag — so
  `-grant-admin` is a mode of the server binary, the same distroless reasoning
  as `-mint-invite`, which stays as the break-glass and is not replaced by any
  of this. The account is named by `spotify_user_id`, never the internal UUID,
  which an operator cannot look up without the database session this replaces;
  `main.go` warns at startup when no admin exists, because "never granted" and
  "page is broken" are both a `403`.
- **The admin surface is web-only and invisible to the API contract.** No
  response anywhere says whether a user is an admin. `/api/me/*` and
  `/api/auth/me` are decoded by iOS builds already on people's phones, so every
  field in them is additive-only forever, and an operator console has no
  business taking out that mortgage. `web/src/pages/admin.tsx` instead asks by
  making the request it wants: `GET /api/admin/invites` renders the console on
  200 and "not yours" on 403, one round trip either way, with no way for the
  client to disagree with the server about who is an admin. The cost, accepted
  deliberately, is that there is no nav link — `/admin` is reached by typing it.
  Admin payloads are `Cache-Control: no-store`: codes are stored and displayed
  in the clear on purpose (migration 0021), but that is an argument about
  blast radius, not a licence to let a shared cache hold them.

- **Every outbound Ticketmaster call spends per-user quota, including attraction resolution.** Quota is taken out per scan as a `rate.Reservations` block on the context (`rate.Allow(ctx, source)`), not one DB round trip per call. A source that runs out returns `errRateCapped`, which **must not** be treated as "no results" — doing so escalates the artist into the far more expensive Phase 2 fallback chain, i.e. spending more because we were trying to spend less. **A call site charges as many permits as it makes requests**: use `rate.AllowN` where one logical lookup is several requests. Songkick's `SearchArtistEvents` (removed, CF-B40) was two (resolve the artist ID, then its calendar) with no cache in between, so charging one permit made its cap mean twice its stated number; Ticketmaster's paginated `SearchEvents` charges one permit per page for the same reason. `TakeN` is all-or-nothing and hands back an over-draw on refusal, so a refused 2-permit take doesn't strand the last permit.
- **Endpoints removed by Spotify (Feb 2026) that are NOT available:** `/recommendations`, `/audio-features`, `/audio-analysis`, `/artists/{id}/related-artists`, `/artists/{id}/top-tracks`, batch `/tracks`. Do not write code that calls these. Affinity is constructed entirely from the user's own explicit signals.
- **`GET /playlists/{id}/items` (Feb 2026 change):** only works for playlists the user owns or collaborates on. Skip merely-followed playlists.
- **Bandsintown has been removed** (migration 0015). Its public API returned an AWS `explicit deny in an identity-based policy` 403 on every request for the whole time it was wired up, and the partnership request went unanswered. Ticketmaster is the sole primary source. Do not re-add a BIT client without first confirming the API actually answers; the previous integration silently contributed nothing while costing a per-artist call and a quota slot.
- **Every negative cache expires; positives don't.** Three lookups cache
  "we asked and there was nothing", and all three have been a silent
  permanent exclusion at some point: `concerts.NegativeResolutionTTL` (30d,
  Ticketmaster attractions), `db.NegativeMBURLTTL` (30d, MusicBrainz
  homepages), `db.negativeGeoTTL` (30d, Nominatim places). The reasoning is
  the same each time — an artist signs to TM later, MusicBrainz is a
  user-edited wiki that gains URL relationships continuously, Nominatim
  misses are often transient — and the failure mode is the same: no error,
  no log, the artist or venue simply never appears again. Positive results
  are kept forever on purpose; re-fetching them spends a 1 req/sec turnstile
  for data that doesn't change. **A TTL enforced only in SQL is not
  enforced**: `MusicBrainzClient` consults a 5000-entry in-process LRU
  *before* the DB, and at 200 artists a scan nothing ever evicts a negative,
  so `mbCacheEntry` carries `resolvedAt` and `GetMBURL` returns the row's
  timestamp rather than letting a promoted negative restart its clock. The
  janitor drops expired negatives from both tables (`PruneExpiredNegativeMBURLs`,
  `PruneExpiredNegativeGeo`); readers already ignore them, so this is about
  rows, not correctness — one accumulates per artist and per city we ever
  failed to resolve. Positives are never pruned.
- **Third-party User-Agents are a contract, not a formality.** MusicBrainz
  403s anonymous traffic and Nominatim's stated remedy for a UA it can't act
  on is a block — a failure that arrives as silence, not an error we raise.
  `main.go` builds one string from `SITE_BASE_URL` + `CONTACT_EMAIL` and hands
  it to both clients. The package-level defaults are last-resort fallbacks;
  the previous one named a GitHub repo that does not exist, which satisfied
  the letter of both policies and none of their purpose.
- **Retiring a source does not retire its stored links.** `concerts.data` blobs keep `"source":"bandsintown"` links until the janitor prunes the events, so `Source` constants and `SOURCE_LABELS` entries outlive their clients. Songkick is the second case (CF-B40): its client, caps and quota rows are gone, its constant, label and priority stay. `concerts.priorityOf` sorts a source missing from `sourcePriority` *last* — a bare map lookup returns 0, which is a higher priority than Ticketmaster's 2, so deleting the entry would promote dead links to the top of every card.
- **The already-sent ledger is keyed by channel, and every read and write must say which.** `user_digest_sent` is `(user_id, dedup_key, channel)` since migration 0016. Before that it had no channel, and the digest and instant-notify shared it *deliberately* — one email per show, whichever path found it first. Push could not join that unchanged: writing those rows suppresses the email, reading them means a user opted into both channels gets exactly one, decided by which worker ran first. **Neither failure raises an error or logs anything.** `db.FilterUnsentDedupKeys` / `RecordDigestSent` / `CountDigestSent` therefore all take a `db.Channel`, and the argument is mandatory precisely so each call site states its intent. Email digest and instant-notify both pass `ChannelEmail` — they are two triggers for one channel and must keep suppressing each other. `ScanConcertsWorker` computes its candidate set **once** and filters per channel; filtering once and fanning out reintroduces the bug exactly. **Every channel now records after the send, never before, and that ordering is the whole of it.** Push went first: `SendPushWorker` used to write the ledger up front — matching what the digest then did — but it merely logged transient APNs errors and returned nil, so the keys were burned and river's retry found them already recorded and sent nothing. `sendRound` now reports which keys actually landed (delivered, or refused for a dead token — that one will never succeed), records only those, and returns an error if anything failed transiently. **Email followed, and the reason it had to is worth keeping.** Both mail workers wrote the ledger before hitting SMTP as a deliberate at-most-once trade, which is defensible while failures are transient and rare. SES in sandbox made them neither: only one verified recipient can receive anything, so for every other user the send was rejected *every night*, the keys were spent, and leaving the sandbox would have recovered nothing because those shows were already marked delivered. The retry is what hid it — the send fails, river retries, `FilterUnsentDedupKeys` excludes the keys just written, the candidate set is empty, and the job logs "nothing new" and **succeeds**. `jobs.sendAndRecord` is now the single ordering both `SendDigestWorker` and `SendInstantNotifyWorker` go through, so the two triggers for the one email channel cannot drift; `EmailMaxAttempts` (3) exists because that change turns retries into real SMTP attempts rather than the silent no-ops they used to be. The reversed trade, in both channels, is that a crash between send and record costs a duplicate rather than a lost message — the milder direction, absorbed by `CollapseID` for push and simply worn for email, because a repeated digest can be noticed and complained about while a missing one cannot. Do **not** try to restore the old ordering for "transient" failures by classifying SMTP errors: SES answers `554 MessageRejected` for an unverified recipient, and telling that apart reliably optimises for the rarer failure. `docs/launch-runbook.md` §12 carries the cleanup for the rows already burned.
- **A show's status is a fact about the event, and a notice about it is owed once, after the send (CF-B43).**
  `concerts.Concert.Status` (`canceled`, `postponed`, `rescheduled`, absent when normal) lives in the shared
  row, because it is true for everyone; `as_of` and Ticketmaster's event IDs live only in columns
  (`json:"-"`) and reach no response. Only Ticketmaster listings vote, most alive wins, after copies of one event ID are
  reduced to the newest (a genre and an artist listing are cached apart), so the merge is order independent;
  `FromCachedTicketmaster` does the same for discover, newest cache row first. An answer with no event ID
  (the fallback's, `ConcertRow.NoListing`) keeps the stored status, IDs, `as_of` and replacement. And the upsert's `WHERE` refuses an older `as_of` — which is also why a **cached
  listing's `as_of` is `concert_cache.fetched_at`, never now**, or a stale blob would overwrite a newer
  row. A canceled show is dropped from digest, alert, push and discover and is **never recorded as sent**
  (re-checked just before sending), so it is announced if it returns to normal. When Ticketmaster moves a
  show to another day the new `dedup_key` arrives with the same event IDs: `concerts.ApplyMoves` marks the
  old row `superseded_by` and `db.MoveSaves` moves saves, keeping `saved_at`, only for the same artist and
  only when every old ID is on the new row and the new answer is later (notice rows go along only for the
  kind the new row is in now); `GetConcertsByDedupKeys` skips a
  superseded row and `SaveConcert`/`UnsaveConcert` follow it. Notices use their own ledger
  (`user_show_notices`), not `user_digest_sent`, which means "announced as new"; `db.ListOwedShowNotices` is
  the one query for the hourly sweep and the send. `SnapshotCache` entries carry `db.ShowGeneration()`, read before the
  rows are, and a read under a newer number misses; it is bumped after the commit of an upsert that really
  changed the status or `superseded_by` of a row that existed (`UpsertConcerts` locks and reads them
  `FOR UPDATE`, compares with `RETURNING`, both statements in one transaction) and when a move is made
  (one process holds the cache), never per scan.
  **What counts as news (CFI-7).** Learning a status is a change only after a Ticketmaster listing that
  *said* the show was normal. Every decoded `ticketmaster.Event` carries `StatusKnown`; a listing cached
  before 0033 has neither it nor a status, so it does not vote and gives its row no `as_of` (null, which
  any listing may fill), and over a row with a null `as_of` a status is stored but `status_changed_at` is
  left alone. Without this the first scans after a deploy announce every old cancellation to everyone who
  saved the show. **A move keeps the time.** When the new row's status equals the old row's it takes the
  old `status_changed_at` (if earlier or null), so moving a show that was already postponed is neither a
  second postponement nor one for someone who saved after it. `MoveSaves` re-checks that the new answer is
  newer in its own `UPDATE`. Merging merged shows keeps their per-event votes, and `ApplyMoves` is one
  candidate lookup per batch. Migration 0033's down file drops the columns, so a rollback
  keeps the older release working on `concerts.data`, whose status key it ignores.
- **An alert announces only what appeared after its channel could have announced it (CF-B42).** The sent
  ledger above cannot say "the person could already see this": turning a bell on for 30 picks would
  announce every listed show, and so would a new city or push switched on months after email. Two tables
  hold it (`docs/decisions/0001-what-an-alert-already-knows.md`, `docs/specs/pick-alerts.md`).
  `user_alert_known` is per channel and **separate from `user_digest_sent`**, because the weekly digest
  shares the `email` channel there and a show marked sent would silently leave the digest.
  `user_alert_baselines` is per artist **and place** (`location_key`, radius included): until it exists,
  `notifyAlerts` notes what a scan finds and announces nothing for that artist, and only a **complete**
  scan writes one. Turning a bell on writes both from the feed the person already has, inside
  `db.SubscribeArtistsWithBaseline`, the one function the single and bulk routes share. **Covered means
  searched in full:** a baseline is written only for a target of a complete scan whose Ticketmaster lookup
  neither failed nor came back partial (`concerts.SearchDeps.Failed` collects those IDs without making the scan
  incomplete, which would be the rescan loop; they are stored in `user_concert_snapshots.failed_artists`), or
  for a non-target, non-pick artist seen only in a genre listing. An act alone never covers a **current
  pick**, because genre listings stop at a horizon; a pick counts as covered by a snapshot only if made more
  than `ScanBudget` before it. The step runs for every
  user with a bell, opted in or not, and notes shows for a channel that is off, so a channel switched on
  later starts from now. Any error reading or writing either table announces nothing for that scan: a
  missed alert is milder than thirty wrong ones. A new pick deletes the baseline held for its `tm:` ID.
  A lookup that hit the Ticketmaster client's own timeout failed; only the scan's `ctx.Err()` is not a failure
  (the two errors look alike). A canceled show (CF-B43) is noted as known only while the channel is off or
  the artist has no baseline; otherwise it is neither announced nor noted, so its return is announced. Each
  extra city (CF-B47) is its own place with its own baselines.
- **On-sale times (CF-B44, `docs/specs/on-sale.md`) travel the same path as status.** The public start and presales are in the per-event votes (`concerts.mergeSales`), in `concerts.data.sales` and in `on_sale_at` (0038, always the body's `public_start`), under the same newest-answer guard; a fallback answer keeps both. `ShowGeneration` moves when sales a row already had change or go, not when first learned. A presale's `description` and `url` are never decoded and a name holding "code" or "password" is dropped, because that is where presale codes live. Never an input to `DedupKey` or `EventKey`.
  **Reminders (CF-B44b)** are off unless `ON_SALE_REMINDER_HOURS` is set. The hourly notice sweep asks `db.ListOwedOnSaleReminders` (savers, and alert holders through their own `artist_refs` in a current place only; column and body must agree), and `SendOnSaleReminderWorker` sends and records `user_show_notices` kind `on_sale` after the send. One per `event_key` and channel, so `db.MoveSaves` copies every `on_sale` row of the night to the new key, saver or not. A replaced row counts for its old night only towards shows sharing a Ticketmaster event ID with it, in the query and in the copy, or a moved show silences whatever is booked there next. `db.RecordShowNotices` records an `on_sale` key under its current key too, behind a `FOR SHARE` lock, so a move during the send cannot repeat it. Only the public on-sale is announced, never a presale.
- **APNs routing is per device, and a notification carries its address in two
  halves.** A device token belongs to exactly one APNs environment and the
  other host answers `BadDeviceToken` — which `push.Error.IsUnregistered`
  reports as a dead token, which `SendPushWorker` retires permanently with
  `db.DisableDevice`. So sending to the wrong host does not fail a
  notification, it costs the user every future one, silently. `push.Client`
  therefore holds no host: `Send` derives it from `Notification.Environment`,
  and `jobs.addressedTo` stamps the token and the environment **together**
  from one `db.Device`, returning a copy so nothing survives from the previous
  device. `push.hostFor` refuses an unrecognised or empty environment rather
  than defaulting to production, because the default is precisely the value a
  caller who forgot the field would send. `APNS_ENVIRONMENT` is no longer a
  host selector — it names which environments the `.p8` is **authorized** for
  (`sandbox`, `production`, or both), which is a property of how Apple issued
  the key. `forEnvironment` skips devices outside that set, and skipping is
  deliberately a no-op with a log rather than a write: the device starts
  working the moment the deployment holds a key that covers it. This replaced
  a single-host client where moving to production for TestFlight meant a
  matching entitlement flip, and either half moving alone broke push with
  nothing but `BadDeviceToken` to show for it.
- **DICE.fm is excluded** from any scraping/fallback work; their ToS prohibits automated access.
- **A session token is never stored, only its SHA-256** (migration 0018).
  `sessions.id` used to *be* the credential — the `cf_session` cookie and the
  iOS `Authorization: Bearer` value — so every nightly `pg_dump` in S3 was a
  file of working logins. `id` is now an opaque UUID that other tables
  reference (`mobile_auth_codes.session_id` cascades off it); `token_hash` is
  what authenticates, and `auth.HashSessionToken` is the **only** thing allowed
  to produce it — a second spelling of the hash authenticates nothing, silently.
  Unsalted SHA-256 is correct rather than lazy: the input is 32 bytes of
  `crypto/rand`, so there is no keyspace for a work factor to slow down.
  A **NULL** `token_hash` does double duty and both halves matter: it is what
  makes pre-0018 rows stop resolving (they cannot be backfilled — the token is
  gone), and it is the escrow state for the mobile login. `/api/auth/callback`
  writes the app's row with no hash, so it exists but authenticates nobody, and
  `POST /mobile/exchange` claims it via `db.ClaimSessionToken`, minting the
  token there and returning it exactly once. That is why `mobile_auth_codes`
  never holds a working credential. `CreateSession` must keep `NULLIF($3,'')`:
  an empty string is a *value*, and the second escrowed row would collide on
  the unique index.
- **The location cap bounds a set, not a count.** A scan is keyed by
  `(user, location_key)` and river's uniqueness only collapses jobs sharing
  that key, so one account walking coordinates fills all five worker slots with
  five-minute jobs and starves everyone else's scans, digests and pushes — with
  no error, because each job is individually legitimate. `user_location_visits`
  (migration 0020) is therefore one row per `(user_id, day, location_key)`, not
  a counter: re-entering a location already opened today is `ON CONFLICT DO
  NOTHING` and costs nothing. A counter — a second use of `rate_ledger`, say —
  cannot tell a revisit from a new location, so a commuter toggling between
  home and work would spend the allowance twice every morning and be locked out
  by lunchtime. Count and insert are one statement so two tabs cannot straddle
  the check.
- **Extra cities (CF-B47, `docs/specs/cities.md`, decision 0003) belong to accounts
  without a Spotify identity, and the rule is `db.User.CitiesAvailable`.** Each
  extra city is a full scan at its own location, ~200 Ticketmaster calls for a
  Spotify profile against a 700 cap that already holds a cold scan plus one
  location change; two cities do not fit, and caps are not ours to raise. A
  picks-only account costs at most ~30 calls per city for artist picks and ~15 for genre picks (5 genres × 3 pages). `user_cities` (migration 0035)
  holds at most `db.MaxExtraCities` (2), counted inside `db.AddUserCity` under a
  per-user advisory lock. A Spotify account's rows (connected or not) are listed
  and deletable but never scanned, digested or kept: the fanout, the digest and
  the janitor all skip them. Three things are easy to undo. **The send lock:** two
  cities can find one show in the same minute and enqueue two jobs, and
  "record after send" alone lets the second read the ledger first, so the unsent
  filter, the send and the record run inside `db.WithSendLock` per (user,
  channel) for the digest, instant notify (one email channel) and push, and a new
  sender must too. **The janitor:** `pruneStaleSnapshots` must keep every usable
  city's key or a current city's snapshot ages out at 30 days and the next read
  finds nothing, silently. **Delete:** `db.DeleteUserCity` removes the city's
  snapshot unless home or another city shares the key. **A scan outlives
  its city (CF-B49):** `UpsertConcertSnapshot` and `MarkSnapshotQuotaWait` lock
  the user's row (`FOR NO KEY UPDATE`, as `DeleteUserCity` does) and write only
  for a key that is home's, a city's or, with no saved home, the server
  fallback's; a `ScanConcertsWorker` without its `Fallback` field writes nothing
  for people with no saved location, silently. A scan whose write is skipped
  ends quietly: no alerts, baselines, retry or snooze.

- **The artist-site fetcher follows URLs from a user-editable wiki, so it is
  guarded at the dialer.** MusicBrainz "official homepage" relationships are
  attacker-supplyable, and `fallback.Fetcher` caches what it retrieves.
  `https` only, and `newGuardedTransport` resolves the host and refuses
  loopback/private/link-local/CGNAT/unique-local addresses **in `DialContext`**
  — which is what covers redirects, and which dials the resolved literal so DNS
  rebinding cannot win the gap between check and connect. robots.txt goes
  through the same client. The cost is real and accepted: MusicBrainz lists
  plenty of `http://` homepages, and those artists now fail the fallback rather
  than being fetched.
- **Tier B resolves through MusicBrainz, and nothing may silently replace
  it.** `BRAVE_SEARCH_API_KEY` used to be a *selector*: a non-empty value swapped
  `MusicBrainzClient` for `BraveClient` in `main.go`, on the theory that a
  pasted key means someone wants Brave. It does not — it means someone pasted a
  key once. When the production key began answering `422` to every request,
  `ResolveOfficialURL` returned an error for every artist, `tryOfficialSite` was
  never reached, and Tier B wrote not one `page:` row between 2026-09-02 and
  2026-09-14 while still costing the escalation. `BraveClient` is also the only
  resolver carrying **no pool**, so selecting it bypassed `mb_url_cache`
  altogether — 84 already-resolved homepages, a table the janitor prunes and
  every other path fills, consulted by nobody. The key is now inert and warns at
  startup. What made this survive eleven nightly scans is that **"the chain ran
  and found nothing" and "the chain never ran" were the same observation**:
  both are artists with no shows, no error is raised, and the per-artist
  `url resolve failed` WARN is two hundred lines of noise that says nothing in
  aggregate. `concerts.fallbackStats` is the fix for that half — one
  `fallback summary` line per scan carrying eligible/attempted/produced/skipped,
  logged **unconditionally**, because a summary that only prints when something
  looks wrong would have stayed silent through the whole outage. `eligible > 0`
  with `attempted == 0` is a dead chain; `attempted > 0` with `produced == 0` is
  a normal night.
- **Display "Powered by Spotify"** attribution on any UI surface showing
  Spotify-derived data, **with Spotify's logo** — their guidelines require the
  mark, not just the words. One component per client owns it
  (`SpotifyAttribution` in `ios/Shared/SpotifyAttribution.swift`, compiled by
  the app and the widget extension, each with its own copy of the `SpotifyLogo`
  asset, and `web/src/components/spotify-attribution.tsx`), so a screen added later
  inherits the rules instead of restating them. Four of those rules are load-
  bearing and easy to undo by accident: the **full logo**, not the bare icon
  (the icon alone is only for standing in as an app icon on a home screen); a
  **70px minimum width** for that lockup (the 21px floor quoted for the icon is
  a different measurement); **clear space of half the mark's height**; and the
  **colourway** — green is restricted to black or white backgrounds, and ours
  are grouped-background greys, so the black and white variants are what ship.
  The wordmark may not be recreated or recoloured, which is why the label says
  only "Powered by" (the logo supplies the name) and why the muted look comes
  from picking the right asset rather than tinting one — a `.secondary`
  foreground or a `template` render is a modification of the logo. The email
  digests deliberately keep **text-only** attribution: remote images are
  blocked by default in most mail clients, so an `<img>` there would attribute
  nothing most of the time while the words always land. They show it **only
  to a recipient with a Spotify identity** (`email.Audience.Spotify`, CF-B27):
  a picks- or genre-only account's email carries no Spotify-derived data.
  The widget (CF-B46) shows a Spotify account's artist names only in the medium
  family and only in full colour: a tinted widget recolours images, which would
  recolour the logo, so it falls back to the venue layout with no names.
  The widget file is written only under the session it was read under:
  `WidgetSharing` is a gate (`isOpen`, `generation`), closed at start, opened
  by sign-in and `restore()`, closed and bumped first by sign-out, expiry and
  deletion; Saved reads send nothing while it is closed and apply answers only
  under the generation they were sent under.
- **An optimistic control must read and write the same list, and on iOS that
  list is not always the feed.** `EventDetailView` is pushed from two of them
  — `FeedModel` and `SavedModel` — each holding its own copy of the events,
  and optimism is entirely a property of binding to one model for both halves:
  the model flips the flag before the request and puts it back if the request
  fails, and the screen re-renders off that. Reading a model that does not hold
  the event gets neither half. It held `FeedModel` alone, so a card opened from
  Saved for a show outside the loaded feed — the ordinary case, since the feed
  is a filtered window on one location and a save outlives all of that — fell
  through to the immutable copy the list had pushed, while the write went into
  a list nothing was rendering. The request succeeded, the server agreed, no
  error was raised, and the bookmark sat still through a save that worked *and*
  through one that failed. `EventStores.owner` resolves the owning list once
  and the screen uses that one object for the value and the tap, because
  choosing a store to read and a model to write as two decisions is the same
  bug with more steps. Two consequences. A third list — Discover — joins by
  conforming to `EventStore` and being added to the candidates, not by adding
  another branch. And save state on these screens is a **flag on the act**,
  never membership of a list: `SavedModel` used to spell unsave as removal,
  which cannot drive a detail screen, because deleting the act — and on a
  single-act show the event with it — leaves that screen falling back to the
  pushed copy whose bookmark is still filled. The Saved tab therefore keeps an
  unsaved card until the next `load()`, reading "Not saved", which is also the
  only way an accidental unsave is undoable. **Labels are the other half, and
  they are not the owner's alone** (CF-B43): flags, acts, links and the write
  come from the owner, but a show's status is settled across the lists by
  `EventStores.labelled`. An act's status is the one in the most recently read
  list holding that act (`EventStore.readAt`, the time the request was *sent*,
  set only on success, never by a bookmark tap), where no status means normal
  and not "unknown"; `rescheduled_from` comes from Saved however old that copy
  is; the event's status is worked out again from the acts of every list by the
  server's rule (most alive wins), never copied, because a list can hold fewer
  acts than the night has. A third list must supply `readAt`.
- **`GET /api/discover` is the one concert *API* endpoint a stranger can call
  (the share page below is the one page), and
  what makes that safe is what it cannot do.** It is served entirely from
  `concert_cache` (`db.ScanCachedConcerts` over the `tm:` prefix that
  `concerts.CachePrefixTicketmaster` and `cacheKey` share): no upstream call,
  no rate ledger, no affinity. An unauthenticated endpoint that can reach
  Ticketmaster is a quota drain with a URL, and the account-wide allowance is
  what decides whether signed-in users get a complete feed. Three further
  properties are load-bearing. `FromCachedTicketmaster` decodes
  **location-independently** and `Near` filters per request, because the
  decoded candidate set is a process-wide cache and filtering at decode time
  would hand the second visitor the first visitor's city. Acts carry **no
  artist ID** — the IDs everywhere else in `concerts` are Spotify's, and a
  Ticketmaster attraction ID in that field is a save or subscribe pointed at
  an artist that does not exist. And every failure — an unreadable cache, an
  undecodable payload, an empty area — answers `200` with `events: []`,
  because the caller is the first screen a stranger sees and both clients
  render nothing rather than an error there.
- **`GET`/`HEAD /shows/{event_key}` (CF-B45a) is the public page a shared link
  opens, and it is safe for the same reason: it reads `concerts` and
  discover's cached candidate set and nothing else.** No user table, no
  session, no cookie, no Ticketmaster call (CFI-5); no artist ID, genre, reason
  or Spotify mark (CFI-1, CFI-2). **Whose names it prints is the part to keep.**
  A stored row's artist name is a Spotify user's profile spelling (it stays,
  as part of `DedupKey`, CFI-8), and the rows are only the acts somebody's scan
  matched, so the page never prints one, nor chooses or orders by it. Names come
  from `concerts.tm_lineup` (migration 0034: the Ticketmaster attraction names of
  the listings merged into the row, `Concert.Lineup`, tagged `json:"-"` so it is
  in no row body or response; written with `tm_event_ids` under the same
  newest-answer rule, a fallback-only answer leaves it alone), or for a
  discover-only show from the cached listing's full lineup. The title is the
  first of the rows' `EventName`s that equals no lineup name; with neither a lineup
  nor a title the page says "Concert at <venue>". The status is worked out from
  every row first; then, while the show is on, canceled rows are dropped, and
  then rows without a lineup when another has one, and the event is grouped once
  from what is left, so time, links and title follow. The site's share sheet
  carries the client's `event.name`, else "Concert at <venue>", and no artist. The key is `EventKey`, unchanged (CFI-8);
  `concerts.event_key` is written by every upsert, and rows from before are
  keyed in Go at start-up, in the background, locking in `dedup_key` order as
  scans do, three tries a batch, a failure logged and never stopping the server.
  Rows of one bill come from different scans, so a live row whose event IDs all
  have a newer answer elsewhere is ignored (otherwise "most alive wins" lets an
  old row sell tickets to a canceled show). A malformed key is a 404 without a
  query; a replaced (moved) show redirects one step, to its direct replacement; a
  past show is a 404 by the feed's own day rule; a source that cannot be read,
  discover's backoff included, is a 503, never a 404. A trailing slash works.
  Its own per-address limiter, `noindex` in the header and the markup,
  `no-store` on every answer but a 200. Contract: `docs/specs/share-page.md`.
- **What `/api/discover` cannot do is also why it needs feeding.** Serving it
  from `concert_cache` alone is what makes it safe, and it is what made it
  empty: every other row in that table is written by a signed-in user's scan,
  filtered to that user's artists in that user's city, so the first screen a
  stranger sees rendered nothing until real accounts had scanned real places —
  and an empty section is indistinguishable from a quiet week, on both clients,
  by design. `jobs.SeedDiscoverWorker` closes that with a daily
  `ticketmaster.SearchEventsNear` — the one query in that package that is not
  about a specific artist — per city in `DISCOVER_SEED_CITIES` (default: eight
  dense US markets, New York first because it is the coordinate
  `web/src/pages/discover.tsx` is hardcoded to). Four things hold it together.
  The rows are **ordinary `tm:` rows** under `concerts.DiscoverSeedCacheKey`,
  so `FromCachedTicketmaster` reads them with no special case and the janitor's
  7-day prune expires them like any other — a key outside that prefix would be
  invisible to the view it exists to fill *and* immortal. A **fragment is not
  cached at all** — a refused permit or a failed later page — the same rule
  `loadOrFetchTM` follows and for the same reason: a short listing written here
  is served for the life of the row. A listing cut at its **page cap** is
  different and *is* cached (CF-B23): `SearchEventsNear` is a date-ascending
  prefix capped at `MaxNearPages`, the exception the genre listing already
  makes, and the seed drops rows on the horizon day before writing because
  the discover view reads `tm:` rows without consulting a horizon. Before
  that, New York (37 pages at radius 50) could never complete, so the one city
  `discover.tsx` is hardcoded to spent ten calls a day and wrote nothing. The
  seed radius must **cover** `DiscoverDefaultRadius`, or the edge of every
  seeded city is filtered against events that were never fetched
  (`internal/http/discover_seed_radius_test.go` pins them, since `jobs` cannot
  import `internal/http`). And it charges **`rate.Ledger.ReserveAccount`**, a
  block on `rate_ledger_account` alone: the spend is real against
  Ticketmaster's 5000/day and belongs to no user, `rate_ledger.user_id` is an
  FK into `users` so there is nowhere else to put it, and leaving it uncounted
  would let signed-in users past a ceiling the upstream is already enforcing —
  arriving, as ever, as 403s that look exactly like artists with no shows.
  Unlike `Reserve`, a failed account charge grants **nothing** rather than
  failing open: nobody is waiting on a seed and it runs again tomorrow, so
  skipping a day is the cheaper mistake.
- **The feed's `reason` line reads the affinity profile; it never computes
  one.** `Act.reason` ("You follow them", "#7 in your top artists") comes from
  `spotify.ArtistSignals`, a derived per-signal breakdown persisted in the
  same 24h profile blob as the scores — no raw Spotify Content, nothing new
  stored. The concerts handler calls `affinity.Service.ReasonsFor`, which
  wraps `LoadCached`; calling `LoadOrCompute` there would turn the request the
  frontend polls every 10s into a six-endpoint Spotify fan-out with a 60s
  timeout. A missing or expired profile costs one line on a card, which is the
  correct trade. `reason` is applied per request like `Saved` and
  `Subscribed` and is never persisted in a snapshot, whose lifetime is
  unrelated to the profile's.
- **The shared `concerts` row holds no viewer's artist identity; each viewer's
  comes from their own snapshot and saves.** `dedup_key` is artist *name* +
  venue day + venue + city, so every user whose scan finds a show shares one
  row, and `UpsertConcerts` is last-writer-wins. Until CF-28 each scan wrote
  its artist ID and genres into that row, which was harmless only while every
  writer was a Spotify user: once a manual-picks user exists, whoever scanned
  last decides what both see — a manual user served Spotify-derived fields,
  a Spotify user's bell re-pointed at a `tm:` ID their subscriptions do not
  hold — with no error in either direction. `concerts.EncodeSharedRow` is the
  only encoder for `concerts.data` and drops ID and genres by type
  (`sharedRow` shadows `Concert.Artist`); `user_concert_snapshots.artist_refs`
  and `user_saved_concerts.artist_ref` (migration 0024, the latter copied from
  the user's newest snapshot at save time because a save outlives the feed)
  carry the identity, and `concerts.ApplyArtistRefs` lays it back on read in
  all five readers — feed, saved, digest, instant-notify, push — **before**
  subscribe tagging, reasons, facets and the genre filter, all of which read
  it. A row with no ref for this viewer gets **no** ID, never the row's own:
  falling back reintroduces the leak for exactly the rows that lack a ref.
  A new reader of `concerts.data` must go through the overlay;
  `internal/http/cross_viewer_test.go` drives both write orders through every
  current one. Migration 0025 strips the fields from rows written before 0024,
  and shipped separately, after those readers were live: **never roll back
  past 0024 now** — the binary before it reads identity from exactly those
  fields, so on stripped rows every bell renders off and every alert goes
  unmatched, with no error. Roll back to a commit at or after 0024.
- **Artist picks (CF-30) are searched by attraction ID, and four things about
  that are load-bearing.** `user_artist_picks` holds Ticketmaster attraction
  IDs, capped at `db.MaxArtistPicks` (30) inside the insert. A pick becomes a
  `concerts.Target{ID: "tm:<id>", AttractionID: <id>}`, which skips
  `artist_resolutions` (keyed by Spotify ID) and name resolution, reserves
  **one** permit rather than two (`jobs.scanQuotaFor`), and never escalates to
  the fallback chain — gated on `AttractionID` in `searchOne`, not on a low
  Score, since `MinFallbackScore` is configurable and zero lets a zero score
  through. **A pick's name is Ticketmaster's, never the client's:** it becomes
  `Artist.Name`, which is part of the shared `dedup_key`, so `POST /me/picks`
  accepts only `attraction_id` and takes the name from `picks.Service.Lookup`
  (a recent search result, else one charged by-ID call). **A user with no
  Spotify identity and no picks (artist or genre) must never enqueue:** a missing snapshot reads
  as stale, so the SWR read answers `needs_picks: true` (omitempty, so Spotify
  users' responses and the iOS goldens are unchanged), refresh answers 409, and
  the fanout's query skips them. And `ScanConcertsWorker` only calls the
  affinity service when `SpotifyUserID` is set — a picks-only scan runs with no
  Spotify client at all, and a revoked connection (`ErrSpotifyDisconnected`)
  with picks degrades to picks only, while any *other* affinity error still
  fails the scan rather than persisting a complete snapshot missing the whole
  profile. Tests that run a real scan use `testdb.Isolated`, a database of
  their own, because cached `tm:` rows in the shared database would be seen by
  any test that reads a whole table (`TestScanCachedConcerts` itself uses one).
- **Genre picks (CF-31) are the one cached listing truncated on purpose.**
  `user_genre_picks` holds top-level Ticketmaster Music genres only (capped at
  `db.MaxGenrePicks` = 5; sub-genres measured too sparse to be a feed), and
  `POST /me/genres` accepts an ID only from `picks.GenreCatalog`, storing
  Ticketmaster's name. A listing is fetched `sort=date,asc` and stopped at
  `ticketmaster.MaxGenrePages` (3) — New York jazz is 16 pages — and that cut
  is **cached**, with its `horizon` in `concert_cache.horizon`: the written
  exception to "a truncated fetch is never cached", because a date-sorted
  prefix is correct up to its last day. A cut by a refused permit or a failed
  page is a fragment and is not cached. The horizon is **exclusive** — rows on
  that day may be partial and are dropped — and travels through
  `user_concert_snapshots.genre_horizon` to the feed's `genre_horizon`
  (omitempty), so the feed says "before <day>" rather than implying it holds
  everything. Listings are keyed on `concerts.GenreCell`, the location snapped
  to a 0.25° grid with a 15-mile pad, then filtered back to the user's circle
  with `Near`; without snapping no two users ever share one, since cache keys
  are exact to four decimals. The genre part of a snapshot is capped at
  `concerts.MaxGenreFeedConcerts` (300) on a day boundary, and the digest at
  `email.DigestMaxEvents` (25) events with a link to the feed — only what is
  listed is recorded as sent, so the rest lead the next digest instead of being
  marked delivered by an email that never named them. "Has nothing to scan"
  is decided in three places (`loadPickState`, the fanout query,
  `ScanConcertsWorker.Work`) and all three count genre picks; one that forgets
  tells a genre-only user `needs_picks` forever or never scans them.
  `ticketmaster.IsSeatPackage` drops attractions such as "Club Level Seating"
  at decode time, because a genre listing's acts come from Ticketmaster's
  lineup, not from anything the user chose.
- **AWS portability:** no AWS SDK imports in `/internal`. Secrets come from process env regardless of source (production renders `.env` from SSM at deploy; anything else would be a swap without code changes). Postgres usage avoids provider-specific features — which is what made each database move a config-and-docs change with zero code touched. Email delivery uses SMTP against SES so the app is not coupled to AWS.
- **Postgres is RDS `shared-postgres`, owned by apps-infra** (database and login `concertfinder`; URL in SSM `/concertfinder/DATABASE_URL`). Keep `?sslmode=require` on the URL: `config.Validate` refuses a non-TLS `sslmode` in production. River picks jobs up via LISTEN/NOTIFY, so the URL must be a direct connection, never a transaction-mode pooler such as PgBouncer, which does not support it and does not say so: job pickup silently degrades to the 1s `FetchPollInterval` fallback and leader resignations take ~5s. The app never scales to zero (River polls every second forever), which is why the Neon free plan's compute-hour budget was the binding constraint when this was Neon (history: Neon served production until the 2026-11-09 cutover and was deleted on 2026-11-13).

## Affinity Scoring (design §4.3)

Per-artist score combines six weighted signals — followed (1.0), top artists weighted by time range (0.9 × {short=1.0, medium=0.8, long=0.6}), saved albums (0.7), saved tracks (0.5), recently played (0.4), owned playlists (0.2). Top 200 artists are submitted to concert search. These weights are starting values to be tuned during Phase 1 dogfooding — treat them as adjustable, not load-bearing.

**Hydration is bounded and failure-tolerant, and both halves matter.** Every
paginated source has a page cap (`internal/spotify/sources.go`) because they
otherwise walk a library of any size, 50 rows at a time, sequentially, inside
`affinity.ComputeTimeout` (60s) — 10k saved tracks is 200 round trips from one
source. Past the timeout the profile never computed, and since
`ScanConcertsWorker` computes affinity *before* it searches, that user's feed
stayed empty forever while the SWR poll re-enqueued a scan that could not
succeed. The size of someone's library silently decided whether the product
worked for them. Caps keep the newest rows, which is what the scoring wants
anyway.

`HydrateSources` returns `(Sources, []error)`, not `(Sources, error)`: a
failing source degrades the profile, it does not destroy it. It deliberately
does **not** use `errgroup.WithContext` — a shared cancelling context is
exactly the "first error kills the other five" behavior being avoided. Only a
total wipeout (no signal at all) is fatal, because persisting an empty profile
would cache it for the full 24h TTL. `RefreshAffinityArgs` declares
`InsertOpts` for the same class of reason: river's defaults are 25 attempts and
no uniqueness, so a revoked Spotify grant meant two dozen full six-endpoint
fan-outs. `RefreshAffinityWorker.Timeout` exists because river's default job
timeout is 60s — the *same number* as `ComputeTimeout`, so the two raced.

## SWR read pattern (Phase 3, replaces the old synchronous fan-out)

The "get my concerts" request is now stale-while-revalidate against a
snapshot in `user_concert_snapshots`:

1. Resolve user from session cookie (middleware also stashes the full user
   in ctx so `handleMe` skips a duplicate DB read).
2. Read the snapshot for `(user_id, location_key)`.
3. Apply filters (date, genre, venue, weekday) over the snapshot. There is no
   `saved_only` or `radius` parameter — both were parsed server-side long
   after the last client stopped sending them (saves moved to their own
   endpoint; the radius the user picks is applied upstream at fetch time).
   **Shows that have already happened are dropped first**, at a floor of the
   start of the current UTC day. Nothing else enforces that: snapshots are
   rebuilt every few hours and the janitor keeps past events another 7 days,
   so last night's show used to head a list titled "Upcoming concerts". The
   floor is a day boundary rather than `now()` so a matinee doesn't disappear
   from its own listing mid-afternoon, and it applies to `/me/saved-concerts`
   too — that query sorts by `event_date` ascending, so past saves landed at
   the very top.
   **A facet's count must equal what clicking it returns.** Facets are
   computed after the past-show floor and before the user's own filters —
   counting the raw snapshot would promise cards no view can produce. Every
   filter is matched with the same rule its facet is bucketed by:
   - Genre — exact tag, case-insensitive. Not a substring: a "rock · 12"
     pill that also matched "indie rock" and "post-rock" returned forty.
   - Venue — compared under `concerts.Normalize`, the dedup normalizer, so
     one room spelled "9:30 CLUB" by one feed and "9:30 Club" by another is
     a single facet with a single count. Facets display the commonest raw
     spelling; ties break alphabetically so labels don't flicker between
     requests. Note this is a picker, not a search — normalization maps
     punctuation to a separator, so "930 Club" does not match "9:30 Club".
4. If the snapshot is missing, older than `SNAPSHOT_STALE_AFTER_HOURS`
   (default 6h), **or has `complete = false`**, enqueue a `ScanConcerts`
   river job. Response includes `refreshing: true` and the frontend polls
   every 10s to pick up the new snapshot (bounded — see below).

The actual Ticketmaster + fallback fan-out happens inside `ScanConcertsWorker`
(design §6.1 concurrency lives there, not in the HTTP handler):

- Top-N artists (N=200) with a per-artist goroutine bounded by a **buffered
  semaphore of capacity 10**.
- Each artist queries Ticketmaster, escalating to the fallback chain only
  when TM returns nothing and the artist was not skipped for quota.
- `ScanBudget = 5 * time.Minute` per job. Fallback resolver + venue geocoder
  are rate-limited (MB and Nominatim are both 1 req/sec/IP).
- **The fallback chain gets its own scan-wide deadline**
  (`SearchDeps.FallbackBudget`, `concerts.DefaultFallbackBudget` = 120s, env
  `PHASE2_FALLBACK_BUDGET_SECONDS`; zero means the default, negative disables
  the chain). It was 60s until Bandsintown was removed: a measured 200-artist
  scan logged `artists_not_escalated=34` at that figure, and with Ticketmaster
  as the only primary those artists are simply absent from the feed rather
  than merely missing a third chance. Its lookups are globally serialized at
  1 req/sec, so cost scales with the number of *escalating artists* and
  parallelism buys nothing: a cold 200-artist profile measured ~250s of
  MusicBrainz + ~86s of Nominatim against a 300s `ScanBudget`. The deadline
  is shared by every artist (a per-artist cap × 200 artists is not a cap).
  Running out is logged, **not** treated as incompleteness — flagging it
  would set `complete = false` on nearly every cold scan, which the SWR
  handler reads as permanently stale and turns into a rescan loop.
- **The fallback budget is per-scan, but its resolvers are process-wide.**
  Each of MusicBrainz and Nominatim has one 1 req/sec turnstile shared by
  every scan, so N concurrent scans split that throughput while each still
  holds a full budget: ~55 lookups solo becomes ~11 each at five-way
  concurrency, with no error and no log — small-artist coverage just thins
  as users are added. `SearchDeps.FallbackGate` (`PHASE2_FALLBACK_CONCURRENCY`,
  default 1) admits a bounded number of scans to the fallback; the rest skip
  it and log *why*, distinctly from budget exhaustion. **The gate must be
  one instance for the whole process** — build it outside the `searchDeps`
  closure, since a per-scan gate is a no-op. Skipping is acceptable because
  resolver results persist in `mb_url_cache` / `venue_geo_cache` and scans
  repeat nightly, so coverage accrues across runs.
- Anything enforcing a rate limit must be cancellable. `fallback.rateLimiter`
  uses a capacity-1 channel, not a `sync.Mutex`: `Lock()` is not ctx-aware,
  so 200 artists queueing behind a ~1.1s-per-holder mutex could not be
  released by the scan deadline at all (observed: a 5-minute job running
  978s).
- Merged results are normalized into the shared `concerts` table; the
  snapshot row holds the ordered `dedup_keys` array (migration 0012).

**Partial scans must stay visible.** `concerts.Search` returns an
`*IncompleteError` alongside its partial results when artists were skipped
(budget expired) or a source hit its quota. The worker still persists what
it found — a half-filled page beats an empty one — but writes
`complete = false`, which the SWR handler treats as stale regardless of age,
and returns the error so river retries (`ScanMaxAttempts = 3`). Never
convert that error into a silent success: a truncated scan stamped
`computed_at = now()` looks identical to a complete one and gets trusted for
the full staleness window.

**One scan per (user, location) at a time.** `ScanConcertsArgs.InsertOpts`
declares `ByArgs` + `ByState` uniqueness over every non-terminal state.
Never express this as `ByPeriod`: a scan takes ~60s, so a 30s window lapsed
mid-run and a second scan started underneath the first. Because a scan
reserves the user's entire daily quota block up front, the second got zero
permits, reported `rate_capped`, and overwrote the first one's good snapshot
with `complete = false`. Terminal states stay *out* of `ByState` so a
finished scan doesn't block the next legitimate refresh. Call sites must
pass `nil` insert opts — a non-empty `UniqueOpts` at the call site silently
overrides the args-level policy.

**Quota exhaustion is a wait, not a retry.** A capped scan cannot do better
until the rate ledger's UTC day rolls over, so the worker records
`retry_after` (migration 0014) and returns nil rather than erroring. The SWR
handler refuses to enqueue before that instant and reports
`refreshing: false`. Without both halves, `complete = false` means
"permanently stale", and the 10s poll loop re-enqueues an impossible scan
every 10s for the rest of the day while river separately retries it.
Incompleteness with *skipped artists* still retries normally — that one time
can't fix.

Retry policy: HTTP 429 honors `Retry-After` **clamped to 30s** — clamping
shortens an over-long wait toward 30s, it never falls back to the
sub-second backoff (that turns a soft limit into a ban). Exponential
backoff with jitter only when there is no usable `Retry-After`; 5xx exp
backoff capped at 3 retries; never retry other 4xx.

**Spotify's 429 is two answers, and only one is retried** (design §8.2).
Spotify's Personal tier (platform change 2026-12-08, applying to this app from
**2027-01-07**) has short-burst rate limits *and* an account-level quota shared
across the owner's Personal apps, in endpoint buckets with unpublished numbers;
catalog fetches by ID cost one unit per item. A 429 whose body has
`"reason": "QUOTA_EXCEEDED"` is the quota: `spotify.Client` returns
`spotify.ErrQuotaExceeded` at once, no retry, no sleep, and then refuses every
Spotify call **without sending it** until `Retry-After` (honoured as given,
not clamped — nothing sleeps on it) or `spotify.DefaultQuotaBackoff` (1h)
passes. Retrying a used-up quota only spends more of it. A 429 without a
reason is an ordinary rate limit and keeps the policy above. Callers degrade
rather than fail: `GET /me/artists/search` answers 503 with `Retry-After`,
and `RefreshAffinityWorker` returns `river.JobSnooze` until the window passes
— a snooze, because three failed attempts inside one quota window would
discard a refresh that can succeed later. `ScanConcertsWorker` does the same
when the profile has to be computed (CF-B36): it snoozes, **picks or not**,
rather than scanning picks only as a revoked connection does — a picks-only
snapshot would replace the feed the user has and drop every profile artist
for the window — and `db.MarkSnapshotQuotaWait` puts a `retry_after` on the
snapshot without touching its concerts (or writes an empty `complete = false`
one if there is none). That half is not cosmetic: the snoozed job sits in
`scheduled`, which the scan's uniqueness covers, so without it the read path
answers `refreshing: true` for an hour that the client's bounded poll gives
up on, and a manual refresh dedupes into a sleeping job. `affinity.Service.Compute` leaves a
fresh stored profile untouched when **every** hydration failure was the quota,
because the partial-hydration rule is for sources broken for this user, not
for an allowance that ran out mid-refresh. `fetchPlaylistItemsBounded`
reports the quota for the same reason, where it swallows other per-playlist
errors.

**Spotify concurrency is capped once, in the client.** `spotify.Client`
carries a process-wide semaphore (`SPOTIFY_MAX_CONCURRENCY`, default 4),
taken around each `doGETRetry` attempt (never across a backoff or
`Retry-After` sleep) and around search and `GET /me`; waiting for it respects
ctx. It is in the client because no caller can see the others: one
`HydrateSources` is ~13 requests in flight and river runs five jobs, so the
nightly refresh burst ~60. Both limits depend on there being **one**
`spotify.Client` per process, which `main.go` builds and shares; a second
instance would carry its own semaphore and its own memory of the quota.

**"Usable" means both RFC 9110 §10.2.3 forms**, and the second one is easy
to lose: `Retry-After` is *either* delta-seconds *or* an HTTP-date, and every
client here read only the integer until CF-B2. A date parsed to zero, which
is the same value as an absent header, so the response fell through to the
very sub-second backoff the clamp above exists to prevent — the identical
ban, reached by a different route and with nothing in the logs to tell them
apart. The date form is not exotic: it is what a CDN or proxy in front of an
API emits. Three properties hold the fix together. Parsing is measured
against an explicitly passed `now` rather than calling `time.Now()` inside,
so the date cases are testable as arithmetic. A date **in the past yields
zero, never a negative duration** — negative fires the timer immediately,
hot-looping the limiter that just refused us. And `http.ParseTime` is what
does the work because it accepts all three spellings RFC 9110 requires a
recipient to understand (IMF-fixdate, the obsolete RFC 850 form, asctime),
which hand-rolling one layout would silently narrow. Note HTTP-date carries
whole seconds only, so a date *n* seconds out is really in (*n*−1, *n*] —
tests need margins wider than that truncation or they measure it instead.

The parser is deliberately **duplicated** rather than shared: `retryAfter` in
`internal/ticketmaster` and `internal/spotify`, `parseRetryAfter` in
`internal/fallback` (used by MusicBrainz). Each external API owns its own client, per the no-shared-models
rule, so nothing but a matching set of tests keeps the copies honest — there
is one in each package, and they are meant to stay in step. Clamping stays at
the call site because the ceilings differ: 30s for Ticketmaster and Spotify,
`mbMaxRetryAfter` (15s) for MusicBrainz, whose lookups are
serialized behind a 1 req/sec turnstile inside a scan-wide budget.

Frontend polling is bounded: `MAX_REFRESH_POLLS` caps a refresh at ~10
minutes of 10s polls, and transient fetch errors retry with backoff instead
of killing the loop or replacing already-loaded data with an error screen.

## When scans run

Four triggers, all funnelling into the same `ScanConcerts` job, which river's
args-level uniqueness collapses to one in flight per (user, location):

1. **Login** — `OnLoginSuccess` pre-warms a snapshot, but **only for a user
   who already has a location of their own**. Without that check the pre-warm
   scans `USER_LATITUDE`/`USER_LONGITUDE` — a city the new user has never
   mentioned — for up to `ScanBudget`, reserving a chunk of a daily per-user
   cap sized at roughly one scan; the moment they name a real place the result
   is filed under a different `location_key` and never read. The user waited
   through it to be handed nothing. Both clients ask for a location before the
   first feed, and the SWR read enqueues the scan when the answer arrives.
2. **A stale read** — the SWR handler, per the rules above.
3. **The nightly fanout** — `FanoutScanConcerts`, one job per user with a
   session in the last 14 days, spread across 60min to avoid a thundering herd.
4. **`POST /me/concerts/refresh`** — an explicit user request.

**Scheduled jobs use wall-clock schedules, never `river.PeriodicInterval`.**
River's periodic scheduler keeps in-memory state only and re-anchors every job
to process start, so a 24h interval means "24h after this process booted": the
time of day drifts with each deploy, and — with `RunOnStart: false` — a process
restarting more often than the interval fires the job *never*. Since deploys
restart the server on every push to `main`, a two-deploy day was a day with no
scan, no digest, and no janitor run. `jobs.DailyAt(hour, min)` computes the
next real UTC occurrence instead, which makes restarts harmless and keeps
`RunOnStart: false` correct. Hours come from `DAILY_*_HOUR_UTC`.
`jobs.WeeklyAt(weekday, hour, min)` is the same thing for the one weekly job.

**The digest is weekly (CF-B26): `DIGEST_WEEKDAY` (default `thu`, validated at
startup) at `DAILY_DIGEST_HOUR_UTC`.** The env name keeps "DAILY" because
renaming it is an SSM change, and `render-env.sh` rewrites `.env` from SSM at
every deploy, so a hand-added line would vanish. The worker does not depend
on the cadence: what counts as new comes from the `user_digest_sent` ledger,
not a time window, so moving from daily to weekly neither dropped nor
repeated a show. **Within the 25-event cap, artists the user chose lead.**
The snapshot is ordered by date alone, so `CapDigest` kept the soonest 25
whatever matched them, and in a dense city a genre feed buried every
followed artist's show, week after week. `concerts.ChosenFirst` moves
events with a subscribed, picked or Spotify-profile act ahead of genre-only
ones before the cap. `RenderDigest` then lists them as two sections ("Your
artists", then "In genres you follow"), because its month grouping would
otherwise sort them back into date order. "Chosen" is
`concerts.ViewerMatches`, the same helper that writes the feed's reason line,
so the two cannot disagree. Time-sensitive shows are not delayed by this:
instant alerts for subscribed artists are sent at scan time.

**The digest must trail the scan by `config.MinScanDigestGapHours` (2h).** It
emails whatever snapshot exists, so scheduling it alongside the scan makes
every digest describe the *previous* day's results — silently, since a stale
snapshot is still a valid one. Two hours clears the 60min spread plus
`ScanBudget` and retries. `main.go` warns at startup when the gap is too small;
`ScanDigestGapHours()` is modular so a 23:00 scan with a 01:00 digest reads as
2, not −22.

Deliberately *not* chained off `ScanConcertsWorker` the way instant-notify is:
a scan fires on login, stale reads, and manual refresh, so chaining would email
on all of them, and suppressing that needs a trigger field on
`ScanConcertsArgs` — which changes what `ByArgs` uniqueness hashes and would
stop two scans deduplicating against each other.

**Manual refresh is throttled by `ManualRefreshMinInterval` (15min) measured
from the snapshot's `computed_at`.** River's uniqueness stops two scans running
at once but says nothing about the gap between completed ones, and a scan
spends real quota. The refusal returns 429 with the instant it lifts plus a
reason, so the UI distinguishes "you just refreshed" from "today's allowance is
gone". `retry_after` outranks the interval — a manual click must never bypass
the quota guard, since that scan is guaranteed to come back capped.

## Deduplication (design §6)

```
dedup_key = sha256(normalize(artist) + local_date + normalize(venue) + normalize(city))
normalize = lowercase → strip_punctuation → strip leading "the "/"a "/"an " → collapse whitespace
local_date = the venue's calendar day, "2006-01-02", NOT the UTC day of the instant
```

Records sharing a key merge into one canonical event with multiple ticket links sorted by source priority: artist's official site → Ticketmaster/Live Nation → retired Songkick links still stored → anything unrecognized (see `priorityOf`).

**`local_date` is a string, carried from the source, and never derived from
an instant at key time.** This read `iso_date(dt)` over `date.UTC()` until
CF-B1, and the two ways that broke are the reason the rule is stated this
firmly. Ticketmaster sends `dates.start.dateTime` in UTC, so a 20:00 Pacific
show on the 15th is 03:00Z on the 16th and was filed, grouped, emailed and
pushed under a day it is not on. Worse, a `timeTBA` event has no `dateTime`
at all, so it keyed off `localDate` until TM published a set time — and then
the key *moved*. `dedup_key` is the primary key of `concerts` and half of
`user_saved_concerts`', so a moved key orphans the save silently (migration
0003: "orphan saves are invisible to the user without any proactive
cleanup"), and `user_digest_sent` is keyed on it, so the user is re-notified
about a show they were already told about.

Three things hold the fix together. The day is a **string** because the key
must survive JSONB *and* `TIMESTAMPTZ` unchanged — an offset on a
`time.Time` survives the first and not the second, and a single `.UTC()`
added downstream would reinstate the whole bug with no test failing.
`concerts.LocalDay()` **falls back to the instant's own wall clock**, which
reproduces the key a pre-`LocalDate` row was already stored under, so old
snapshots keep grouping and old saves keep matching instead of every date at
a venue folding into one event. And a timezone that will not load is
**never** allowed to reach the day: the runtime image is distroless, so a
missing zoneinfo would degrade every event at once and only in production —
`localTime`+`dates.timezone` place `Start` on the venue's clock and nothing
else, because losing the wall clock costs display precision while letting it
reach the key costs saves.

The rendering side is the same bug wearing a different hat: the digest and
the push body format a calendar day, and formatting the instant announced
evening shows under tomorrow's date. `Event.LocalDayTime()` exists for that
and is display-only — never key off it.

## Event grouping (multi-artist bills)

Dedup collapses *sources*; grouping collapses *artists*. A festival where
the user's profile matched six artists is six `Concert` rows with the same
date, venue, and city — one night out rendered as most of a screen. The
`/me/concerts` and `/me/saved-concerts` responses therefore return
`events[]`, not `concerts[]`: `concerts.GroupEvents` folds rows sharing

```
event_key = sha256(local_date + normalize(venue) + normalize(city))
```

into one `Event` carrying an `Acts[]` list, with ticket links unioned and
deduped by URL.

- **Grouping happens at assembly time, never in `DedupKey`.** `dedup_key`
  is the primary key of the `concerts` table and half of
  `user_saved_concerts`' primary key, so folding the artist out of it would
  orphan every existing save and erase the per-artist rows the subscribe
  control and genre facets are built on. Storage stays one row per
  (artist, date, venue, city).
- **Saves and subscriptions stay per artist.** Each `Act` carries its own
  `dedup_key`, `saved`, and `subscribed`, and the card renders one
  star + bell pair per act. Subscribing patches that artist across *every*
  event in the list, since an artist can appear on several bills.
- **`event_key` is day-granular on purpose, and it is the venue's day.**
  Acts at one festival have
  different set times, so keying on the full timestamp would split exactly
  the bills this exists to merge — and keying on the *UTC* day did the same
  thing to any festival whose sets straddle local midnight, since a 19:00
  and a 23:30 slot on the west coast land on two different UTC days. The
  cost is that a venue string naming a
  multi-room complex merges genuinely separate shows on the same night;
  that is the accepted trade, because the alternative loses every festival.
- **Facets and `count` are counts of events, not artist matches.** The
  facet invariant ("a facet's count must equal what clicking it returns")
  is now measured against the grouped list — `computeFacets` collects
  distinct event keys per bucket, and `internal/http/facets_test.go`
  asserts `len(GroupEvents(Apply(...)))`. Counting concerts here would
  promise twice the cards a click delivers, the same class of bug as the
  old substring genre match.
- Grouping runs *after* filtering and after the saved/subscribed overlay,
  so an event survives a filter if any of its acts does.

- **The email renderers group too, but only at render time.** `RenderDigest`
  and `RenderInstantNotify` call `GroupEvents` on the way in and count events
  in the subject; a festival that matched six artists mails as one entry, not
  six rows under "6 new shows". What must **not** move is the net-new
  bookkeeping around them — `db.FilterUnsentDedupKeys` / `db.RecordDigestSent`
  stay keyed on `dedup_key`, one per (artist, show), so an act added to a bill
  the user was already emailed about still mails on its own. Grouping the
  sent-set instead would mark the whole bill delivered on first sight.
  Instant-notify is safe to fold despite being per-subscription because its
  input is already narrowed to subscribed artists, so a merged entry can only
  name artists the user asked about — it never leaks the rest of the lineup.

## Unsubscribe and email headers

**One unsubscribe link, one meaning: no more email.** `db.OptOutAllEmail`
clears `digest_opt_in` *and* `instant_notify_opt_in`. It used to clear only the
digest — but instant-notify mail carries the same link under the words "Stop
these notifications", so a user who clicked it kept receiving instant mail with
no indication of why or what else to press.

**The opt-out is on POST; GET only renders a confirmation page.** Mail security
gateways (Outlook Safe Links, scanning appliances) fetch every URL in an
inbound message, and a state-changing GET honors that fetch — unsubscribing
people who never clicked. POST is also what RFC 8058 one-click sends, so the
same handler serves both. The token is read from the query string *or* the form
body because the confirmation page posts a field while one-click repeats the
URL.

`buildMIME` emits `Date`, a unique `Message-ID` on the From domain,
RFC 2047-encoded `Subject`, and `List-Unsubscribe` +
`List-Unsubscribe-Post: List-Unsubscribe=One-Click`. None of this is
cosmetic — missing Date/Message-ID is a standing SpamAssassin penalty, the
digest subject contains a literal em dash that is malformed sent raw, and
Gmail/Yahoo's bulk-sender rules expect one-click unsubscribe. Every
interpolated header value goes through `sanitizeHeader`: display names and
addresses come from Spotify, and a CRLF in one would let it inject headers.

## Deployment

**Production runs on the shared apps box, and has since the 2026-11-09
cutover.** apps-infra owns the box and everything around it: read its
`CLAUDE.md` (the rules, and "Adding an app") before deploying or changing
infrastructure, and its `README.md` for the full reference. This section
covers only concertFinder's half; `docs/shared-box.md` is the runbook for it.

- **The box:** `shared-box`, one EC2 t4g.small in the **apps** account
  (`426433020884`, us-east-1). The api runs as `concertfinder-api` from
  `docker-compose.box.yml` (compose project `concertfinder-box`) on the
  external `edge` network, behind **one shared Caddy** whose Caddyfile lives in
  apps-infra (`caddy/Caddyfile`). `container_name: concertfinder-api` here and
  `reverse_proxy concertfinder-api:8080` there are one contract split across two
  repos; `check-deploy-config.sh` pins this half, so change neither alone.
- **Database:** RDS `shared-postgres`, database and login `concertfinder`. The
  URL is SSM `/concertfinder/DATABASE_URL` in the apps account and keeps
  `?sslmode=require`.
- **Secrets:** SSM Parameter Store, `/concertfinder/<NAME>` in the apps
  account, rendered into `/opt/concertfinder/.env` at every deploy by
  `scripts/render-env.sh`. It refuses to render while any parameter still holds
  the `REPLACE_ME` sentinel, so a placeholder fails the next deploy rather than
  booting a container on a literal `REPLACE_ME`. It also rewrites the whole
  file, so a line added to `.env` by hand is gone at the next deploy: change
  SSM, never the file.
- **Deploys:** merge to `main`, then `image.yml` builds an arm64 image on an
  arm64 runner, pushes `concertfinder-api:<sha>` to ECR and, while the repo
  variable `DEPLOY_TO_BOX` is `true`, runs the `concertfinder-deploy` SSM
  document over GitHub OIDC (no stored AWS keys). That runs
  `/opt/concertfinder/deploy.sh` → `scripts/deploy-box.sh`, which checks out
  the image's commit and re-runs itself from it, renders `.env`, pulls, runs
  `up -d --wait`, has the shared Caddy fetch `/api/healthz` over `edge`, and
  finishes with `scripts/verify-deploy.sh`. A rollback is the same document with
  the previous SHA; ECR keeps the last three images. `deploy.yml` now only runs
  the checks.
- **Email:** SES in the apps account, production access granted, over SMTP.
- **Backups, watchdog, image prune:** box-level jobs in apps-infra
  (`box/apps-backup.sh` writing weekly dumps to
  `s3://apps-backups-426433020884/weekly/concertfinder/`, `box/apps-watchdog.sh`),
  plus RDS's own 14-day automated backups. Nothing in this repo runs them any
  more; `scripts/restore-drill.sh` is the read side and is still ours (below).
- **AWS access from a session is view-only** (`AWS_PROFILE=apps-view`). Never
  run `terraform apply`, `terraform destroy` or any AWS command that changes
  something; write the change and the exact commands, and Peter runs them as
  `apps-admin`.

**Every ad-hoc `aws ssm send-command` against the box carries `--comment`
naming the story** (e.g. `--comment "CF-B7 verify IAM and IMDS"`). SSM keeps
about 30 days of send-commands *including their full text*, so the audit trail
of who touched production and why already exists, but only a labelled row is
usable. Deploys label themselves ("Deploy from GitHub Actions run NNN"); on
2026-09-14 seven hand-run commands went out in 25 minutes with a blank Comment,
and the one that caused CF-B17's eight-day outage was among the unattributable
rows, which turned "what changed?" into a four-round-trip investigation. The
comment is capped at 100 characters, so it is the story ID and a few words, not
a description. The box is shared, so an unlabelled command is now also
unattributable *between apps*.

**Run `./scripts/check-deploy-config.sh` after touching a compose file,
`deploy.sh`, or anything under `scripts/` that runs on the box.** CI runs it as
the `deploy-config` job. These files never execute locally, and every deploy
defect this repo has shipped was in one of them. `scripts/verify-deploy.sh`
only ever runs on the box, mid-deploy, so the preflight `bash -n`s it and
asserts its executable bit: it decides whether a deploy succeeded, so a typo in
it fails an otherwise fine deploy after the new container is already up.

**The preflight cannot check the deployment's own `.env`.** It writes a
synthetic one precisely so it never reads a developer's real secrets, which
means it proves the *wiring* and says nothing about whether the production
values are set. The api container is the only thing that sees the real file,
so `config.Validate` does what it can there: whenever `SESSION_COOKIE_DOMAIN` is
non-loopback it rejects a missing `SITE_DOMAIN` or one whose host disagrees with
`SITE_BASE_URL`, and refuses a `db`/loopback/unix-socket database host or a
non-TLS `sslmode` — the last because a production process pointed at a dev
database once served an empty site for eight days with every health check green
(CF-B17).

**The proxy overwrites `True-Client-IP`, `X-Real-IP` and `X-Forwarded-For`**
rather than passing them through, and sets HSTS, `X-Content-Type-Options`,
`Referrer-Policy`, `Content-Security-Policy: frame-ancestors 'none'` and
`X-Frame-Options` at site level. Both now live in apps-infra's Caddyfile, copied
from this repo's retired one, and both still matter to this code:
`chi/middleware.RealIP` reads those headers in that order, so without the
overwrite a client picks its own bucket in the `/api/auth` rate limiter. The
CSP is deliberately *only* `frame-ancestors`; restricting script/style sources
needs testing against the Vite bundle, and a wrong one breaks the SPA on first
load.

**PR checks and deploys must not share a concurrency group.** GitHub keeps at
most *one* pending run per group and cancels the older pending one, and it
does not distinguish a check from a deploy. While both lived in `deploy-prod`
this cost work twice in one afternoon, silently both times: three Dependabot
PRs opened a minute apart cancelled each other's checks and then merged
reporting "no checks reported", having been verified by nothing; and four
merges landing within a minute queued three deploys behind the first, after
which an unrelated PR run entered the same group and evicted the pending
deploy for the tip of `main`. A cancelled run is not a red run, so nothing
downstream notices either half. Both `deploy.yml` and `image.yml` therefore use
an expression: `pull_request` runs get a per-ref group with
`cancel-in-progress: true`, while pushes keep one serialized group
(`deploy-prod`, `image-main`) with `cancel-in-progress: false`.

**A deploy must prove the site serves, not that a container started.**
`/api/healthz` pings Postgres — every route needs the database, so a check that
skips it reports green while everything 500s. `docker compose up -d` exits 0
the moment a container is *started*: with `config.Validate`'s hard exit on a bad
`.env` and `restart: unless-stopped`, one wrong variable once produced a
crash-looping api, an SSM `Success` and a green workflow, with the site down
throughout. Two mechanisms close it, and they cover different halves:

- `up -d --wait` blocks on the api container's `healthcheck`, which runs
  **the server binary in `-healthcheck` mode** (`runHealthcheck` in
  `cmd/server/main.go`). The image is distroless — no shell, no curl, no wget —
  so the binary is the only thing available to probe with; use `CMD`, never
  `CMD-SHELL`. It reads `LISTEN_ADDR` straight from the env rather than through
  `config.Load`, so the probe can't fail for reasons unrelated to whether the
  server answers. Reporting unhealthy does **not** restart the container
  (Docker restart policies act on exit, not health), so a database blip shows
  up in `docker compose ps` instead of becoming a restart loop.
- `deploy-box.sh` then has the shared Caddy fetch `/api/healthz` from
  `concertfinder-api:8080` over `edge`, and `scripts/verify-deploy.sh` fetches
  it **through Caddy over TLS**. This is the half `--wait` cannot see: the
  healthcheck proves only that the Go process answers itself, while the deploy
  defects this repo has shipped were all a broken proxy beside a healthy api.

CI runs gofmt, vet, `go build`, `go test`, `govulncheck ./...`, and
`npm run build` — `go test` alone compiles only packages that have tests, and
several here have none. `govulncheck` reports against the **toolchain in
PATH**, so the standard-library half of any failure is fixed by bumping
`go-version` in the workflow, not by changing code; that is why the version
there floats on the minor, which is where the Go team's security backports
land.

### History: the old box (retired 2026-11-13)

Until the 2026-11-09 cutover, production was a single EC2 instance in the
**management** account, defined by this repo's `infra/` Terraform, running
`docker-compose.prod.yml` with its own Caddy (this repo's `Caddyfile`),
building the image on the instance, deployed by a job in `deploy.yml`, with a
nightly `scripts/backup-db.sh` plus `scripts/watchdog.sh` installed by
`user_data`, and (history) Postgres on Neon, deleted 2026-11-13 with the rest.
The instance and the management-account resources were destroyed then too
(plan step 27), and
`infra/`'s state was deleted. Those files were deleted from the tree in CF-B29,
along with the `check-deploy-config.sh` sections that pinned them; git history
has them. Three
lessons from that box are worth keeping, because the shared box could repeat
them:

- **Compose precedence:** `environment:` outranks `env_file:`, so
  `-f docker-compose.yml -f docker-compose.prod.yml up` swapped the production
  database for an empty dev Postgres (CF-B17). `docker-compose.box.yml` restates
  `DATABASE_URL` in its own `environment:` for the same reason; use it alone.
- **`build` and `up` stayed separate steps** because `up -d --build` tore down
  the running containers first, so a failed or OOM-killed build took the site
  with it. The shared box builds nothing — the image comes from ECR — which is
  what removed the problem rather than the habit.
- **A watchdog on the machine it watches** needs its alarm's
  `treat_missing_data` set to `"breaching"`, or a wedged daemon reads as
  healthy. apps-infra's box watchdog carries that rule forward.

**The backup and its drill must pin the same Postgres image.**
`scripts/restore-drill.sh` is the read half of the backup. Since CF-10 it
reads the shared box's **weekly** dumps (`apps-backups-426433020884`,
`weekly/concertfinder/`, written by apps-infra's `box/apps-backup.sh`, which
replaced `scripts/backup-db.sh` at the cutover). With `AWS_PROFILE=apps-admin` and
apps-infra's `scripts/db-tunnel.sh` open on `localhost:15432`, it restores the
newest dump into a **scratch database on the shared RDS** (default
`concertfinder_drill`), times it, checks the four tables that do not rebuild
themselves exist and that `users` has rows, and then drops the scratch
database. Only `users` must be non-empty because a deployment with no follows
is real: the 2026-09-14 dumps hold 0 rows in `user_subscribed_artists`.
`pg_restore` refuses an archive produced by a *newer* server, so a `PG_IMAGE`
that drifts from the image that wrote the dump fails the drill for a reason
that has nothing to do with the backups. Keep it equal to apps-infra's
`postgres:<rds_engine_version>-alpine`. That file is in another repo, so
`check-deploy-config.sh` can only assert the pin's shape (`postgres:<major>-alpine`);
keeping the major equal is a deliberate edit. The restore is `--clean
--if-exists`, so the drill refuses any target whose name lacks `drill` or
`scratch`, any database not owned by the RDS master user (every app's database
is owned by its own login), any target that already holds users, and any
server on 15432 that is not RDS. Without those guards a typo is an outage.

- **The drill's size check is a level and a window, never a day-over-day
  ratio.** `--check` compares the newest dump against an absolute floor
  (`MIN_DUMP_BYTES`, 50,000 — a `--schema-only` dump of this schema is ~40 KB
  and the smallest real dump ever taken was 65,916) *and* against the median of
  the previous `BASELINE_DUMPS` (10) at `MIN_BASELINE_PCT` (50%). It compared
  against the previous dump alone until CF-23, which is a derivative measuring
  a failure that is a level: when the nightly payload fell 19x on 2026-09-10
  and stayed down, every ~108 KB dump sat beside another ~108 KB dump, so the
  check reported "99%", printed **Backup present and fresh** and exited 0 for
  five nights. A floor alone misses a slow bleed and a median alone can be
  walked down gradually, so both are load-bearing. The judgement lives in
  `size_verdict`, which takes a list of integers and touches neither S3 nor
  docker precisely so `check-deploy-config.sh` can assert both directions in
  CI — a guard that never fires and a guard that always fires are the same
  bug. Do **not** move any of this into the backup job (apps-infra's
  `box/apps-backup.sh`, formerly `backup-db.sh`): a `pg_restore --list` there
  is a *structural* read of the archive TOC, it catches a truncated or piped
  archive well, and an empty-but-valid archive passing it is by design.
  Note what the dump's size actually measures: `concert_cache` holds the
  Phase 2 fallback's cached HTML bodies under `page:` keys at ~140 KB each,
  the janitor prunes that table at seven days, and those rows are most of a
  fat dump. The 09-10 cliff was exactly that prune and cost no rows in any of
  the four irreplaceable tables — so the floor is calibrated against
  schema-only, not against the cache-inflated 2 MB, and the median guard is
  expected to clear once ~108 KB becomes the established level.
  `docs/aws-deploy.md` §"Restore drills" carries the measurement.

## Required Environment Variables (Appendix A)

Core: `SPOTIFY_CLIENT_ID`, `SPOTIFY_REDIRECT_URI`, `TICKETMASTER_API_KEY`, `DATABASE_URL`, `DB_MAX_CONNS` (optional, default 20 — pgx's own default is `max(4, NumCPU)`, i.e. 4 on the t4g.small, for a pool shared with river's notifier, elector, producer, completer and five workers; exhaustion blocks inside `Acquire` rather than erroring, so it presents as slow queries), `ENCRYPTION_KEY` (32-byte hex), `SESSION_COOKIE_DOMAIN`, `LISTEN_ADDR`, `SIGNING_KEY` (optional 32-byte hex; derived from `ENCRYPTION_KEY` when unset — set it only if you want to rotate signing without touching stored refresh-token ciphertexts).

Phase 2 fallback: `PHASE2_FALLBACKS_ENABLED`, `PHASE2_MIN_SCORE`, `PHASE2_FALLBACK_BUDGET_SECONDS`, `PHASE2_FALLBACK_CONCURRENCY`, `BRAVE_SEARCH_API_KEY` (**deprecated, inert** — MusicBrainz is always the resolver; see the Tier B constraint above).

Phase 3: `SNAPSHOT_STALE_AFTER_HOURS`, `CONCERT_CACHE_TTL_HOURS`, `RATE_CAP_TM_PER_USER_DAILY`, `RATE_CAP_TM_ACCOUNT_DAILY`,
`DISCOVER_SEED_CITIES` (`Name:lat,lng;...`; unset uses the built-in list,
`none` disables the seed), `DAILY_SEED_HOUR_UTC`, `DIGEST_WEEKDAY` (default `thu`; the digest is weekly), `ON_SALE_REMINDER_HOURS` (1 to 168; unset or 0 sends no on-sale reminders), `INVITE_REQUIRED` (**defaults to true** — the one flag here whose default is on; see the admission constraint above), `SPOTIFY_MAX_USERS` (default 5, counting the owner; Spotify's Personal tier allows the owner plus five; refuses new Spotify signups only), `SPOTIFY_MAX_CONCURRENCY` (default 4; in-flight Spotify requests process-wide), `EMAIL_DELIVERY_MODE` (`log`/`smtp`), `SMTP_HOST`/`PORT`/`USERNAME`/`PASSWORD`/`FROM`, `SITE_BASE_URL`, `CONTACT_EMAIL` (**required, no default** — it is the
operator contact on `/privacy` and `/terms` and the address in the
MusicBrainz/Nominatim User-Agent; it used to fall back to a maintainer's
personal address, which an unset variable then published as a public
service's operator contact), `SITE_DOMAIN`.

Sign in with Apple (all optional, all-or-nothing; the names are the SSM parameters CF-34 created): `APPLE_TEAM_ID`, `APPLE_SERVICES_ID` (the web client ID), `APPLE_SIGNIN_KEY_ID`, `APPLE_SIGNIN_P8_KEY` (newline-escaped like `APNS_P8_KEY`). The iOS audience reuses `APNS_BUNDLE_ID`.

iOS (all optional; unset means the web app behaves exactly as before): `MOBILE_CALLBACK_URL`, `IOS_APP_ID`, `MIN_IOS_BUILD`, `APNS_KEY_ID`, `APNS_TEAM_ID`, `APNS_BUNDLE_ID`, `APNS_P8_KEY`, `APNS_ENVIRONMENT`. Two things `config.Validate` refuses to start on, because both are silent otherwise: a **partial** APNs set — it wires up successfully and then drops every notification, indistinguishable from nobody having opted in — and a `MOBILE_CALLBACK_URL` whose host disagrees with `SITE_BASE_URL`, since iOS fetches `apple-app-site-association` from the link's own domain and a mismatch ends the login in Safari with the app still waiting. Empty `IOS_APP_ID` makes that route 404 **on purpose**: serving an association naming an empty app is worse, because iOS caches it.

`SITE_DOMAIN` is the odd one out: the Go binary never uses it. It was the
old box's Caddy site name; the shared Caddy names `concertfinder.app` in
apps-infra's Caddyfile instead. `config.Load` still reads it and
`config.Validate` still checks it against `SITE_BASE_URL`, which keeps the two
from drifting apart in SSM.

All of these are read from the **process environment** — the binary has no
dotenv dependency and never opens `.env` itself. `docker compose` is what loads
the file, locally from `.env` and in prod from `/opt/concertfinder/.env` on the
shared box, rendered from SSM at each deploy. Running `go run ./cmd/server` directly therefore needs the file
sourced first (`set -a && . ./.env && set +a`), or the server comes up with an
empty config and fails on `DATABASE_URL`.

## Phase Discipline

When proposing or implementing work, check which phase it belongs to before expanding scope:

- **Phase 1 (MVP):** PKCE auth, full affinity from all 6 signals, TM only (BIT was in scope at the time and has since been removed), semaphore fan-out, dedup, month-grouped list view, **hardcoded location**, Docker Compose. No multi-user, no fallbacks, no filters, no background sync.
- **Phase 2:** Small-artist fallback (MusicBrainz + JSON-LD extraction; Songkick was planned here and removed, CF-B40), location picker, filters, river background jobs, late-result polling. (The Extended Quota Mode application once planned here is gone: since 2026-12-08 the app is on Spotify's Personal tier, owner plus five, and the Business tier needs a registered business, KYB and Spotify's approval, which is not being pursued; see `docs/public-path.md`.)
- **Phase 3 (history; production has since moved to the shared box, see Deployment):** AWS single-instance deployment (EC2 t4g.small + Neon Postgres, Caddy TLS, SPA embedded in Go binary, `.env` on the instance, GitHub Actions → SSM `docker compose up -d`), per-user rate accounting, email notifications (re-auth for `user-read-email`) via SES SMTP, privacy policy + ToS pages, Terraform in `/infra`. The database was RDS db.t4g.micro until it became the largest line on the bill (~$14/mo); Neon's free plan replaced it, with nightly `pg_dump` to S3 (`scripts/backup-db.sh`) standing in for the 7-day RDS retention that was given up. Full ECS Fargate + CloudFront/S3 + Secrets Manager is deferred (see design §11.3 for triggers).

If a request would pull Phase 2/3 work into Phase 1, flag it rather than silently expanding.

---

## Launch Control — work is tracked in Notion

What is left on this repo is tracked on the Launch Control board in Notion, under story IDs
prefixed **`CF-`**; `.claude/launch-control.json` holds the connection. The `lc` plugin's
commands and session hooks carry the workflow and its rules.

The markdown plans under `docs/` are still the reference for *how* to do things, but several
are stale: where they disagree with the board about what is left or what counts as finished,
the board wins.

**Merging to `main` deploys concertfinder.app**, so `/lc:done` stops at a green PR with the
story In Review. Peter merges when he wants to ship.

---

## Agent loop

This repo can also be built by an agent loop. One orchestrator plans and decides; an implementer, a
tester and a reviewer each do one story at a time. Agent definitions are in `.claude/agents/`, their
procedures in `.claude/skills/`, and how to start a run is in `work/README.md`. The loop runs in its
own worktree (`~/Repos/concertFinder-loop`, branch `loop/post-launch`). **This section applies only to
agents in that loop**; a normal session follows the rest of this file.

### Where things are

| Path | What it holds | Who writes it |
|---|---|---|
| `docs/design.md`, `docs/public-path.md`, `docs/admission-policy.md` | The design everything is built against | Peter; the loop updates facts a story changes, never reverses a decision |
| `docs/invariants.md` | Rules that are never traded off (CFI-1 ...) | Peter |
| `docs/conventions.md` | Layout, style, test and git rules | Orchestrator |
| `docs/decisions/` | One file per design decision | Orchestrator |
| `docs/specs/` | Contracts a task is built against, where the design leaves detail open | Orchestrator |
| `docs/checklists/` | What only Peter can do or check after merging | Orchestrator |
| `work/PLAN.md`, `STATE.md`, `BLOCKED.md`, `stories.md` | The milestone, the run's log, questions | Orchestrator |
| `work/tasks/CF-BNN.md` | One brief per task | Orchestrator |
| `work/reports/CF-BNN-*.md` | Implementation, test and review reports | The agent that did the work |

### Rules for every agent in the loop

1. Work from the files above. Your conversation can be compacted at any time, so anything that must
   survive goes in a file.
2. Do the one task you were given. If the brief is wrong, unclear or needs a decision, stop and say
   so in your report. Do not guess.
3. The design and specs win over the code, and `docs/invariants.md` wins over everything. Report any
   conflict you find.
4. Write only what your role owns (see the table).
5. Run checks only with `scripts/test.sh` (Go, site, deploy config) and `scripts/ios-test.sh`. They
   run what CI runs, with no keys, against the loop's own database. Never `go test`, `go run` or
   `xcodebuild test` directly, and never start the server.
6. Never read a `.env` file, and never put a secret, token, invite code or person's address anywhere
   it could be committed or logged. This repo is public, `work/` included.
7. Only the orchestrator commits and pushes, and only to `loop/post-launch`. Nobody merges: merging to
   `main` deploys concertfinder.app.
8. No AWS, Terraform or SSH, and no changes to `~/Repos/apps-infra`; write the change in
   `docs/checklists/apps-infra/` for Peter.
9. Only the orchestrator touches Launch Control, and only the story it is working on.
10. Keep reports under 40 lines, in the format your role's instructions give.
11. If a permission check or any other guard refuses an action, stop. Do not retry it another way: not
    with a different tool, a script or a shell command. Say what was refused in your report, and the
    orchestrator logs it under "Needs Peter". One exception: if Docker or the database is still
    starting, run `scripts/test.sh` once more; if it still cannot reach the database, stop and log it.
    If the build governor refuses an Agent call or a check because the machine is at capacity, do not
    wait, poll, retry, do the work inline or hand it to another role. Finish the current step's
    bookkeeping, log it under "Needs Peter", update `work/STATE.md` with where to resume, and end the
    run. Peter restarts it.
12. Every implementer and tester report quotes the last line of its final run of each script
    (`== all checks passed`, or the step that failed). A report that says the checks passed without
    that line is not DONE or PASS. Never report a run you did not make.
13. Never write a wait loop: no `while`/`until` polling, no watching an output file, no background run
    you then wait on. Run the scripts in the foreground with a 600000 ms timeout and let them return.
14. A task is done on a full run. Narrowed runs (`scripts/test.sh --go <package> -run <pattern>`,
    `scripts/ios-test.sh -only-testing:...`) are for while you work.

### Needs Peter

Agents never decide these. Log them in `work/BLOCKED.md` and carry on with other work.

- Opening the invite gate, raising any rate cap or the Spotify limit, changing affinity scoring
- Anything in `docs/invariants.md`; reversing a decision in the design documents
- Adding a dependency or a data source
- Anything in AWS, SSM, apps-infra or production data; sending real email or push
- Legal text being final; signing, TestFlight, the developer portal and App Store Connect
- Pushing anywhere but `loop/post-launch`, merging, releasing
- Narrowing, weakening or deleting a test, beyond what a brief lists
