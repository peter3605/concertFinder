# CF-B48 test report

Status: PASS
Checks: scripts/test.sh: not needed (no Go or site change)
        scripts/ios-test.sh: "219 tests passed", last line "== ios checks passed"
        scripts/release/check-release-ready.sh: reads "project.yml: version 1.3.0, build 4"; last lines "==> Every check that needs no signing passed." / "The signed half is archive.sh, run by someone with the signing identity."
        (also one narrowed run, -only-testing:ConcertFinderTests/AppBundleTests: "== ios partial run passed (not a full pass)")

Done when:
- check-release-ready passes at 1.3.0 / 4: proven by my run above. The built Info.plists of ConcertFinder.app and PlugIns/ConcertFinderWidget.appex both read 1.3.0 / 4 (plutil), now pinned by the new test below.
- Store text: checked by reading docs/store-copy.md. What's New matches the brief's text character for character; the Description gains one "Widgets and sharing" paragraph; Review notes gain the widgets/share/status section and every other line is unchanged. Nothing on picked-artist alerts, on-sale reminders or more than one city (grep). Lengths, counted independently and by the check, all ASCII: name 25/30, subtitle 28/30, keywords 89/100, promotional_text 160/170, description 1684/4000, privacy_policy_url 33/255, review_notes 3936/4000, whats_new 298/4000. No REPLACE_ME.
  Claims against code: widget families are systemSmall, systemMedium, accessoryRectangular (ConcertFinderWidget.swift); Share is a ShareLink on EventDetailView and a .contextMenu on EventCard (feed, first-run/discover) and the Saved card; /shows/ is not in the AASA paths (internal/http/aasa.go), so the link opens in a browser; the status labels Canceled/Postponed/Rescheduled exist (Models.swift); the notice sweep sends for status IN ('canceled','postponed') only (internal/db/show_status.go:229), to users opted into push or instant email.
- Privacy finding: confirmed. There is one manifest (the app's); the widget has none, and needs none: its source is ConcertFinderWidget.swift + Shared/ (NextShows.swift, SpotifyAttribution.swift), which use Data(contentsOf:)/write(to:) and FileManager.containerURL/removeItem only. nm -u on the built widget binary shows no UserDefaults, file-timestamp, uptime, disk-space or keyboard symbols. UserDefaults appears only in app-only Theme.swift and SnapshotCache.swift (.standard, CA92.1). ShowShare.url carries only <base>/shows/<event_key> and makes no request. §6.3's dated line is accurate.
- Full scripts/ios-test.sh passes: my run above.

Tests added:
- ios/ConcertFinderTests/AppBundleTests.swift: appAndWidgetCarryTheSameVersionAndBuild reads the built app and embedded appex Info.plists and requires equal, resolved CFBundleShortVersionString and CFBundleVersion (App Store rejects a mismatched extension). It does not pin 1.3.0, so it need not change each release.

Failures: none

Beyond the brief (both come from text the brief dictated or told the implementer to keep; for the orchestrator):
- Medium: Review notes, LOCATION AND NOTIFICATIONS, still say "Push notifications are optional and are used only for alerts about artists you subscribe to." Since CF-B43 push also carries saved-show cancel/postpone notices, so this tells App Review something untrue. The brief said "Keep every other line". Suggest "...used only for alerts about artists you subscribe to and changes to shows you saved." (about 37 more characters; 64 are left).
- Low: What's New ("canceled, postponed or moved, with a notification when it happens") reads as a notification for a move too; the sweep sends none for rescheduled, and only to people who opted in. The brief's own shipped list says "canceled or postponed". Suggest "...with a notification if one is canceled or postponed."
Notes: the comment in AppBundleTests.manifestDeclaresTheUserDefaultsCategory still says "while there is no app group and no extension", which is out of date since CF-B46; I left it alone. ios/project.yml regenerates cleanly, and xcodegen ran in each ios-test.sh run.
