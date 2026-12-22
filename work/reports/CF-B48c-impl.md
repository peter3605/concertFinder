# CF-B48c implementation report

Status: DONE
Summary: the 1.3.0 What's New, description and review notes now cover extra cities, only for accounts without Spotify. The app's "What we store" sentence now says alert notes survive removing a city. No behaviour changed.

Files changed:
- docs/store-copy.md (changed): What's New and description sentences; review notes say where it is, other sentences shortened to fit
- ios/ConcertFinder/Features/Settings/SettingsView.swift (changed): end of the cities sentence in the in-app privacy text
- docs/public-path.md (changed): §6.3 dated paragraph extended for CF-B47

Done when:
- check-release-ready.sh at 1.3.0, build 4: passes. "project.yml: version 1.3.0, build 4" ... "==> Every check that needs no signing passed." / "    The signed half is archive.sh, run by someone with the signing identity."
  Lengths: whats_new 596/4000 (was 463), description 1867/4000 (was 1756), review_notes 3968/4000 (was 3998). Unchanged: name 25/30, subtitle 28/30, keywords 89/100, promotional_text 160/170, privacy_policy_url 33/255.
- Cities covered, not promised to Spotify accounts: What's New and description open "If you don't use Spotify to sign in"; notes say "Accounts with Spotify don't get this."
- Screen and menu names in the notes: "Settings > Location" (Features/Settings/SettingsView.swift:33-34, Features/Location/LocationView.swift navigationTitle), "Other cities" (LocationView.swift section header), City menu with All, home, each city (Features/Feed/FeedView.swift cityPicker; shown once a city exists, FeedModel.showsCityPicker). The review account has no Spotify ID (cmd/server/review.go:139-147).
- Privacy sentences about places (site privacy.tsx: no change needed, all true):
  - up to three places, without Spotify: db.MaxExtraCities (2) in db.AddUserCity; db.User.CitiesAvailable
  - removing one deletes the list of shows found there: db.DeleteUserCity deletes that snapshot (kept only if home or another city is the same place)
  - alert notes kept (app now says so too): db.DeleteUserCity touches neither user_alert_baselines nor user_alert_known
  - turning the alert off removes places and notes for current results: db.unsubscribeTx + the baselines cascade (migration 0036); leftovers: db.PruneAlertKnown
  - which locations you searched each day: db.RecordLocationVisit
- Other single-place wording: nothing false found in privacy.tsx, terms.tsx or the app's policy text. "new shows in your area" (web settings.tsx:129, subscribe.tsx:170) is loose for several cities but not privacy text and not false; left.
- PrivacyInfo.xcprivacy and §6.3 answers: no answer changes (same Coarse Location; no new required-reason API).

Checks: scripts/test.sh: 1176 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: 324 tests passed, last line "== ios checks passed"
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: the review notes name only Settings > Location, not "or the feed": the feed links to Location only while no location is set, and the review account has one.
Questions for the orchestrator: none blocking. Two observations for Peter:
- A scan of a city already running or queued for retry when it is removed could write that city's list again (from reading the code, not tested); the janitor drops it after 30 days. The "removing one deletes" sentence does not cover that window.
- The rule is "has a Spotify identity"; an account with both Spotify and another sign-in gets no extra cities, though the store wording ("don't use Spotify to sign in", from the brief) could read otherwise to its owner.

## Fix round 1

Review "Should fix": web/src/pages/privacy.tsx, Nominatim line now reads "OpenStreetMap Nominatim (to find the cities you type and the venues we list)".
Checked: internal/http/location.go:171 and internal/http/cities.go:152 send a typed city to geocoding.Client.Search (nominatim.openstreetmap.org).

Checks: scripts/test.sh: 1177 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/release/check-release-ready.sh: last lines "==> Every check that needs no signing passed." / "    The signed half is archive.sh, run by someone with the signing identity."
        scripts/ios-test.sh: not needed (no iOS file changed in this round)
Tests changed or removed: none
