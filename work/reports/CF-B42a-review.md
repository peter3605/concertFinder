# CF-B42a review report

Verdict: CHANGES
Summary: Careful work that matches the spec's wording; SQL, routes, janitor and migration are sound. But two ordinary
paths baseline an artist nobody has searched in full, so the next scan announces old shows, the burst decision
0001 exists to prevent. Found by reading; no test covers either.

Findings:
- [Blocker] internal/jobs/workers.go:733 (`writeBaselines`), CFI-7: every target of a "complete" scan counts as covered,
  but `concerts.Search` stays complete when an artist's Ticketmaster call fails ("TM resolve failed", "tm fetch failed"
  and "tm events partially fetched" are only logged). An outage in the first scan after 30 bells go on baselines all
  30 with nothing noted; the next scan announces every listed show. `baselineFromSnapshots` trusts the same snapshot.
  Fix: `Search` reports the target IDs whose lookup failed or was partial, through a per-scan, goroutine-safe collector
  on `SearchDeps`, without marking the scan incomplete (search.go warns of the rescan loop). `writeBaselines` skips
  them. For the subscribe path, store them on the snapshot (`failed_artists TEXT[] NOT NULL DEFAULT '{}'` in 0033, not yet
  shipped; upsert sets it, down drops it); a snapshot listing the artist notes its shows but writes no baseline.
  Tests, through the real worker: the stub answers 500 for a pick with a bell, then recovers: no job from the first good
  scan, one for the next new show. A bell turned on after such a snapshot writes no baseline.
- [Blocker] internal/db/alert_known.go:119 and internal/jobs/workers.go:741, CFI-7: an act in the feed counts as covered,
  but genre listings (CF-31) also give acts `tm:` IDs, and stop at a horizon. Someone with a genre pick picks an artist seen
  there and turns the bell on: the genre row writes the baseline, and the pick's first full scan announces every show past
  the horizon. Likewise a pick made mid-scan is in `found` but not the targets, so its cleared baseline is written back.
  Fix: for a current pick, an act alone never baselines. In `baselineFromSnapshots` keep noting shows, but let the
  `artist_refs` branch baseline only IDs that are not current picks (the second branch handles older picks). Pass
  target IDs to `WriteAlertBaselines` and exclude, in the same statement, current picks that are not targets.
  Tests: both cases, each with a later show in the pick's first full scan that must not be announced.
- [Should fix] internal/http/artist_picks.go:161: a `PickHasAlert` error answers `"alerts": false` and logs nothing, so a
  bell that is on shows as off. Fix: log it with the user ID and answer 500; the POST is idempotent, so a retry is safe.
- [Note] internal/jobs/alerts_test.go:301: the comment says "janitor's sent-ledger window"; it means the pick grace period.
- [Note] internal/jobs/workers.go:277: a bare block is left from `if w.River != nil`; its braces can go.

Invariants checked: CFI-1, 3, 4, 5, 6, 8, 10, 11, 12 hold. CFI-7 does not (both blockers); its opt-ins, channels and
ledger-after-send do. I ran no checks; the tester's last full run ended "== all checks passed".

For the orchestrator:
- Amend the spec first. "Turning an alert on", first bullet, and "Scan" ("those with an act in what it found")
  prescribe the second blocker, and "covered" must exclude failed lookups. I judged by decision 0001 ("known to have covered").
- Undecided: a bell on an unpicked artist seen only through a genre announces shows as the horizon moves forward. They are
  new to that feed, so I left it; a line in decision 0001 would settle it.
