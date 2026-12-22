# CF-B48b: 1.3.0 store, review and privacy text for alerts on picks and on-sale times

Story: https://www.notion.so/438074d920fe8189a496f5349176670e (second part)
Depends on: CF-B42c, CF-B44b, CF-B44d (done); CF-B47d (blocked)
Checks: both, and scripts/release/check-release-ready.sh

## Goal
The 1.3.0 text covers everything that is in the build now, and still promises nothing that isn't.

## What joined 1.3.0 since CF-B48
- CF-B42: a bell beside each picked artist, one alerts switch in onboarding, and a prompt that leads to push or email.
- CF-B44: when tickets next go on sale, presales included, on the card and the show's screen; one reminder before the public on-sale by push or
  email, for shows they saved and artists they get alerts for. Peter switches reminders on before submitting (his checklist says so).
Still not in it: more than one city in the app. Do not mention it in the store or review text.

## Context to read
`docs/store-copy.md`, `work/tasks/CF-B48.md`, `docs/specs/pick-alerts.md`, `docs/specs/on-sale.md`, `web/src/pages/privacy.tsx`,
`docs/public-path.md` §6.3, `ios/ConcertFinder/Resources/PrivacyInfo.xcprivacy`, migrations 0036 to 0038, `work/reports/CF-B44d-review.md`.

## What to build
- **What's New:** "Turn on the bell beside an artist you picked to hear when they add a show near you. Shows now say when their tickets go on
  sale, presales included, and you can get a reminder before the public sale starts. Shows you saved tell you when they're canceled,
  postponed or moved. Share any show with a link anyone can open: tap Share on the show, or touch and hold its card. And there are new
  widgets for your Home Screen and Lock Screen that show your next saved show."
- **Description**, "Never miss an announcement", first sentences: "Turn on the bell for an artist to get a notification when they add a show
  near you. See when tickets go on sale, and get a reminder before they do." The rest stays.
- **Review notes** (3936 of 4000 used, so shorten the widgets paragraph without losing a fact): the bell on picked artists in Settings, Artists
  and genres; iOS asks for notification permission only after "Notifications" is tapped; the on-sale line shows only when Ticketmaster lists
  a future on-sale, so it may not be visible. The sentence on what push is used for adds on-sale reminders. Check each menu name against the app.
- **Privacy page (site):** the notices bullet also covers on-sale reminders. A new bullet beside "Artists you subscribe to": for each artist with
  an alert, which places we have already checked, and which shows were already listed when it was turned on, so an alert
  only tells you about new ones; removed when the alert or the show goes, or with the account. Check that against the code and word
  what is true (`CF-B42a-test.md` notes one case where rows outlive the alert until the show goes). The SES line's list of what we
  email adds notices about saved shows and on-sale reminders. Plain words, no table names.
- Does the app itself hold any privacy wording that these changes make untrue? If so, fix it; if not, say so.
- `PrivacyInfo.xcprivacy` and the §6.3 answers: check again for CF-B42 and CF-B44, and extend the dated 1.3.0 line. If an answer has to
  change, say so in the report rather than deciding it.
- **Two test fixes and a cap** from `work/reports/CF-B44d-review.md`: replace the process-wide time zone change in
  `thePhonesZoneChangesNothing` as the review words it; make `theLineLeavesAnOpenScreenWhenItsMomentPasses` safe on a slow runner
  (wait on conditions with generous limits; what it proves stays the same); cap `SaleClock`'s sleep at a day.

## Out of scope
The version and build number, archiving, screenshots, App Store Connect, the effective date.

## Done when
- [ ] `check-release-ready.sh` passes at 1.3.0, build 4; quote its last lines. The report lists each field's length against its limit.
- [ ] Store and review text say the above and nothing about several cities.
- [ ] Each privacy sentence is backed by the code that makes it true, named in the report.
- [ ] The test fixes are in; full `scripts/test.sh` and `scripts/ios-test.sh` pass.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator). The privacy text is a draft until he has read it.

## Tests this task may change or remove
The two named above, in `ios/ConcertFinderTests/`. None removed.

## Invariants
CFI-6: no code, address or key in the text. Nothing is signed or uploaded.

## Changes
- Fix round 1: the four "Should fix" findings of `work/reports/CF-B48b-review.md` with its wording, and its suggested text for "Your choices"
  in `privacy.tsx`. Where the site's and the app's privacy wording cover the same fact, they must agree. Check each replacement against the
  code before using it. The review's note on the offer sheet at large text sizes: if making the sheet's content scroll is a one-line change, do it.
