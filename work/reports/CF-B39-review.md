# CF-B39 review report

Verdict: PASS
Summary: A small, static change that does what the brief asks and nothing outside it. The ID and URL
live in one module, both pages use it, the copy matches the brief word for word, and the test compares
the three real files. No API, database, setting or iOS code changes. Reviewed by reading; I did not
re-run the checks.

Findings:
- [Note] internal/http/app_store_link_test.go:80: TestAppStoreIDCheckFailsOnMissingOrDifferent only checks
  that IDs are extracted, and TestAppStoreIDCheckRefusesEachRealFileWhenBroken now proves the refusals.
  The overlap is harmless.
- [Note] ios/project.yml:62: deploy.yml ignores `ios/**`, so a pull request changing only this ID does not
  run the Go test. ios/ConcertFinderTests/AppBundleTests.swift:127 pins the same value and does run
  there, so a careless edit still fails; the Go test catches the drift on the next non-iOS change.
- [Note] web/index.html:11: every SPA route serves this file, so the Safari banner appears on all pages,
  signed-in ones included. That follows from the brief.

Invariants checked: CFI-2 (no attribution, Spotify button or refusal message changed), CFI-3 (no API
change), CFI-6 (the App Store ID is public), CFI-11 (no new setting), CFI-12 (the test only reads repo
files): all hold
For the orchestrator: none. docs/checklists/after-merge.md already covers the banner, the login link, the
app-callback link and the old wording in og.png.
