# Blocked and needs Peter

The orchestrator adds entries; Peter answers them in place (`Answer (date): ...`). An answered entry
is a decision; the orchestrator does not reopen it.

## Needs Peter

- **2026-12-21, run ended early: the build governor refused an agent.** Its message: "Machine at capacity
  (4/1 build slots held, 2 agents, thermal: fair)", with two other Claude sessions holding slots. The
  refused call was a read-only `Explore` for CF-B40, which the orchestrator had started beside the
  CF-B39 tester. Under `CLAUDE.md` rule 11 the run stops here. No task is blocked. To resume: when the
  other sessions are done, start the orchestrator and type `Continue milestone post-launch.`
  Resolved 2026-12-21: Peter restarted the run.

- **2026-12-21, CF-B42a: allow a third fix round?** One small, known fix is left (below) and the two rounds are
  used. Holding on it: CF-B42b (site), CF-B42c (app) and CF-B44 (on-sale reminders). Recommended: yes.
  Answer (2026-12-21): yes, a third fix round, for the timeout rule only. Renumber the stashed migration to the next free number first. Then CF-B42b, CF-B42c and CF-B44 as planned.

- **2026-12-21, from CF-B43a: groom a story?** When a show moves to another room, or its venue is renamed, on the same
  day, it gets a new `dedup_key` and a save stays on the old row, which still looks live. CF-B43 only follows
  shows that change day. Assumed: left as it is today.
  Answer (2026-12-21): leave it.

- **2026-12-21, refused, nothing to do:** the CF-B43a tester's two shell reads of a saved tool output under
  `~/.claude/projects` were denied by the settings. It read the same code in the repo instead.

- **2026-12-21, refused, nothing to do:** the CF-B45a reviewer's two reads of saved tool output under `~/.claude/projects`
  were denied by the settings. It read the same diff from the repo.
- **2026-12-21, from CF-B45a: groom a story?** A show whose Ticketmaster listings are all canceled still reads as on when
  a row found on an artist's own site sits beside it (feed and share page). Assumed: left as it is.
  Answer (2026-12-21): Peter will groom it.

- **2026-12-21, CF-B47, decided, reversible: extra cities only for accounts without Spotify.** A Spotify profile costs
  ~200 Ticketmaster calls per extra city, and the per-user cap of 700 (a cold scan of 400 plus one location change) has no
  room for a third city. Caps are yours, so Spotify accounts keep one city; picks-only and genre-only accounts may add two.
  `docs/decisions/0003-extra-cities-without-spotify.md`. To change it: raise the cap, or allow one extra city for Spotify accounts.
  Answer (2026-12-21): keep it.

- **2026-12-21, from CF-B47d: groom a story?** An account with extra cities gets no stored feed at app launch until the cities
  list loads (offline: nothing until online). Safe, never the wrong city's shows. Fix would store the last selection on device.
  Answer (2026-12-21): leave it.

## Blocked tasks

- **CF-B47d, other cities in the iOS app. Stash `CF-B47d blocked`, sha `8be28c50593bcefb2c0401b7a220cb0b40a3d573` (iOS code and
  tests only; brief and reports committed).** Everything passes except one polling path: when an account adds its first city,
  or removes its last while viewing "All", during a feed poll, the request switches between the plain feed and `cities=all` but
  the selection does not change, so the old poll is not stopped and the feed stays "refreshing" without polling. Two tests
  show it (`addingTheFirstCityDuringAPollKeepsPolling`, `removingTheLastCityWhileOnAllDuringAPollKeepsPolling`). Fix, in
  `FeedModel.applyCities`: stop polling and clear whenever the *request* selection changes, not only `citySelection`
  (`work/reports/CF-B47d-test.md`, Round 3). Asking: allow a third fix round? Recommended yes; it is a few lines. The server
  and site parts (CF-B47a to c) are committed and need nothing from the app; 1.3.0 ships without this.
  Answer (2026-12-21): yes, a third fix round, for the polling path only.

- **CF-B44, on-sale reminders.** Not started: it builds on CF-B42a's alerts, which are blocked (below). Decision 0002 already
  covers its notice record. It also needs Ticketmaster's `sales.public` and `sales.presales` fields read from the docs; the
  first read could not reach that part of the page.
- **2026-12-21, CF-B46, decided, reversible:** for Spotify accounts the small and Lock Screen widgets show the venue, not the
  artist, because the Spotify logo does not fit at its minimum size; the medium one shows the artist with the logo
  (`docs/specs/widget.md`, "Spotify").

- **CF-B42a, Alerts for picks: server.** Blocked 2026-12-21 after two fix rounds.
  - **What fails:** when a Ticketmaster lookup hits the client's own 10-second timeout, the scan still counts
    that artist as searched in full, so the next scan announces shows that were already listed. The test is
    `TestTimedOutLookupIsNotCoveredByACompleteScan` (`work/reports/CF-B42a-test.md`, Round 3).
  - **Fix:** in `searchOne`, treat a timeout as the scan's own only when `ctx.Err() != nil`; otherwise record the
    artist as failed. Everything else passed its last test run. The reviewer has not seen round 2.
  - **Not split:** the gap is in the rule every alert depends on, so the rest can't ship without it.
  - **Where the code is:** stash "CF-B42a blocked", `85d4514fe6b033635c31be500caf31f364b6bdfe`. Bring it back with
    `git stash apply <sha>` on a clean tree. The brief's "To resume" section says what to do next.
  - **Migration number:** the stash holds 0033, which CF-B43a has since used. Renumber the stashed one to the next
    free number, or production would skip it. CF-B43a also changed `workers.go` and `search.go`: expect to merge by hand.
