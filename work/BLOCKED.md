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

- **2026-12-21, from CF-B42a (done after round 3): groom stories for these alert gaps?** All rare, all left as they are because the
  third round was for the timeout rule only.
  - A genre listing whose later page fails still counts as read, so an artist followed only through a genre can have old shows
    announced once. Small fix: skip genre-only artists that scan.
  - A pick with more than 100 listings near one place can keep scans incomplete, and new bells then stay silent.
  - A Spotify artist's bell goes quiet once that artist is also picked (older than this work, CF-30).
  - If Ticketmaster times out for a whole first scan, the empty feed stands for 6 hours instead of being retried.
  - Someone with a bell and push off who turns push on after the deploy but before their next nightly scan is told about every
    listed show, as happens today.
  Answer (2026-12-22): groom the first (genre-only artists) and the fourth (a first scan that timed out); leave the other three. Peter will groom them.

- **2026-12-21, CF-B44, decided, reversible: on-sale reminders are off until you set `ON_SALE_REMINDER_HOURS`.** CFI-11 says a merge with
  nothing set behaves as before, and this starts sending mail and push. The on-sale time on cards does not need it. Recommended: 24, set
  before submitting 1.3.0 (`docs/checklists/after-merge.md`, CF-B44; decision 0004).
  Answer (2026-12-22): agreed. Peter sets 24 and redeploys before submitting 1.3.0.

- **2026-12-21, from CF-B44b: groom two small stories?** (1) A canceled or postponed notice can go out twice if the show moves to another
  day during the send; on-sale reminders already guard against it. (2) `db.TestScanCachedConcerts` failed once: it compares the
  database's clock with Go's over a 1 ns window, so it can turn a run red at random. Assumed: left as they are.
  Answer (2026-12-22): groom (2), the flaky `db.TestScanCachedConcerts`; leave (1). Peter will groom it.

- **2026-12-21, from CF-B44c: groom a small story?** Signed in on a 320 px wide phone, the site's bottom navigation is 46 px wider than the
  screen, so the page scrolls sideways. Older than this work.
  Answer (2026-12-22): groom it. Peter will groom it.

- **2026-12-22, from CF-B48c: groom a small story, before 1.3.0's privacy text is final?** If a city is removed while its scan is running or
  queued, the scan writes that city's list of shows back, and it stays for up to 30 days. Nobody else sees it, but the privacy
  sentence "removing one deletes the list of shows we found there" (site and app) is then not true. Found by reading, not reproduced. Fix:
  the scan checks that the city still exists before it stores. Recommended: do it before submitting 1.3.0. Assumed: wording kept, code left.
  Answer (2026-12-22): fix it before 1.3.0.
  Resolved 2026-12-22: CF-B49. The privacy wording is unchanged and now true.

- **2026-12-22, from CF-B49: groom three small stories?** The first two were found by reading and not reproduced. Assumed: all left as they are.
  - Disconnecting Spotify has the same gap CF-B49 closed for cities: a scan under way when someone disconnects can write their show list
    back, because home is still their place. `CLAUDE.md` says such a list would keep a digest going out. Older than this work.
    Resolved 2026-12-22: CF-B50.
  - If a city is removed in the moment between its list being saved and the alert step, one alert for it can still go out, or its alert
    baselines stay. No show list is left.
  - `TestRemoveSongkickMigrationDeletesOnlySongkickCounters` fails now and then (once in this run): `internal/rate`'s test setup empties
    `rate_ledger` in the database both packages share. Fix: give one of them its own database. It can turn CI red at random.
    Resolved 2026-12-22: CF-B51. `TestSearchFindsASmallArtistThroughMusicBrainz` (`internal/fallback/chain_test.go`) has the same weakness,
    with a short window; nobody has seen it fail. Assumed: left as it is.

- **2026-12-22, from CF-B47d: groom a small story?** The city polling tests wait on the real 10 s poll, so the full iOS run is 480 to 500 s
  here (the loop's limit is 600 s) and the CI job went from about 7 to 15 minutes. Fix: let tests set the poll interval. Recommended before
  more polling tests are added. Assumed: left as it is.

- **2026-12-22, from CF-B50: groom a small story?** If a Spotify token refresh is under way when someone disconnects, and Spotify sends back no
  new refresh token, `AccessTokenFor` still keeps the access token in memory. For up to an hour a scan of that account could call Spotify;
  what it reads can't be stored. Found by reading, older than this work. Fix: re-read the account before keeping the token. Assumed: left as it is.

## Blocked tasks

None. The entries below are kept for their answers.


- **CF-B47d, other cities in the iOS app. Stash `CF-B47d blocked (round 3)`, sha `94e1a3baedf695d79ee61b16e66fb0c719d8e540`** (iOS
  code and tests; replaces the older `8be28c5`). The polling path is fixed and the tester passed everything (265 tests). The final
  review then found another bug, which it had missed the first time: for an account with extra cities, tapping an alert for a show in
  an extra city while the app is closed shows "missing" instead of the show, because `FeedModel.openEvent` loads the feed before the
  cities are read. The same happens with the app open and one city chosen, and sometimes for a home show.
  The fix is known and small (`work/reports/CF-B47d-review.md`, Round 2), with one "Should fix" beside it (a 404 during
  pull-to-refresh can leave an empty feed). Your answer allowed round 3 for polling only, so it stops here.
  **Asking:** allow a fourth round for those two items? Recommended yes. Until then 1.3.0 has no cities screen, and an alert for an
  extra city (added on the site) opens the same banner in the app, as it would in 1.2.0.
  Answer (2026-12-22): yes, a fourth and last fix round, for the alert that opens "missing" and the 404 during pull-to-refresh only. If it passes, update the 1.3.0 store and privacy text (CF-B48) to include extra cities in the app. If it fails, leave it blocked: 1.3.0 ships without it.
  Resolved 2026-12-22: the fourth round passed test and review; CF-B47d is done.

- **2026-12-21, CF-B46, decided, reversible:** for Spotify accounts the small and Lock Screen widgets show the venue, not the
  artist, because the Spotify logo does not fit at its minimum size; the medium one shows the artist with the logo
  (`docs/specs/widget.md`, "Spotify").
