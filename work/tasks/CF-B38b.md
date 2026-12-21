# CF-B38b: Ask for an invite in the app

Story: https://www.notion.so/438074d920fe818b8cc2e61c63079ca8 (part 2 of 2)
Depends on: CF-B38a (done)
Checks: scripts/ios-test.sh

## Goal
Someone who downloads the app and has no invite code can ask for one from the Create an account tab.

## Context to read
- `docs/specs/invite-requests.md`, the `POST /api/invite-requests` section and "Site and app": the
  route, the copy and the error messages.
- `web/src/components/invite-request.tsx`: the same form on the site. Same words.
- `CLAUDE.md`, "Email sign-in (CF-33)": why the answer never says whether an address is known.
- `ios/ConcertFinder/Features/Auth/LoginView.swift`: `inviteField` and `EmailStartForm`.
- `ios/ConcertFinder/Core/Networking/APIClient.swift`: `startEmailSignIn` and `checkInvite`, both
  unauthenticated on purpose. `ios/ConcertFinder/Core/Auth/AuthController.swift`.
- `ios/ConcertFinderTests/SessionLifecycleTests.swift`: `StubURLProtocol`, and `FirstRunTests.swift`
  on why suites that use it are serialized.

## What to build
- An API client call for `POST /api/invite-requests` with `{"email"}`, sent without a session.
- A small observable model holding the form's state (closed, editing, sending, done, error), so the
  behaviour is testable without the view.
- The view under the invite field on the Create an account tab, shown only when that field is, i.e.
  `inviteRequired` is true. Copy exactly as the spec, with "Use Sign in" meaning the app's own tab.
- The email field has the email keyboard and content type, no autocapitalization or autocorrection.
  The button is disabled while the trimmed field is empty and while sending. Text uses Dynamic Type
  styles, and controls have accessibility identifiers (`invite-request-open`,
  `invite-request-email`, `invite-request-send`, `invite-request-done`).
- Its errors show beside this form, not in the screen's shared `authError` line.
- A comment beside the email entry in `PrivacyInfo.xcprivacy` only if the declared entry no longer
  covers this use. Email address for app functionality is already declared; an address is stored
  whether or not there is an account. If you conclude a declared value must change, report it, do
  not change it. No double hyphen in any comment there (CF-43).

## Out of scope
The server, the site, the version number, store copy (CF-B41), remembering a request on the device,
handling the approval link (already done, `InviteLink`).

## Done when
- [ ] The request is a POST to `/api/invite-requests` with the trimmed address and no Authorization
  header even when a token is stored, checked by a unit test.
- [ ] 202 leads to the done state; 400, 429, a 404 from an older server, a 500 and no network each
  lead to the spec's message with the typed address kept, checked by unit tests on the model.
- [ ] A 401 from this route does not sign anyone out or change the session state, by unit test.
- [ ] A second send while one is in flight does nothing, by unit test.
- [ ] The control is offered when `inviteRequired` is true and not when it is false, by unit test on
  whatever decides it.
- [ ] No address is logged or stored on the device, by reading.
- [ ] A full `scripts/ios-test.sh` passes.

## After merge (Peter)
On a phone with 1.2.0: ask for an invite, approve it, open the emailed link, and see the code filled in.

## Tests this task may change or remove
none

## Invariants
- CFI-3: no server change. CFI-5 and CFI-6: the answer is the same for every address, and none is
  logged.

## Changes
Fix round 1: the 429 message (test report), with the model's own 429 test using the error the client
really throws; and an accessibility label on the send button while it shows only a spinner.
