# CF-B38b test report

Status: FAIL
Checks: scripts/test.sh: not needed (iOS only)
        scripts/ios-test.sh (full, once, tests added): last line "== ios checks failed at: xcodebuild test"
        Unit: 109 tests in 12 suites, 1 failed. UI: 11 run, 0 failed, 7 skipped (they need CF_UI_TEST_* set).
        One narrowed run before it failed on the same case only.

Done when:
- POST, trimmed address, no Authorization with a stored token: proven by postsTheTrimmedAddressWithNoAuthorizationEvenWithAStoredToken
- 202 leads to done: proven by acceptedLeadsToDone and the test above
- 400, 404, 500 give the spec's message, address kept: proven by aRefusalShowsTheSpecMessageAndKeepsTheAddress
- 429 gives the spec's message: NOT MET, see Failures
- No network: proven by failuresKeepTheAddressAndShowTheSpecMessage (.offline; every error but a 400 or 429 gets the same words)
- A 401 signs nobody out: proven by a401DoesNotSignAnyoneOut (handler not fired, token kept)
- A second send in flight does nothing: proven by aSecondSendWhileOneIsInFlightDoesNothing
- Offered only when inviteRequired: proven by theControlIsOfferedOnlyWhereTheInviteFieldIs; LoginView uses that function
- No address logged or stored: checked by reading InviteRequestModel, InviteRequestForm, AuthController and APIClient.requestInvite
- Full scripts/ios-test.sh passes: NOT MET, because of the 429 case

Tests added (ios/ConcertFinderTests/InviteRequestTests.swift):
- aRefusalShowsTheSpecMessageAndKeepsTheAddress: 400, 429, 404 and 500 through the real APIClient
- aFailureThroughAuthControllerLeavesItsStateAlone: a 401 by the screen's path leaves state, authError and token alone
- Moved the implementer's two wire tests, assertions unchanged, into an extension of SessionLifecycleTests. As a
  suite of their own they could run in parallel with it over the same static StubURLProtocol.routes.
  No collision was seen; the logged runs had the suites one after another.

Failures:
- aRefusalShowsTheSpecMessageAndKeepsTheAddress (429): expected "Too many tries. Please wait a minute and try
  again.", got "Something went wrong. Please try again." Cause: APIClient.perform turns every 429 into
  APIError.throttled, whose `status` is nil, so InviteRequestModel.message(for:) falls to its default. Its
  `case 429` can never match. The fix belongs in message(for:): handle .throttled.
  The implementer's 429 case passes only because it builds APIError.server(status: 429), which the client never
  throws. That case should use .throttled(retryAfter: nil, reason: nil).

Beyond the brief:
- Low: while sending, the button shows a bare ProgressView, so VoiceOver has no "Ask for an invite" label then.
Notes: copy, keyboard, content type and the four identifiers match the brief, by reading; the look was not
checked on a screen. PrivacyInfo.xcprivacy is unchanged and declares email address for app functionality (linked).

## Fix round 1

Status: PASS
Checks: scripts/ios-test.sh (full, one run this round): last line "== ios checks passed"
        Unit: 109 tests in 12 suites, 0 failed. UI: 11 run, 0 failed, 7 skipped (they need CF_UI_TEST_* set).
        The script prints "111 tests passed"; its grep misses a few log lines, so the figures here are the log's own.
- 429 gives the spec's message, address kept: now proven by aRefusalShowsTheSpecMessageAndKeepsTheAddress, a real
  429 through APIClient. It failed before the fix. The model's own 429 case now uses .throttled.
- Full scripts/ios-test.sh passes: met.
- The other items: same tests as above, all passing in this run.
- Spinner label "Ask for an invite" while sending: checked by reading LoginView; not tried with VoiceOver.
Tests added: none this round. Failures: none. Beyond the brief: none.
