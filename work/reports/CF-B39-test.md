# CF-B39 test report

Status: PASS
Checks: scripts/test.sh: 847 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Done when:
- Three IDs agree, and the check fails when one is missing: proven by TestAppStoreIDsAgree and
  TestAppStoreIDCheckRefusesEachRealFileWhenBroken (added)
- Metadata does not mention Spotify or listening: proven by TestSiteMetadataDoesNotMentionSpotify; it
  leaves out only the og:image:alt line. The exact new sentences: checked by reading index.html,
  site.webmanifest and discover.tsx; all match the brief
- Both pages link through app-store.ts: checked by reading login.tsx (the link is after the tab panels,
  outside the tab condition, so it shows on both) and app-callback.tsx; text only, no badge or logo.
  Typecheck and build pass. Not covered by any automated page test (the site has no runner)
- Full scripts/test.sh passes: yes, run after the test file was changed

Tests added:
- internal/http/app_store_link_test.go: moved the pass/fail decision out of TestAppStoreIDsAgree into
  appStoreIDProblem, with the same conditions and messages, and added a test that removes, then changes,
  the ID in each of the three real files (in memory) and expects a refusal each time. The implementer's
  TestAppStoreIDCheckFailsOnMissingOrDifferent, kept as is, only checks that IDs are extracted; it never
  ran the comparison.

Failures: none

Beyond the brief: none
Notes: the banner and the look of both pages are not tested here; after-merge.md lists the banner and the
login link, but not the app-callback list item. The after-merge.md edit is not in the implementer's file
list, so I can't say who made it.
