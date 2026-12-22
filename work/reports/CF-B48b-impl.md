# CF-B48b implementation report

Status: DONE
Summary: 1.3.0 store, review and privacy text now covers alerts on picks and on-sale reminders; privacy manifest unchanged; two test fixes and the SaleClock cap are in.

Files changed:
- docs/store-copy.md (changed): What's New, two Description sentences, review notes
- web/src/pages/privacy.tsx (changed): notices, new alerts bullet, SES list, email and subscribe lines (draft until Peter reads it)
- ios/.../Settings/SettingsView.swift (changed): in-app "What we store" also lists saves, alerts and the alert/reminder record
- ios/.../Feed/FeedView.swift (changed): notification offer no longer says "and nothing else"
- ios/.../Feed/SaleLineText.swift (changed): sleep capped at a day
- ios/ConcertFinderTests/OnSaleTests.swift, OnSaleScreenTests.swift (changed): below
- docs/public-path.md (changed): dated 6.3 line extended

Done when:
- check-release-ready.sh: reads "project.yml: version 1.3.0, build 4"; last lines "==> Every check that needs no signing passed." / "    The signed half is archive.sh, run by someone with the signing identity."
- Lengths: name 25/30, subtitle 28/30, keywords 89/100, promotional_text 160/170, description 1756/4000, privacy_policy_url 33/255, review_notes 3994/4000, whats_new 463/4000. No mention of several cities.
- Privacy sentences and their code: reminder record = db.RecordShowNotices kind on_sale, cleared by PruneShowNotices and users cascade. Places checked = user_alert_baselines (location_key is lat,lng,radius; FK cascade from the subscription; city removal does not touch it). Listed shows = user_alert_known (db.SubscribeArtistsWithBaseline, NoteAlertKnown; unsubscribeTx removes only shows in current snapshots; else PrunePastConcerts(7) then PruneAlertKnown; users cascade). Email list = the status-notice and on-sale senders.
- App wording: nothing was flatly false in the privacy screen, but its list was incomplete (extended); the feed's notification offer was made untrue (fixed).
- Manifest and 6.3 answers: no change needed; no new required-reason API (UserDefaults only, as before).
- Tests: full runs below.

Checks: scripts/test.sh: last line "== all checks passed"
        scripts/ios-test.sh: "261 tests passed", last line "== ios checks passed"
        scripts/release/check-release-ready.sh: passed (lines above)
Migrations: none
Golden files regenerated: none
Tests changed or removed: thePhonesZoneChangesNothing (no process zone change; asserts New York and Tokyo text); theLineLeavesAnOpenScreenWhenItsMomentPasses (8 s moment, 500 and 1000 rounds). Added theClockNeverSleepsLongerThanADay. None removed.
Deviations from the brief: review note says iOS asks "only if you choose notifications", not only after the "Notifications" button, because the Settings switch and the feed's offer also ask. The FeedView wording change is not named in the brief.
Questions for the orchestrator: none

## Fix round 1

Status: DONE. All four "Should fix" findings and the "Your choices" text are in, with the review's wording, each checked against the code.

- privacy.tsx places: `db.DeleteUserCity` deletes only the city row and its snapshot (kept if home or another city shares the key).
- privacy.tsx notices: `PruneOldDigestSent(180)` needs both the age and the show gone; `PruneShowNotices`; `user_digest_sent` cascades from users, and `DisconnectSpotify` leaves it. Agrees with the app's "What we store".
- privacy.tsx "Your choices": notices and reminders select on `instant_notify_opt_in` or `push_opt_in`; `db.OptOutAllEmail` clears digest and alerts.
- FeedView.swift: offer now names whose shows, and says reminders "can" come (setting may be off).
- store-copy.md review notes: "opens in a browser, no sign-in" and "future on-sale times"; 3998 of 4000. Other fields unchanged.
- Offer sheet at large text: not done. Making it scroll means wrapping the content and reworking the Spacer, not one line. Belongs on after-merge.md, as the review says (orchestrator's).

Checks: scripts/test.sh: last line "== all checks passed"
        scripts/ios-test.sh: "261 tests passed", last line "== ios checks passed"
        scripts/release/check-release-ready.sh: 1.3.0 build 4; last lines "==> Every check that needs no signing passed." / "    The signed half is archive.sh, run by someone with the signing identity."
Migrations, golden files, tests changed: none in this round.
