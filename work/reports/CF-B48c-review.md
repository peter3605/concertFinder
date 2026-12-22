# CF-B48c review report

Verdict: PASS
Summary: What's New, the description and the review notes cover extra cities and promise them only to accounts with no Spotify sign-in,
which is the code's rule (`db.User.CitiesAvailable`). The app's privacy sentence now agrees with the site and with `db.DeleteUserCity`.
Nothing changes behaviour. One old sentence on the site is incomplete and is worth fixing in this task.
Read only: I ran no scripts. Test results are from the two reports; I counted the field lengths myself.

Findings:
- [Should fix] web/src/pages/privacy.tsx:187: "OpenStreetMap Nominatim (for venue geocoding)" is only half the use. A city the person
  types is also sent there, for the home city (`internal/http/location.go:171`) and for each extra city (`internal/http/cities.go:152`).
  Older than this task, but the brief asks for every sentence on places to be checked, and neither report mentions it. Fix: "OpenStreetMap
  Nominatim (to find the cities you type and the venues we list)". Then run `scripts/test.sh` again.
- [Note] docs/store-copy.md: the "## Changes" wording came after both reports, so their lengths are out of date. I count whats_new 599,
  description 1870, review_notes 3968, all of 4000. `check-release-ready.sh` has not been reported since that edit: run it once more
  before the commit.
- [Note] web/src/pages/privacy.tsx:76 and SettingsView.swift:413: "removing one deletes the list of shows we found there" can be untrue
  if a scan of that city is under way (`persistScanResults` runs without checking `user_cities`; the janitor drops the row after 30 days).
  Older than this task and logged in `work/BLOCKED.md` with a sound fix. I agree it should be done before 1.3.0 is submitted.
- [Note] docs/store-copy.md, review notes: the menu shows the current choice ("All"), not the word "City". The notes list the choices and
  say "at the top", so a reviewer can find it.
- [Note] internal/http/cities_verify_test.go:164: the new test would fail if removing a city also cleared the alert notes, or if turning
  the alert off kept the places. No existing test was changed.

Checked: the shortened sentences in the notes keep their facts ("Change the location" moved to the new line). Screen names match
(`SettingsView.swift:33`, `LocationView.swift` "Other cities", `FeedView.swift` cityPicker). The review account has no Spotify ID
(`cmd/server/review.go`). `PrivacyInfo.xcprivacy` already declares Coarse Location; no §6.3 answer changes.

Invariants checked: CFI-2, CFI-3, CFI-5, CFI-6, CFI-11 all hold (text and one test only; no address, code or key in the text)
For the orchestrator: the Should fix does not hold up the task, but it is one line of draft privacy text Peter is about to read, so it is
cheapest now. `docs/checklists/after-merge.md` (CF-B48) should then also name "Third parties we contact" among the parts to read.

## Round 2

Verdict: PASS
Summary: read `git diff HEAD` for `web/src/pages/privacy.tsx`: the Nominatim line is the only change to the site. Read only; I ran no scripts.

- Should fix (`privacy.tsx:187`): fixed, with the wording asked for. It is true: a typed city goes to `Geocoder.Search` for home (`location.go`)
  and for an extra city (`cities.go`), and the fallback chain looks up venues' cities there (`internal/fallback/geocache.go`).
- Note on `check-release-ready.sh`: the implementer reports running it again after the wording edit, and it passed.
- `docs/checklists/after-merge.md` (CF-B48) now names "Third parties we contact".
- The city-removal race stays open as a Note, logged in `work/BLOCKED.md`; do it before 1.3.0 is submitted.

New findings: none
Invariants checked: CFI-6, CFI-11 hold (static text only)
For the orchestrator: none
