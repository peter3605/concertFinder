# CF-B48b test report

Status: PASS
Checks: scripts/test.sh: "1174 tests passed, 0 failed, 1 skipped", last line "== all checks passed"
        scripts/ios-test.sh: "261 tests passed", last line "== ios checks passed"
        scripts/release/check-release-ready.sh: "project.yml: version 1.3.0, build 4"; last lines "==> Every check that needs no
        signing passed." / "    The signed half is archive.sh, run by someone with the signing identity."

Done when:
- Release check at 1.3.0 (4): run by me. Lengths as reported: name 25/30, subtitle 28/30, keywords 89/100, promotional 160/170,
  description 1756/4000, URL 33/255, review notes 3994/4000, What's New 463/4000.
- Store and review text: What's New equals the brief's word for word (compared by script); the description sentences too. No mention of
  several cities. Menu name checked: "Artists and genres" in Settings, bells there only (PicksView passes `bells: true`).
- Privacy sentences, checked against the code:
  - Notices, on-sale reminders, removal: TestPruneShowNoticesKeepsNoticesWhoseShowRemains, on_sale_test.go, and the new test.
  - Places and shows already covered; "could not tell you about them" (channel off, or place not checked yet): notifyAlerts,
    TestAlertChannelSwitchedOnLaterStartsFromNow, TestAlertNewLocationOrRadiusAnnouncesNothingFirst.
  - Alert off, place removed, leftovers, a week after the show: had no end-to-end test; the new test proves them.
  - Account deletion: TestUnsubscribeAndAccountDeletionRemoveBothTables; notices by the users foreign key (read in 0033).
  - Email list: read in internal/email (notice.go, onsale.go). The page itself is proven by typecheck, build and reading only.
- Test fixes: as the review words them; all three tests ran and passed (screen test 8.0 s). The cap is a pure function that `schedule`
  uses; that an early wake sleeps again is read in `refresh`, not tested separately.

Implementer's corrections to the brief, all right:
- iOS asks from three places, each a person's choice: the alert prompt, the Settings switch, the feed's offer. None at launch.
- The feed's offer said "and nothing else", which was untrue; the new words match what push sends (reminders once the setting is on).
- Manifest and 6.3 answers: UserDefaults is still the only required-reason API in the app and the widget.

Tests added:
- internal/jobs/alerts_retention_test.go: removing a city keeps the noted place, alert off, leftover notes, the janitor at 6 and 8 days

Failures: none

Beyond the brief:
- Low: privacy.tsx, "Your choices", unchanged text now out of date: "turns off both kinds of email" (the link stops notices and
  reminders too), and "new-show alerts on or off" does not say the switch also controls those. The code does more than promised.
- Low: docs/checklists/after-merge.md:106 says the app's privacy text is unchanged; SettingsView's "What we store" changed. Orchestrator's.
- Trivial: the review notes no longer say the shared link opens in a browser, only that it needs no sign-in. 6 characters are left.
Notes: the feed offer's text is longer in a half-height sheet; nobody has looked at it with large text. Worth a line in after-merge.md.

## Round 2

Status: PASS
Checks: scripts/test.sh: "1176 tests passed, 0 failed, 1 skipped", last line "== all checks passed"
        scripts/ios-test.sh: "261 tests passed", last line "== ios checks passed"
        scripts/release/check-release-ready.sh: "project.yml: version 1.3.0, build 4"; last lines "==> Every check that needs no
        signing passed." / "    The signed half is archive.sh, run by someone with the signing identity." Review notes 3998/4000.

Changes, each checked against the code:
- Removing a place: `db.DeleteUserCity` drops only its snapshot; alert records stay (TestAlertRecordsAreKeptAsThePrivacyPageSays).
- Notes about new shows, 180 days and until the show goes, account deletion; the unsubscribe link: proven by the new test.
- Notices and reminders follow the alerts and push switches: read in `ListOwedShowNotices` and `ListOwedOnSaleReminders`.
- Site and app agree: "What we store" names the same record, more briefly. Page wording itself: typecheck, build and reading only.
- Feed offer: names whose shows, and "can include" is true with reminders off. Review notes: both lost facts are back.
- Offer sheet scrolling: not done, correctly; it is more than one line. It is in after-merge.md, as is the app's privacy text.

Tests added: internal/jobs/alerts_retention_test.go, TestSentNotesAndUnsubscribeWorkAsThePrivacyPageSays
Failures: none
Beyond the brief: none. Round 1's three findings are fixed.
Notes: the iOS and release checks ran before I added the Go test; nothing they read changed after.
