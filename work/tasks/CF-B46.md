# CF-B46: A widget for the next saved show

Story: https://www.notion.so/438074d920fe81629814c6b39a1d679e
Depends on: CF-B43c (done)
Checks: scripts/ios-test.sh, scripts/release/check-release-ready.sh

## Goal
Home Screen and Lock Screen widgets show the next show a person saved, and open it when tapped.

## Context to read
- `docs/specs/widget.md`: the contract.
- `ios/project.yml`, `ios/ConcertFinder/Resources/{ConcertFinder.entitlements,PrivacyInfo.xcprivacy}`,
  `scripts/release/{release.conf,verify-entitlements.sh,check-release-ready.sh}`, `scripts/ios-test.sh`.
- `ios/ConcertFinder/App/{ConcertFinderApp,RootView}.swift` (sign-out and `pendingEventKey`), `Core/Auth/AuthController.swift`,
  `Features/Saved/SavedView.swift` and `SavedModel`, `Features/Settings/SettingsView.swift` (account deletion),
  `DesignSystem` (`SpotifyAttribution`), `CLAUDE.md` on Spotify attribution.

## What to build
The spec. Put the selection and day-count logic, and the file's model, in source both targets compile, so unit tests
reach them. `scripts/ios-test.sh` must build the extension (an embedded dependency of the app does).

## Out of scope
Interactive widgets, more than one show in a widget, Live Activities, the version number, the developer portal.

## Done when
- [ ] Tests for choosing the next show: past, today, tomorrow, canceled, postponed, an empty list, all past; venue day versus a
  device far west and far east of the venue.
- [ ] Tests for the day count across a daylight-saving change and month end, and the 8-entry timeline.
- [ ] Tests that the file is written after save, unsave and Saved load, deleted on sign-out, expired session and account
  deletion, holds no token or artist ID, and that a missing container is a no-op.
- [ ] Tests for the Spotify rule in each family, and that a tap URL opens the show through `pendingEventKey`.
- [ ] `scripts/ios-test.sh` builds the extension. `check-release-ready.sh` passes, and `verify-entitlements.sh --source`
  sees the App Group on both bundles.
- [ ] A full `scripts/ios-test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator): register the App Group and the widget's App ID, then check on a phone.

## Tests this task may change or remove
None.

## Invariants
- CFI-1, CFI-6: the widget holds no token and nothing from Spotify beyond names already on screen, attributed.
- CFI-5: signing out removes what the widget can show.

## Changes
- Fix round 1 (`work/reports/CF-B46-test.md`, `work/reports/CF-B46-review.md`). The spec gains rules for tinted rendering, the
  shared attribution, stale answers and unknown URLs: read it again. Fix the tester's two findings and the review's blocker
  and three should-fix items, as the review describes (one guard, bumped by `reset()`, covers sign-out and out-of-order
  re-reads). Replace the 200 ms sleep in the tester's in-flight test with a wait for what it asserts; its assertions stay.
  Add the `local_date` fixture assertion. Update CLAUDE.md's attribution paragraph for the shared component.
- Fix round 2, the last (`work/reports/CF-B46-test.md` "Round 2", `work/reports/CF-B46-review.md` "Round 2"). Build the spec's
  session gate as the review's item 2 describes. It replaces `resets` and the save epoch. Fix the spinner (item 1), the
  gate's opening after relaunch (item 3, starting closed), and the failed save after sign-out (should fix). Tests as the
  review lists, plus: no Saved request after reset, `saved.events` empty, gate open after `restore()` and sign-in, closed
  after sign-out, expiry and deletion. Add the one-line CLAUDE.md constraint it suggests. The tester's round 2 tests stay
  unchanged.
