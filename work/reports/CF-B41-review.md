# CF-B41 review report

Verdict: PASS
Summary: Small and exactly what the brief asks for: version, store text, two CF-B38b leftovers, a retired-source
test, and a scrubbed build environment in `scripts/ios-test.sh`. I read the code and both reports and did not
re-run any script; the check results are the implementer's and tester's. The current `.loop/ios-test.log` ends
in TEST SUCCEEDED.

Findings:
- [Note] ios/ConcertFinder/Features/Auth/InviteRequestModel.swift:62: removing `case 429` is safe.
  `requestInvite` goes through `APIClient.perform`, which turns every 429 into `.throttled`, and the existing
  test sends a 429 through that path.
- [Note] scripts/ios-test.sh:49: the scrub also removes `CF_UI_TEST_SESSION_TOKEN`, so `SignedInUITests` will
  always skip through this script. Nothing is lost in the loop (it never sets it), and ios/README.md:153 runs
  them with plain `xcodebuild`. That also explains the tester's 7 skipped tests: 4 of these, 2 email walk and
  1 screenshot test, each waiting for a variable.
- [Note] The scrub matches names only, a limit that predates this task. Besides `DATABASE_URL` (tester's
  report), `TEST_RUNNER_CF_UI_TEST_SHOT_CODE`, the App Review sign-in code used for screenshots, does not match.
  If it is ever exported for a build into `ios/build`, delete that folder afterwards.
- [Note] docs/store-copy.md: the new text matches the brief and what the app does. It is true only once the
  server half is live; `docs/checklists/after-merge.md` already puts the deploy before the archive. "Early
  access" and the review notes need rewriting if the invite gate is ever opened.
- [Note] ModelDecodingTests.swift:239: the `songkick` label assertion passes even without its `case`, because the
  default capitalizes to the same word. The added decoding test covers the stored link itself.

Invariants checked: CFI-3 (no API change; stored `songkick` links still decode), CFI-6 (no secret, code or
address in the diff or reports), CFI-10 (no sign, archive or upload step in the change or reports; build number
still 4), CFI-12 (the added and existing unit tests use stubs). All hold.
For the orchestrator: none.
