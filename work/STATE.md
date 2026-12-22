# State

The orchestrator keeps this file current and rewrites it after every task. After a compaction or a
restart, this file and `PLAN.md` are the source of truth, not the conversation.

## Summary (third run, finished 2026-12-22)

Every task in `PLAN.md` is done; nothing is blocked. Draft PR #130; nothing merged.

**Since then: CF-B49**, a removed city's scan no longer writes its show list back, so the privacy text is true (the branch tip).

**Also CF-B51 and CF-B50** (2026-12-22): a flaky test has its own database, and a scan running during a Spotify disconnect writes nothing
Spotify-derived back. The branch tip is now CF-B50.

**Done this run:** CF-B47d, more than one city in the app (c7624ad). A tapped alert for a show in another city opens it, and a pull-to-refresh
on a removed city goes back to All. CF-B48c: the 1.3.0 store, review and privacy text covers extra cities (3d00075).
Done in earlier runs: CF-B38 to CF-B46, CF-B47's server and site, CF-B48's first two parts.

**Needs Peter (work/BLOCKED.md, entries with an empty Answer):** three small follow-ups from CF-B49;
the slow iOS polling tests. Stories he said he will groom: see the answers.

**After merging:** `docs/checklists/after-merge.md`. Before submitting 1.3.0: set `ON_SALE_REMINDER_HOURS` to 24 and redeploy, and read
the privacy text (a draft). The city screens were not looked at on a simulator or phone.

**Known and accepted in CF-B47d** (`CF-B47d-review.md`, Round 3): if a request fails while an alert is opening, the "missing" banner or an
empty feed with "Try again" can still show; tapping a show outside the chosen city moves the picker to All.

**Merge pieces:** 1 ends at c933cd4, 2 at 596da0d, 3 at the branch tip.

**Stashes that can be dropped:** `94e1a3b` (committed as c7624ad), `8be28c5` (older copy of it), `85d4514` (committed as ecc0f1b).

## Now

- Two fixes asked for by Peter, 2026-12-22, before 1.3.0: CF-B51 (flaky test) passed first time (1199 Go tests); CF-B50 (Spotify disconnect race) passed first time (1220 Go tests). Both done.
- CF-B49 (2026-12-22, asked for by Peter): passed first time (1199 Go tests). One full run failed on an unrelated shared-database test race; logged in `BLOCKED.md`.
- Milestone: post-launch
- Branch: `loop/post-launch`, from `main` at 9b6cebd
- Draft PR: #130 (body in `work/pr-body.md`); CI green on the first push
- Third run (2026-12-22): finished. CF-B47d passed in fix round 4 (324 iOS tests, 477 s), CF-B48c after 1 fix round (1177 Go tests).
- iOS baseline on 4e67669: 261 tests, `== ios checks passed`, 115 s. `origin/main` has nothing new. CI green.
- CF-B48b passed after 1 fix round (1176 Go tests, 261 iOS tests).
- CF-B44d passed first time (260 iOS tests). CF-B44 complete. Its review's test items go into CF-B48b.
- CF-B44c passed after 1 fix round (card width at 320 px).
- CF-B44b passed after 1 fix round (1173 Go tests).
- CF-B44a passed first time (1130 Go tests, migration 0038; next is 0039).
- CF-B44 split in four; spec `docs/specs/on-sale.md`, decision 0004. The `sales` fields are confirmed from the documentation. Reminders are
  off until `ON_SALE_REMINDER_HOURS` is set (CFI-11): needs a "Needs Peter" line and a checklist step before 1.3.0's store text.
- CF-B42c passed after 1 fix round, with an extra review before it (246 iOS tests, 111 s). CF-B42 complete.
- CF-B42d passed first time (1095 Go tests, migration 0037; next is 0038). For CF-B44's site part: the stale comment in `toggleAlert`
  (`CF-B42d-review.md`, Should fix).
- CF-B42b passed first time (1086 Go tests). It turned up an old bug: the site's card and /subscribe bells send `tm%3A<id>`, the server
  stores it undecoded, and it matches no act. Added CF-B42d for it, with the review's onboarding race. Server decodes, 0037 repairs.
- (Superseded by round 4.) CF-B47d blocked again after round 3: polling fixed and tested, but the final review found `openEvent` ignores cities. Stash 94e1a3b.
- iOS full run: 438 s without CF-B47d's last tests, 508 s with; the limit is 600 s. With CF-B47d stashed it is far shorter.
- Second run done: CF-B42a passed after round 3 (1085 Go tests, migration 0036; next is 0037). Its stash 85d4514 is committed now
  and can be dropped. For CF-B44: split the coverage rule out of `notifyAlerts` before adding to it (`CF-B42a-review.md`, Round 2).

## Merge pieces

- Piece 1 ends at the commit `CF-B41: prepare the iOS 1.2.0 release` (c933cd4).
- Piece 2 ends at the commit `CF-B45: share a show from the app (part 2 of 2)` (596da0d).
- Piece 3 ends at the branch tip.

## Done this run

- CF-B38a: passed after 2 fix rounds (843 Go tests). In round 2 the implementer's hand-back message said
  it had run the full suite; its report file says it had not. The tester's full run covers that
  tree. Trust report files and the tester's run, not hand-back messages.
- CF-B38b: passed after 1 fix round (the 429 message). CF-B38 complete.
- CF-B39: passed first time.
- CF-B40: passed after 1 fix round (two lines of text and a test name).
- CF-B41: passed first time, after one BLOCKED answer (tokens in the build tree).

- CF-B42a: BLOCKED after 2 fix rounds, code in stash 85d4514f; holds up B42b, B42c and B44. See `BLOCKED.md`.
- CF-B43a: passed after 2 fix rounds (920 Go tests). Four small follow-ups went into CF-B43b.
- CF-B43b: passed after 1 fix round (922 Go tests). The orchestrator started implementer, tester and reviewer in one
  batch by mistake, so they overlapped. Checked: the tester's final full run and the reviewer's re-read are both
  after the last code change. One agent per step from here on.
- CF-B43c: passed after 2 fix rounds (148 iOS tests). CF-B43 complete.
- CF-B45a: passed after 2 fix rounds (992 Go tests), with an extra review before each round.
- CF-B43-ci: a CF-B43c test raced on the slower CI runner; its waits now match its assertions (b2cd6e7).
- CF-B45b: passed first time (158 iOS tests). CF-B45 complete.
- CF-B46: passed after 2 fix rounds (217 iOS tests), with an extra review before each. A session gate on the widget writer keeps the file to the signed-in account. Plan change: CF-B46b added for three test sleeps; passed after 2 rounds. CF-B43d added: `aKeySetBeforeTheTabsAppearIsOpenedOnce` still fails sometimes after CF-B43-ci, and `waitForNoCachedProfile` waits on nothing.
- CF-B43d: passed after 1 round. The deep-link test failed because an earlier test left the show in the on-disk feed snapshot (reproduced by the tester); expiry tests now wait for both files to go.
- CF-B47a: passed after 1 round (1019 Go tests). Two should-fix items carried into CF-B47b.
- CF-B47b: passed after 1 round (1036 Go, 218 iOS tests).
- CF-B47c: passed after 1 round (site, checked by reading; no test runner).
- CF-B48: passed first time (219 iOS tests; copy fixes by the orchestrator).
- CF-B47d: blocked after 2 fix rounds; polling stops when the first city is added or the last removed during a poll. Stash 8be28c5.

## Decisions and plan changes

- `origin/main` checked 2026-12-21: nothing the loop's branch lacks.
- CF-B38 split into CF-B38a (server and site) and CF-B38b (iOS). Spec: `docs/specs/invite-requests.md`.
- iOS baseline before the first app task: `== ios checks passed` (104 tests).
- Slow checks: the two full scripts run side by side where a task needs both (`docs/conventions.md`, Tests).
- CF-B40 goes ahead: songkick.com said on 2026-12-21 that it cannot process new API key applications.
- One agent at a time, `Explore` included: a second one beside the tester is what met the governor's limit.
- In the CF-B42a stash: the two comment-only "Should fix" items in `work/reports/CF-B40-review.md`.
- `scripts/ios-test.sh` wrote two of the shell's tokens into the git-ignored `ios/build` (found by `check-release-ready.sh`, CF-B41). Nothing reached git or `.loop`. Folder deleted; the script now scrubs its environment.
- CF-B42 split into a (server), b (site), c (app). Decision 0001, spec `docs/specs/pick-alerts.md`.
- CF-B43 split into a (server, email), b (site), c (app). Decision 0002 covers CF-B44's ledger too. Migration 0033 is now CF-B43a's.
- For CF-B44: the `sales.*` fields are still to be confirmed in Ticketmaster's docs; the first read could not see that section.
- CF-B43a: an extra review ran before the last fix round, so that one round covers the tester's and the reviewer's findings. Do this for big tasks from now on.
- CF-B45 split into a (server, site; takes the CF-B43 leftovers) and b (app). Spec `docs/specs/share-page.md`.
- To fold into CF-B45b (app): two comments, `FeedModel.openEvent` and `RootView.swift:112` (wording in `CF-B43c-review.md`).
- Possible story for Peter (not logged as Needs Peter yet): a bill whose Ticketmaster rows are all canceled reads as on
  when an artist's-own-site row sits beside it, in the feed and on the share page alike (`CF-B45a-review.md`, final).
- CF-B44 marked blocked: it depends on CF-B42a, which is blocked. It also needs its `sales.*` fields confirmed.
