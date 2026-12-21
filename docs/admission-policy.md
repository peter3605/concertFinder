# Admission policy

What "launch" means for ConcertFinder, why it is gated, and how to work the
gate. Settles CF-13.

**The policy in one line:** ConcertFinder launches invite-only. Anyone can be
admitted, one invite code at a time, at a rate the operator controls.

---

## 1. Why there is a gate at all

The constraint is Ticketmaster, not Spotify, and it is arithmetic rather than
judgement:

| Quantity | Value | Where |
|---|---|---|
| Ticketmaster account ceiling | 5000 calls/day **per API key** | `RATE_CAP_TM_ACCOUNT_DAILY`, migration 0017 |
| Artists submitted per scan | 200 | `spotify.MaxScoredArtists` |
| Calls per artist on a cold scan | 2 (resolve attraction, then events) | `ticketmaster.CallsPerArtistColdScan` |
| Permits reserved per scan, up front | **400** | `jobs.scanQuotaFor` = `artists * 2` |
| **Cold scans available per day** | **~12** | 5000 ÷ 400 |

The nightly fanout (`FanoutScanConcerts`) enqueues one scan per user with a
session in the last 14 days. So **roughly twelve active users in distinct
cities is where the nightly fanout alone exhausts the account ceiling**, before
anybody has opened the app.

Two things make that number a floor rather than a wall, and neither removes the
need for a gate:

- `concert_cache` (12h, `DefaultCacheTTL`) makes the second user in an
  already-scanned city far cheaper than the first. Users concentrated in one
  metro cost much less than twelve users in twelve cities.
- Reservations are refunded. `scanQuotaFor` is an upper bound, and a warm scan
  hands most of it back.

### The arithmetic with manual users (CF-26)

Spotify now serves at most five people, so the twelve-cold-scans figure above
is no longer the population limit. Everyone else uses the manual-picks path in
`docs/public-path.md`, which costs far less per user because a pick already
holds its attraction ID and needs no resolution call:

| Fixed daily spend | Calls |
|---|---|
| Five Spotify users, worst-case day (5 × 400) | 2,000 |
| Discover seed (8 cities × up to 10 pages) | 80 |
| Onboarding allowance (10 signups × about 50 searches) | 500 |
| **Left for manual users** | **2,420** |

| Average picks | Calls per user per day | Active manual users that fit |
|---|---|---|
| 10 | 10 to 20 | 121 to 242 |
| 20 | 20 to 40 | 60 to 121 |
| 30 (the cap) | 30 to 60 | 40 to 80 |

The range is one nightly scan versus a second scan after the 12h cache expires.
A genre user costs at most 3 calls per genre per location, shared by everyone
in the same location cell. Plan around **60 to 120 active manual users**.
Batched attraction IDs would raise this past 1,000, but Ticketmaster does not
document them; see `docs/public-path.md` §2.3.

What makes exceeding it survivable is `rate_ledger_account`: since migration
0017, running out produces a dated `retry_after` in both clients instead of
upstream 403s that arrive looking exactly like artists with no shows. That is
the difference between a visible limit and a silently half-empty feed — it is
**not** a reason to skip staging admission. A user told to come back tomorrow
is still a user whose feed does not work today.

### The gate that exists today, and why it is not enough

Right now nobody can sign in unless their Spotify account is on the
Development Mode allowlist, maintained by hand in Spotify's dashboard
(`internal/auth/handlers.go` returns a 403 with its own copy for this). That is
a real gate. It has two problems:

1. It is not ours, and it covers only Spotify. The manual-picks path
   (`docs/public-path.md`) has no allowlist in front of it, so the invite code
   is the only gate on those signups.
2. It blocks App Review's own reviewer, which is why that path also carries the
   review sign-in (CF-38).

Extended Quota Mode will not lift this. Spotify accepts applications only from
organizations and requires at least 250k monthly active users, so the Spotify
path stays at five accounts and CF-09 was re-scoped accordingly.

---

## 2. The policy

- **Signups require an invite code. Logins never do.** The gate fires only when
  a callback would *create* a user, so returning users and every account
  predating migration 0021 are unaffected. Nobody is ever locked out of an
  account they already have.
- **Codes are minted by the operator**, one at a time or in small batches, with
  a note recording who each was for.
- **Admission rate is a judgement call, not a configured number.** There is
  deliberately no "N per day" automation: at this scale the operator issuing
  codes slowly *is* the rate limiter, and a number in a config file would be a
  second thing to keep true.
- **Requests for an invite are taken, and approved by hand (CF-B38).** A
  waitlist was rejected for launch for a reason worth recording: the "you're
  in" email could not be delivered. The old box's Terraform (`infra/ses.tf`,
  history: deleted in CF-B29) verified exactly one recipient and SES was in
  sandbox (CF-08), so every email to anybody but the operator was rejected. A
  waitlist that cannot tell people they have been admitted is worse than no
  waitlist — it collects addresses and then goes quiet. SES in the apps account
  has had production access since 2026-11-14, so that half no longer holds, and
  the App Store app now puts the sign-up screen in front of strangers who have
  no other way in. So the sign-up tab offers "Ask for an invite", which records
  an address; nothing else changes. There is still no queue position, no
  automatic admission and no reminder: the operator reads each request on
  `/admin` and approves it (which mints an ordinary single-use code, 30 days,
  and emails it once) or dismisses it (which sends nothing). The operator
  issuing codes slowly is still the rate limiter. The address is kept 30 days
  after the answer, or 90 days if there is none, and deleted with an account when it was made with that account's confirmed `email` identity address (not `users.email`).

### When to open up

Turn the gate off (`INVITE_REQUIRED=false`) when **all** of:

1. the manual-picks path is live, since it is the only route open to anyone
   outside the five Spotify accounts; **and**
2. the Ticketmaster account allowance has been raised, or measured
   `rate_ledger_account` usage shows real headroom against the manual-user
   figures above; **and**
3. SES is out of sandbox (CF-08), so admitted users actually receive the
   digests they opt into.

Until then, opening up produces a worse product for everyone already using it,
not a bigger one.

---

## 3. How to work the gate

The api image is distroless — no shell — so invite administration is a mode of
the server binary, the same shape as `-healthcheck`:

```bash
# Mint a single-use code. The code is printed on stdout, alone on its line.
docker compose exec api /server -mint-invite -note "alex from work"

# A code that seats three people and expires in a fortnight.
docker compose exec api /server -mint-invite -note "book club" -uses 3 -expires-days 14

# What has been handed out, and what became of it.
docker compose exec api /server -list-invites

# Revoke one. It stays readable, so a user admitted by it keeps their provenance.
docker compose exec api /server -disable-invite CF-ABCD-EFGH
```

Codes look like `CF-ABCD-EFGH`. The alphabet omits `I`, `L`, `O`, `U`, `0` and
`1`, because these get read down a phone and typed off screenshots. What the
user types is normalized (case, spaces, underscores) by
`db.NormalizeInviteCode`, so `cf abcd efgh` works.

An invite can be sent as a single link — the web login page pre-fills from
`?invite=`:

```
https://concertfinder.app/login?invite=CF-ABCD-EFGH
```

### Spotify invites: letting someone sign up with Spotify (CF-B33)

There are two kinds of code. An **ordinary** invite admits an email or Apple
signup. A **Spotify invite** admits those and a Spotify signup too (though the
web sign-up page offers it only Spotify; see below). A Spotify
signup redeems **only** a Spotify invite, because Spotify's Development Mode
allowlist is permanent here (`docs/public-path.md` §7) and only you can edit
it, by hand, in Spotify's dashboard. An ordinary code says nothing about that
allowlist, so before this its holder could pick Continue with Spotify, go
through Spotify's consent screen, and come back refused
(`spotify_not_registered`). Minting a Spotify invite is you saying "I have
added this person on Spotify's side".

The runbook, in this order:

1. **Add them to the allowlist** in the Spotify developer dashboard (the app's
   *User Management* page), using **the email address their Spotify account
   uses**. Ask them for it, and say why: it is often not the address you know
   them by, and a mismatch is the one failure this cannot catch.
2. **Mint a Spotify invite** for them: tick *Spotify invite* on `/admin`, or
   ```bash
   docker compose exec api /server -mint-invite -spotify -note "alex (spotify)"
   ```
   `-list-invites` and the `/admin` list show each code's kind.
3. **Send it**, e.g. as `https://concertfinder.app/login?invite=CF-ABCD-EFGH`.
   On the Create an account tab (web and iOS) Continue with Spotify appears
   only once a Spotify invite has been entered, and only while
   `SPOTIFY_MAX_USERS` has a place free. On the **web**, it is then the only
   button: email and Apple are hidden, because a Spotify invite spent on
   either is an account with no Spotify library behind it (see below).

How it holds together:

- `/login` checks the code's kind **read-only**, as it already checks
  usability, and refuses an ordinary code with `invite_not_spotify` before the
  Spotify round trip. The code goes back with the refusal, unspent, so the
  sign-up page can carry it to email or Apple.
- `db.UpsertUserWithAdmission` checks again on the signup branch, **before**
  `redeemInviteTx` and after the `SPOTIFY_MAX_USERS` check, so a race or a
  hand-built callback ends on the same refusal and still spends nothing. An
  unknown code is reported as `invite_invalid`, never as the wrong kind.
- Only codes someone actually presents are checked. A blank code still passes
  `/login`, because `/login` cannot tell a newcomer from a returning Spotify
  user, and a returning user never needs a code.
- `GET /api/auth/invite?code=` is how the sign-up screens decide whether to
  show the Spotify button. It reports `{usable, spotify}`, is read-only, sits
  behind the `/api/auth` per-IP bucket, and tells nobody anything `/login`
  with `?invite=` does not already.
- With `INVITE_REQUIRED` off there are no codes to check, and Spotify signups
  are bounded by `SPOTIFY_MAX_USERS` and the allowlist alone, as before.
- **The web sign-up page offers a Spotify invite only Spotify.** Once the
  check says the code is a usable Spotify invite and site-info's
  `spotify_signups_open` is true, the Create an account tab hides email, Apple
  and the "or" divider and makes Continue with Spotify the primary button.
  While a code is being checked, email and Apple are disabled, so the invite
  cannot be spent on them in the moment before they disappear; a failed check
  enables them again. Each answer is kept with the code it was for, so a slow
  answer never applies to a code typed since, and a code from `?invite=` is
  checked at once rather than after the typing debounce. Email and Apple stay
  when Spotify signups are full, and when the page was reached with
  `error=spotify_full`, `spotify_not_registered` or `spotify_busy`: those
  messages send the person to email, and hiding it would be a dead end.
  This is a page decision only. The server still accepts a Spotify invite for
  all three sign-up methods, and iOS still offers all three.

**Codes minted before migration 0030 are all ordinary.** A code already given to
someone you *did* allowlist must be re-minted as a Spotify invite, or flipped
by hand:

```sql
UPDATE invite_codes SET spotify = true WHERE code = 'CF-ABCD-EFGH';
```

### The console at `/admin`

Everything above is also available in the browser, at
`https://concertfinder.app/admin`, to an account carrying `users.is_admin`
(migration 0022). It mints, lists and revokes, and it calls the same
`db.CreateInviteCode` / `db.DisableInviteCode` the CLI does — there is one
minting path and one normalizer, and a second of either would silently refuse
valid codes.

**The CLI is not deprecated by it.** It is the break-glass for when the web app
is down or no admin can sign in, which is precisely when you need a code most.

There is **no link to `/admin` anywhere in the UI**, and that is deliberate
rather than unfinished. A link means the client has to be told who is an admin,
which means an admin field in a response — and `/api/me/*` is decoded by iOS
builds already on people's phones, so every field in it is additive-only
forever. The page instead asks the server by making the request: `200` renders
the console, `403` renders "this is not yours". Bookmark it.

**Invite requests** are the card above the codes on `/admin`: each pending
request shows its address and when it was made, oldest first. *Approve* mints
a single-use ordinary code (it admits email and Apple signups, never a Spotify
one) that expires in 30 days, and emails it with a link that opens the sign-up
with the code filled in. If the email does not send, the row stays listed as
"Not sent yet"; approving again sends the same code. *Dismiss* sends nothing
and disables a code a failed send left behind. For someone who should sign up
with Spotify, approve nothing: add them to the dashboard allowlist and mint a
Spotify invite by hand, as above.

### Granting the first admin

Nobody has the flag after migration 0022, including the operator, and the
console cannot grant it because reaching the console requires it. So the
bootstrap is a mode of the binary, for the same distroless reason as the rest:

```bash
# Grant. The argument is a SPOTIFY user ID, not our internal UUID — the UUID is
# opaque and you cannot look your own up without a database session, which is
# the thing this replaces. Yours is on the settings page.
docker compose exec api /server -grant-admin your-spotify-id

# Who holds it.
docker compose exec api /server -list-admins

# And back off again.
docker compose exec api /server -revoke-admin some-spotify-id
```

`-grant-admin` writes to a `users` row, so **the account must have signed in at
least once** — there is no row before that. Granting an unknown Spotify ID
exits non-zero and says so, rather than succeeding quietly and leaving you to
debug a console that 403s.

The server logs a warning at startup when no admin exists, naming this command.
That line is the only thing standing between "the flag was never granted" and
"the page is broken", because both present as a `403`.

---

## 4. Things that will bite

- **`INVITE_REQUIRED` defaults to `true`, including when unset.** This is the
  opposite of every other flag in `.env.example`, and deliberate: both
  directions of a wrong default are silent, and this is the recoverable one. A
  gate wrongly on is a message to one person who can be sent a code. A gate
  wrongly off quietly spends the shared allowance and presents to everyone as a
  thinner feed. An unparseable value keeps the default rather than reading as
  false. **The server logs which mode it is in at startup**, in both
  directions, because the operator already has an account and is therefore the
  last person who would notice either failure.
- **The `/login` pre-check is advisory; `/callback` is the authority.** The
  pre-check is read-only so an abandoned login cannot burn somebody's invite —
  and most logins are abandoned at Spotify's consent screen, which sits between
  the two. The cost is a race: two people can both pass the pre-check on a
  one-use code and only one can pass the redemption. That resolves at the
  redemption, which is atomic (`redeemInviteTx` guards in the `WHERE` clause,
  not in a read-then-write).
- **Redemption and user creation are one transaction.** Split apart, both
  orderings fail silently: redeem-then-insert burns a code when the insert
  fails; insert-then-redeem admits a user for free when the redemption fails.
  Do not split them.
- **`users.invited_with` is provenance, never permission.** Nothing reads it to
  decide what a user may do, and its FK is `ON DELETE SET NULL` so retiring a
  spent code can never delete or block a user.
- **Codes are stored in the clear**, unlike session tokens (migration 0018).
  The reasoning is written out in migration 0021: an invite code does not
  authenticate as anybody — redeeming one still requires completing a sign-in
  with Spotify, Apple or an emailed link — so a code read out of a backup is worth one signup slot, not one
  account. Against that, the operator has to be able to answer "which code did
  I give to whom" and re-send one lost in a spam folder.
- **A Spotify invite cannot prove the allowlist entry exists.** It records
  that you meant to add the person, not that you did, or that you used the
  email their Spotify account uses. Either mistake still ends on
  `spotify_not_registered`, after the consent screen, with the code unspent.
- **`invite_required` in `/api/site-info` is a rendering hint.** It tells a
  client whether to draw a text box. A client that gets it wrong shows or hides
  a field; it can never admit anybody, because the gate is in the callback.

---

## 5. What this does not do

- No queue position, no automatic admission, no reminder, and no mail on
  submission or dismissal: a request is answered by hand or not at all — see §2.
- No per-day admission cap in code. The operator's minting rate is the cap.
- Nothing revokes an already-admitted user. `DELETE /api/me/account` and
  `DELETE /api/me/spotify-connection` are the existing exits and are unchanged.
- It does not bound how much an *admitted* user can spend. That is what
  `RATE_CAP_TM_PER_USER_DAILY` and `user_location_visits` (migration 0020) are
  for, and they were already there.
