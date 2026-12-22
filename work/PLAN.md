# Plan: milestone post-launch

What ConcertFinder needs now that it is on the App Store: a way in for people who find it, and the
features worth adding next. One run. Planned 2026-12-15, updated 2026-12-21 for iOS 1.1.0. The story
text (done-when, notes and traps) is in `work/stories.md`, a snapshot of the board; the board wins
if they differ.

**Decisions already made; do not reopen them:**

- **The invite gate stays on.** CF-B38 gives strangers a way to ask for a code; Peter approves each
  request by hand. Opening the gate waits for measured Ticketmaster headroom
  (`docs/admission-policy.md`).
- **Spotify stays at five accounts.** The app's public path is artist and genre picks, and every new
  feature must be complete for an account that has never seen Spotify.
- **Songkick goes** (CF-B40), unless its developer page shows keys being issued again.
- **Two iOS releases.** 1.1.0, already on `main`, ships the sign-in fixes and invite links. 1.2.0 is
  Phase A and ships the in-app invite request. 1.3.0 is everything after it.
- **No cap is raised and no dependency is added.** Swift, Go and npm alike.
- **Not in this milestone:** Android, new ticket sources, in-app payment, analytics, changes to
  affinity scoring, a Spotify Business-tier application.

**Done when:**

- Every task below is `done`, or `blocked` with its reason in `work/BLOCKED.md`.
- Every commit is on `loop/post-launch`, pushed, with CI green on the draft PR.
- `docs/checklists/after-merge.md` lists everything only Peter can do or check, by story.
- Each finished story is In Review on Launch Control (or its update is in `work/BOARD.md`).

Status is one of `todo`, `in progress`, `done`, `blocked`.

## Phase A: let people in, and ship 1.2.0

| ID | Task | Depends on | Status |
|---|---|---|---|
| CF-B38a | Invite requests: server and site | | done |
| CF-B38b | Ask for an invite in the app | CF-B38a | done |
| CF-B39 | Link the website to the App Store and stop describing it as Spotify-only | | done |
| CF-B40 | Remove Songkick as a concert source | | done |
| CF-B41 | Prepare the iOS 1.2.0 release | CF-B38b | done |

## Phase B: features for 1.3.0

| ID | Task | Depends on | Status |
|---|---|---|---|
| CF-B42a | Alerts for picks: server, and what counts as already known | | done |
| CF-B42b | Alerts for picks: site | CF-B42a | done |
| CF-B42d | Card and /subscribe bells for picks store the wrong ID; onboarding race | CF-B42b | done |
| CF-B42c | Alerts for picks: app | CF-B42a | done |
| CF-B43a | Show status and notices: server and email | | done |
| CF-B43b | Show status: site, and server cleanup | CF-B43a | done |
| CF-B43c | Show status: app | CF-B43a | done |
| CF-B44a | On-sale times: decode, store, serve | CF-B43a | done |
| CF-B44b | On-sale reminders: sweep, email, push, setting | CF-B42a, CF-B44a | done |
| CF-B44c | On-sale line: site | CF-B44a | done |
| CF-B44d | On-sale line: app | CF-B44a | done |
| CF-B45a | Share a show: server page and site | CF-B38b, CF-B43a | done |
| CF-B45b | Share a show: app | CF-B45a | done |

## Phase C: the larger ones, and the release

| ID | Task | Depends on | Status |
|---|---|---|---|
| CF-B46 | Add an iOS widget for the next saved show | CF-B43c | done |
| CF-B46b | Widget tests wait for what they assert (three sleeps, `CF-B46-review.md` round 3) | CF-B46 | done |
| CF-B43d | Two iOS test races: the deep-link test that fails on CI and locally, and the widget expiry tests' wait | CF-B46b | done |
| CF-B47a | More than one city: storage, routes, nightly scans, digest, send lock, janitor | | done |
| CF-B47b | More than one city: the feed and refresh across cities | CF-B47a | done |
| CF-B47c | More than one city: site | CF-B47b | done |
| CF-B47d | More than one city: iOS | CF-B47b | done |
| CF-B48 | Prepare the iOS 1.3.0 release | every Phase B and C task `done` or `blocked` | done |
| CF-B48b | 1.3.0 store text, review notes and privacy text for whatever passed after CF-B48 | CF-B42c, CF-B44b, CF-B44d, CF-B47d | done |
| CF-B48c | 1.3.0 store, review and privacy text: extra cities in the app (only if CF-B47d passes) | CF-B47d | done |
| CF-B49 | A removed city's scan no longer writes its show list back (server; before 1.3.0) | CF-B47a | done |
| CF-B51 | The Songkick migration test gets its own database | | done |
| CF-B50 | A scan running during a Spotify disconnect writes nothing Spotify-derived back (server; before 1.3.0) | CF-B49 | in progress |

## Merging in pieces

`main` deploys on every merge, so Peter merges the branch in three pieces, in order:

1. **Through CF-B41.** Deploy, then archive and submit 1.2.0 from `main`.
2. **Through CF-B45b.** Server and site go live; the app's half waits for 1.3.0.
3. **The rest.** Deploy, then archive and submit 1.3.0 from `main`.

So each piece must stand on its own: after Phase A no commit may assume a later one, and no server
change may need an app build that isn't out yet (CFI-3). Record in `STATE.md` the commit each piece
ends at. Phase B and C commits leave `ios/project.yml` at 1.2.0; only CF-B48 changes it.

## Notes

- **Order.** Table order, within dependencies. Specs before briefs. One task at a time.
- **Splitting.** Expect CF-B38, B42, B43, B44, B45 and B47 to become a server-and-site part and an
  iOS part. Write CF-B47's spec first and let it decide the parts.
- **CF-B43 and CF-B44 share the hard part:** a notice about a show someone already heard of. Design
  the sent-ledger key for both in one decision before building either.
- **CF-B42 comes before CF-B44** because the on-sale reminder uses whatever "gets alerts for this
  artist" means once B42 is done.
- **Third-party fields.** Read Ticketmaster's Discovery API documentation with WebFetch before
  writing a spec that relies on `dates.status` or `sales`, and quote the paths in the spec. There is
  no API key in this worktree, so no live call can confirm them: put "check one real event of each
  kind" in `after-merge.md`.
- **Migrations** start at 0031. Each runs on the live database while the previous release is still
  serving, so a column is added in one task and relied on only where its absence is handled.
- **What people are told.** CF-B38 stores addresses of people without accounts, and CF-B47 more
  places per person: the privacy pages on both clients change with them. The text is a draft until
  Peter has read it; list it under "Before or at merge".
- **Copy.** The site, the app and the emails use the same words for the same thing. "Alerts" for the
  bell, "picks" for chosen artists and genres, "saved" for bookmarked shows.
- **If CF-B47 can't be done well** within its fix rounds, block it and finish CF-B48 without it. It
  is the one story here that the release does not need.
