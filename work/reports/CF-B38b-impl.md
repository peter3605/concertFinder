# CF-B38b implementation report

Status: DONE
Summary: The Create an account tab now offers "No code? Ask for an invite" under the invite field while inviteRequired is true. It posts the trimmed address to /api/invite-requests with no session. A model holds the form state and shows the spec's messages beside the form.

Files changed:
- ios/ConcertFinder/Core/Networking/APIClient.swift (changed): `requestInvite(email:)`, `authenticated: false`
- ios/ConcertFinder/Core/Auth/AuthController.swift (changed): `requestInvite` passthrough; does not touch `authError`
- ios/ConcertFinder/Features/Auth/InviteRequestModel.swift (new): state (closed, editing, sending, done, failed), spec copy, `isOffered`
- ios/ConcertFinder/Features/Auth/LoginView.swift (changed): `InviteRequestForm` under the invite field, with the four accessibility identifiers
- ios/ConcertFinderTests/InviteRequestTests.swift (new): model tests and serialized wire tests
- ios/ConcertFinderTests/SessionLifecycleTests.swift (changed): StubURLProtocol.Recorded now records the Authorization header (helper only)

Done when:
- POST with trimmed address and no Authorization despite a stored token: InviteRequestWireTests.postsTheTrimmedAddressWithNoAuthorizationEvenWithAStoredToken
- 202 gives done; 400, 429, 404, 500, 401 and offline give the spec message with the address kept: InviteRequestModelTests (acceptedLeadsToDone, failuresKeepTheAddressAndShowTheSpecMessage)
- 401 does not sign out or clear the token: InviteRequestWireTests.a401DoesNotSignAnyoneOut
- A second send in flight does nothing: aSecondSendWhileOneIsInFlightDoesNothing
- Offered only when inviteRequired is true: theControlIsOfferedOnlyWhereTheInviteFieldIs
- No address logged or stored: by reading, it lives only in the model and the view's @State, with no log call or persistence
- Full run: below

Checks: scripts/test.sh: not needed (iOS only)
        scripts/ios-test.sh: last line "== ios checks passed" (110 tests passed)
Migrations: none
Golden files regenerated: none
Tests changed or removed: none removed. The StubURLProtocol.Recorded helper gained an `authorization` field.
Deviations from the brief: none. PrivacyInfo.xcprivacy is unchanged, because the declared email address entry (app functionality, linked) already covers this use. Peter may want to confirm that, since a request address is stored with no account.
Questions for the orchestrator: none

## Fix round 1

Status: DONE
- InviteRequestModel.message(for:): now maps `APIError.throttled` to the 429 message (the client never throws `.server(429)`); the switch uses explicit returns.
- InviteRequestTests: the 429 case now uses `.throttled(retryAfter: nil, reason: nil)`. The wire-level 429 case from the tester now passes.
- LoginView: the sending spinner carries the accessibility label "Ask for an invite".
Checks: scripts/ios-test.sh (full): last line "== ios checks passed" (111 tests passed)
Tests changed: the 429 case input changed from `.server(status: 429)` to `.throttled`, because the client never throws the former.
