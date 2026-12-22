# CF-B48c: 1.3.0 store, review and privacy text for extra cities in the app

Story: https://www.notion.so/438074d920fe8189a496f5349176670e (third part)
Depends on: CF-B47d (done, c7624ad)
Checks: both, and scripts/release/check-release-ready.sh

## Goal
The 1.3.0 text also covers more than one city, which is now in the app, and says truthfully who can use it.

## What joined 1.3.0
An account that has no Spotify sign-in can add up to two cities beside its home city, each with its own radius: "Other cities" on the Location
screen. The feed then has a City menu: All, home, each city. Alerts and the weekly email cover every city. An account with a Spotify
identity keeps one city (decision 0003), so no text may promise this to everyone.

## Context to read
`docs/store-copy.md`; `work/tasks/CF-B48b.md` (the last part, same kind of work); `docs/specs/cities.md`; `docs/decisions/0003-extra-cities-without-spotify.md`;
`ios/ConcertFinder/Features/Location/LocationView.swift` and `Features/Feed/FeedView.swift` for the words on screen;
`web/src/pages/privacy.tsx:76-92`; `docs/public-path.md` §6.3; `ios/ConcertFinder/Resources/PrivacyInfo.xcprivacy`.

## What to build
- **What's New:** add, after the on-sale sentence: "If you don't use Spotify to sign in, you can now follow up to two more cities and see all
  your shows together or one city at a time." The rest stays.
- **Description**, "Set your city", one sentence at the end: "If you don't use Spotify to sign in, you can add up to two more cities and see
  them together or one at a time." The rest stays.
- **Review notes** (limit 4000, nearly full): say where it is, by the names on screen: Settings or the feed leads to Location, "Other cities",
  then the City menu on the feed. The review account has no Spotify, so it shows there. Shorten other sentences to fit without losing a fact.
- **Privacy in the app** (`SettingsView.swift`, "What we store"): the last sentence ends "...removing one deletes the list of shows we found
  there, but not the notes of what your alerts have already covered." It must agree with the site's bullets on places and alerts; check
  both against the code (`db.DeleteUserCity`, `user_alert_baselines`, `user_alert_known`).
- **Privacy on the site:** already covers cities (CF-B47c, CF-B48b). Check each of its sentences on places against the code; change only what is
  untrue. Check too that no other text, there or in the app, still speaks of a single place in a way that is now false.
- **`PrivacyInfo.xcprivacy` and the §6.3 answers:** check again for CF-B47 in the app and extend the dated 1.3.0 paragraph. If an answer has to
  change, say so in the report rather than deciding it.

## Out of scope
The version and build number, app behaviour, archiving, screenshots, App Store Connect, the effective date, `docs/checklists/`.

## Done when
- [ ] `check-release-ready.sh` passes at 1.3.0, build 4; quote its last lines. The report lists each changed field's length against its limit.
- [ ] What's New, the description and the review notes cover extra cities, and none promises them to a Spotify account.
- [ ] Every screen and menu name in the review notes matches the app; the report names the file for each.
- [ ] Each privacy sentence about places is backed by the code that makes it true, named in the report; the site and the app agree.
- [ ] Full `scripts/test.sh` and `scripts/ios-test.sh` pass (the iOS run takes about 500 s: 600000 ms timeout).

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator). The privacy text is a draft until he has read it.

## Tests this task may change or remove
None.

## Invariants
CFI-6: no code, address or key in the text. Nothing is signed or uploaded.

## Changes
- 2026-12-22, orchestrator, after the tester's pass: "If you don't use Spotify to sign in" became "If your account has no Spotify sign-in" in
  What's New and the description (test report, Beyond the brief 2). The review notes name only Settings > Location: accepted. A scan
  under way when its city is removed can write the list back (Beyond the brief 1): older than this task, logged under "Needs Peter".
- Fix round 1: the review's Should fix, with its wording: `web/src/pages/privacy.tsx:187`. Check it against the code it names. Then full
  `scripts/test.sh` and `scripts/release/check-release-ready.sh` (no iOS file changes, so no iOS run).
