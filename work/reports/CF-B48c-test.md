# CF-B48c test report

Status: PASS
Checks: scripts/test.sh: 1177 tests passed, 0 failed, 1 skipped, last line "== all checks passed" (run again after adding a test)
        scripts/ios-test.sh: 324 tests passed, last line "== ios checks passed" (no iOS file changed after it)

Done when:
- check-release-ready.sh at 1.3.0, build 4: ran it. "==> Every check that needs no signing passed." / "The signed half is archive.sh, run by
  someone with the signing identity." The lengths it prints match the implementer's report (review_notes 3968, whats_new 596, description 1867, all of 4000).
- Text covers cities, not promised to Spotify accounts: checked by reading docs/store-copy.md. What's New and description use the brief's sentences;
  the notes add "Accounts with Spotify don't get this." The rule is db.User.CitiesAvailable (internal/db/users.go:224). No fact lost in shortening.
- Names in the notes, checked by reading: Settings, "Location", "Artists and genres", "Disconnect Spotify", "Delete account" (SettingsView.swift:33, 97, 206, 243);
  "Other cities" (LocationView.swift:480); City picker with All, home, each city (FeedView.swift:115-124), shown once a city is added.
  The review account has no Spotify ID (cmd/server/review.go), so it gets them. Naming only Settings > Location is right: the feed links
  there only while the location is a fallback (FeedView.swift:252).
- Privacy sentences on places; site and app agree:
  - up to three places: db.MaxExtraCities, AddUserCity. Proven by the existing cities tests
  - removing one deletes its list, not the alert notes: db.DeleteUserCity. Proven by TestDeletingACityDeletesItsSnapshotAndTheAccountDeletesItsCities
    and the new test. One gap in time, see the first item under Beyond the brief
  - turning the alert off removes places: 0036 cascade, new test. Notes for current shows: unsubscribeTx, by reading
  - leftover notes go about a week after the show (PrunePastConcerts, PruneAlertKnown); searched locations: user_location_visits. By reading
- PrivacyInfo.xcprivacy and §6.3: checked by reading. Same Coarse Location; addCity sends typed text only, no location fix. No answer changes.

Tests added:
- internal/http/cities_verify_test.go: TestDeletingACityKeepsWhatItsAlertsHaveCovered (snapshot goes, noted place and show stay; alert off removes the place)

Failures: none
Beyond the brief:
- Medium, behaviour that is older than this task: a scan running or queued when its city is removed writes that city's list back. ScanConcertsWorker.Work
  never checks user_cities before persistScanResults, and the janitor keeps the row up to 30 days. Adding a wrong city and removing it at once is
  enough. "Removing one deletes the list of shows we found there" is then not true for that list. Found by reading, not reproduced.
  Needs a small worker fix or a softer sentence; Peter should know when he reads the draft privacy text.
- Low: "If you don't use Spotify to sign in" (the brief's words) also fits someone who has a Spotify identity but signs in by email or Apple. They get no
  extra cities. "If your account has no Spotify sign-in" would be exact.
- Low: the picker is a `.menu` outside a form, which should show the chosen value ("All"), not the word "City". The notes list the options,
  so a reviewer can still find it. Not looked at on a screen.
- Low: onboarding says "a radius of one place" (web welcome.tsx:219; "around one place" in iOS FirstRunView.swift:111). True of that first search, so not
  counted as false. The implementer's report does not mention either.
Notes: none
