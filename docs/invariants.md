# Invariants

Rules that are never traded off, for any story, by any agent in the loop. They restate constraints
from `CLAUDE.md`, `docs/design.md`, `docs/public-path.md` and `docs/admission-policy.md`, which give
the reasons. A task that cannot be done without breaking one stops and asks Peter. Changing this file
is Peter's decision.

| ID | Rule |
|---|---|
| CFI-1 | **Spotify data stays put.** Raw Spotify data lives in memory only; the derived profile is stored for at most 24 hours. Nothing derived from Spotify is written to a row other people read (`concerts`), a public page, a shared link, a widget file or a log, and none of it trains a model. |
| CFI-2 | **No Spotify for people without Spotify.** Someone who did not sign in with Spotify is never served Spotify data, and nothing they do sends a request to Spotify. The Spotify cap (`SPOTIFY_MAX_USERS`) is not raised, and its attribution appears wherever Spotify-derived data does. |
| CFI-3 | **The API only grows.** `/api/me/*`, `/api/auth/*` and `/api/site-info` never rename, remove or change the meaning of a field or route: iOS builds already on phones depend on them. A new value in an existing field counts as a change. |
| CFI-4 | **Every Ticketmaster call is paid for.** Each one is charged to the person's and the account's ledger before it is made. No cap or ceiling is raised. Running out means "wait", shown with a retry time: never "no shows", and never a scan marked complete. |
| CFI-5 | **People are isolated.** Every query for a person's data is scoped by `user_id`, and no response, page, email, push or log shows one person's saves, picks, places, artists or address to another. Admin features stay web-only, and no other response reveals that they exist. |
| CFI-6 | **Secrets stay secret.** No key, token or person's email address in the repository (it is public), a log, an error or a fixture, and no live invite code in the repository. Session tokens, sign-in links and codes are stored only as hashes. |
| CFI-7 | **Nobody is contacted unasked.** Email and push go only to people who opted into that channel, and both are off by default. Unsubscribe means no more email of any kind. Each notice is sent once per channel and recorded after it is sent. Sign-in mail, and the one reply to an invite request, are the only exceptions. |
| CFI-8 | **A show's identity does not move.** `DedupKey` and `EventKey` keep their inputs (artist, venue-local day, venue, city). Saves and the sent ledger are keyed on them, so a change orphans saves and repeats alerts. |
| CFI-9 | **The invite gate stays on.** `INVITE_REQUIRED` keeps its default, and no path creates an account except through the admission functions, in one transaction with redeeming the code. |
| CFI-10 | **Production is Peter's.** No agent runs AWS, Terraform or SSH, pushes to `main`, merges, or applies anything to production. Migrations add, keep existing rows valid, work under the release before them, and have a working down file. |
| CFI-11 | **A merge never breaks the deploy.** With every new setting unset, the server starts, `.env` renders, and everything behaves as before. |
| CFI-12 | **Tests touch nothing real.** No test or check calls a third-party API, sends mail or push, or uses a database other than the one `scripts/test.sh` creates. |
