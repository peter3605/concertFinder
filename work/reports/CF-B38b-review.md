# CF-B38b review report

Verdict: PASS
Summary: A small, well-placed change. It adds an unauthenticated API call, a testable model, and a form under
the invite field. Copy and errors match the spec and the site. Fix round 1 closes both points from the test
report. I read the code and reports and did not re-run the scripts; the check result is the tester's.

Findings:
- [Should fix] ios/ConcertFinder/Features/Auth/LoginView.swift:297: with the form open, the Create an account
  tab has two fields both called "Email address" (this one and `EmailStartForm`'s), so VoiceOver cannot tell
  them apart. Fix: add `.accessibilityLabel("Email address for the invite request")` to this one. No change to
  the visible copy.
- [Should fix] ios/ConcertFinder/Features/Auth/InviteRequestModel.swift, `message(for:)`: `case 429` can never
  match, because `APIClient.perform` turns every 429 into `.throttled`, and it repeats that message. Fix: delete
  the `case 429` line and add a comment on the `.throttled` branch saying this is how a 429 arrives.
- [Note] LoginView.swift:67-72: `isOffered` restates the condition on the line above it. Moving the form into
  that `if` would lose the tested function, so it is fine as it is.
- [Note] LoginView.swift, `InviteRequestForm`: switching tabs drops the typed address and the "Request
  received" text, since the state belongs to the view. The spec says nothing is remembered.
- [Note] An older server answers this route with a JSON 404, not the site's page, because `/api` has its own
  NotFound handler (also in main at 9b6cebd). So accepting any 2xx cannot show a false "Request received".
- [Note] PrivacyInfo.xcprivacy: leaving it unchanged is right. Email address, app functionality, linked is
  already declared, and "linked" is the cautious value for an address with no account.

Fix round 1: 429 now shows the spec's message, tested with a real 429 through `APIClient`; the sending spinner
has a label. Both fixed.

Invariants checked: CFI-3 (no server change), CFI-5 (same confirmation for every address), CFI-6 (address not
logged or stored; fixtures use example.com), CFI-7 (the app sends no mail), CFI-9 (admits nobody),
CFI-12 (stubbed network). All hold.
For the orchestrator: none. The two "Should fix" items are one-line edits and do not block the commit.
