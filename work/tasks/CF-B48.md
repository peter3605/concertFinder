# CF-B48: Prepare the iOS 1.3.0 release

Story: https://www.notion.so/438074d920fe8189a496f5349176670e
Depends on: every Phase B and C task done or blocked (CF-B42a/b/c, CF-B44 and CF-B47d are blocked)
Checks: scripts/ios-test.sh, scripts/release/check-release-ready.sh

## Goal
Everything Peter needs to archive and submit 1.3.0 is in the repo, and the copy promises only what shipped.

## What shipped in the app since 1.2.0 (and nothing else)
- CF-B43: saved shows say Canceled, Postponed or Rescheduled; a notification when a saved show is canceled or postponed;
  tapping it opens the show.
- CF-B45: Share on a show's screen and by touching and holding a card; the link opens a public page.
- CF-B46: Home Screen (small, medium) and Lock Screen widgets with the next saved show.
Not in it: alerts for picked artists, on-sale reminders, more than one city. Do not mention them.

## Context to read
`docs/store-copy.md`, `scripts/release/release.conf`, `docs/public-path.md` §6.3, `ios/ConcertFinder/Resources/PrivacyInfo.xcprivacy`
and the widget's target in `ios/project.yml`, `docs/specs/widget.md`, `docs/specs/share-page.md`, `work/tasks/CF-B41.md` (last time).

## What to build
- `ios/project.yml`: `MARKETING_VERSION` 1.3.0 (one setting now, shared by the app and the widget). Build number untouched.
- `docs/store-copy.md`:
  - What's New, replacing 1.2.0's: "Shows you saved now tell you when they're canceled, postponed or moved, with a notification
    when it happens. Share any show with a link anyone can open: tap Share on the show, or touch and hold its card. And there are
    new widgets for your Home Screen and Lock Screen that show your next saved show." (Plain quotes.)
  - Description: one short paragraph for widgets and sharing, in the style of the others; nothing else changes.
  - Review notes: add that widgets show the next saved show (save one first), that Share gives a concertfinder.app/shows/ link
    that opens without signing in, and that a status label appears only when Ticketmaster reports a change, so it may not be
    visible during review. Keep every other line.
  - Every field within its limit; no REPLACE_ME.
- Privacy: check the app's and the widget's privacy manifests against what they now use (the App Group file; any required-reason
  API). If §6.3's App Privacy answers need no change, add one dated line saying why (the widget's file stays on the device and is
  not collected; sharing sends nothing to us). If they do, change them and say so in the report.

## Out of scope
The build number, signing, archiving, uploading, screenshots, App Store Connect.

## Done when
- [ ] `check-release-ready.sh` passes; quote its last lines and the version and build it reads (1.3.0, 4).
- [ ] The store text says the above and nothing about blocked features; the report lists each field's length against its limit.
- [ ] The privacy finding is stated with evidence.
- [ ] A full `scripts/ios-test.sh` passes.

## After merge (Peter)
The release steps, in `docs/checklists/after-merge.md`, by the orchestrator.

## Tests this task may change or remove
A test that pins version 1.2.0 may change to 1.3.0; say so.

## Invariants
Nothing is signed, archived or uploaded.
