# CF-B48 implementation report

Status: DONE
Summary: iOS marketing version set to 1.3.0 (build stays 4); store copy updated for status labels, sharing and widgets only; privacy answers checked and unchanged.

Files changed:
- ios/project.yml (changed): MARKETING_VERSION 1.2.0 -> 1.3.0
- docs/store-copy.md (changed): What's New replaced; Description gains a "Widgets and sharing" paragraph; Review notes gain a widgets/share/status-label section
- docs/public-path.md (changed): dated line under 6.3 saying the privacy answers need no change

Done when:
- check-release-ready.sh passes: last lines "== Every check that needs no signing passed."; it reads "project.yml: version 1.3.0, build 4"
- Store text: What's New is the brief's text; nothing on picked-artist alerts, on-sale reminders or multiple cities. Lengths (used / limit): name 25/30, subtitle 28/30, keywords 89/100, promotional_text 160/170, description 1684/4000, privacy_policy_url 33/255, review_notes 3936/4000, whats_new 298/4000. No REPLACE_ME (check-store-copy passes).
- Privacy finding: no change. App manifest declares only UserDefaults CA92.1; grep of ios/ConcertFinder, ios/ConcertFinderWidget, ios/Shared finds UserDefaults only in Theme.swift and SnapshotCache.swift (app-local, standard suite), and no file-timestamp, uptime, disk-space or other required-reason API anywhere, widget included. The widget reads a JSON file in the App Group container (no UserDefaults), which stays on the device and is not collected; sharing sends nothing to us. The widget needs no manifest of its own (the existing manifest comment says so). Collected-data table in 6.3 and PrivacyInfo.xcprivacy untouched.
- Full scripts/ios-test.sh: last line "== ios checks passed" (218 tests passed)

Checks: scripts/test.sh: not run (no Go/web change)
        scripts/ios-test.sh: last line "== ios checks passed"
        scripts/release/check-release-ready.sh: last line "The signed half is archive.sh, run by someone with the signing identity." (preceded by "== Every check that needs no signing passed.")
Migrations: none
Golden files regenerated: none
Tests changed or removed: none (no test pinned 1.2.0)
Deviations from the brief: none
Questions for the orchestrator: none
