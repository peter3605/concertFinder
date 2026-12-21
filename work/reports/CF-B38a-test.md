# CF-B38a test report

Status: PASS
Checks: scripts/test.sh: 842 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        (before my tests: 833 passed, 0 failed, 1 skipped, same last line)
        scripts/ios-test.sh: not needed

Done when (tests in internal/http/invite_requests_test.go unless named; "+" = added by me):
- 202, one lowercased row, repeat keeps created_at: proven by TestInviteRequestNewAddressWritesOneLowercasedRowAndRepeatKeepsIt, +TestInviteRequestConcurrentRepeatsLeaveOneRow
- Known identity, gate off, 500 pending: proven by TestInviteRequestWritesNothingAndAnswersTheSame
- 400, 413, sixth 429: proven by TestInviteRequestSendsNoMailAndRefusesBadInput, TestInviteRequestSixthQuickRequestIsLimited. No mail on submit: checked by reading; the public handler has no sender, so that test's mail count cannot fail
- 202 before the work: proven by +TestInviteRequestAnswerIsWrittenBeforeWorkIsHandedOver (the existing test only looked after the handler returned)
- No address logged: proven by TestInviteRequestPathsNeverLogTheAddress (fake sender; see log mode below)
- List order, 403, 401: proven by TestAdminListsPendingRequestsOldestFirst and the two route-walking tests in admin_gate_test.go
- Approve mints and mails once: proven by TestApproveMintsOneOrdinaryCodeAndMailsIt
- Twice, and two at once: proven by TestApproveTwiceMintsAndSendsOnce
- Failed send, same code, redeemed meanwhile: proven by TestFailedSendKeepsTheRequestPendingAndRetriesTheSameCode, +TestApprovalRetryReplacesOnlyAnUnusableCode
- Lease: proven by TestApprovalLeaseOlderThanTwoMinutesDoesNotBlock
- Dismiss: proven by TestDismissSendsNothingAndDisablesAnUnfinishedCode
- Code admits email, refused for Spotify: proven by TestRequestCodeAdmitsEmailSignupAndIsRefusedForSpotify
- Janitor, account deletion: proven by TestPruneInviteRequestsByAgeAndKind, TestDeleteUserRemovesOnlyItsOwnInviteRequests (internal/db), +TestJanitorPrunesInviteRequests
- Email previews and escaping: proven by TestInviteApprovedPreview, TestInviteApprovedEscapesHostileValues
- Down migration: proven by TestInviteRequestsDownMigrationRemovesTheTable, +TestInviteRequestsMigrationDownThenUp
- Site: typecheck and build pass; link only on the Create tab while invite_required, and the /admin card, checked by reading login.tsx, invite-request.tsx, admin.tsx. Not seen in a browser; the look goes to after-merge.md
- Docs, privacy text, EffectiveDate, main.go wiring: checked by reading

Tests added:
- internal/http/invite_requests_verify_test.go: answer written first, concurrent repeats, browser tab closed mid-send (and dismiss refused then), retry with a disabled or expired code or an abandoned lease
- internal/jobs/janitor_invite_requests_test.go: the janitor worker runs both steps with the right days
- internal/db/invite_requests_migration_test.go: down then up with a code and a request present

Failures: none

Beyond the brief (all low, all from reading, none reproduced):
- EMAIL_DELIVERY_MODE=log (the default; production uses smtp): the existing email.Sender logs the recipient and body, so an approval logs the address and a live code, then marks the request approved with nothing mailed. Sign-in mail already does the same.
- A retry reuses a code while it is usable, as the spec says, but the mail always says "expires in 30 days"; after a late retry that is wrong.
- The 4 KB cap covers what the JSON decoder reads, so valid JSON followed by padding is still 202. Every sibling handler does this.
- Account deletion also matches users.email, which for a Spotify account comes from Spotify and we have not confirmed. At worst someone else's request is dropped.
Notes: the new tests passed on first run; I may not edit non-test code, so I did not break the code to watch them fail.

## Fix round 1

Status: FAIL (one wording fix on the privacy page; the four code changes are correct)
Checks: scripts/test.sh: 843 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Changes in the brief:
- Failed or unloaded list never reads as empty: checked by reading admin.tsx. "No requests waiting." needs a loaded, empty list and no error; the second fetch has its own try/catch, so it leaves the codes and `access` alone. Typecheck and build pass; not seen in a browser
- Reused code's expiry moves to 30 days: proven by TestFailedSendKeepsTheRequestPendingAndRetriesTheSameCode (set to 1 day left, asserts at least 29.9 after the retry)
- `full`: proven by TestAdminListReportsFullAtTheCap (cap minus one false, cap true). Shown on the page: checked by reading
- Deletion by `email` identity only: proven by TestDeleteUserRemovesOnlyItsOwnInviteRequests (an account whose `users.email` matches leaves all 4 rows; the identity account removes only its own)
Other "Done when" items: their tests still pass; nothing in this round weakens them. The one changed expectation (users.email) is the one the brief reverses.

Tests added: none needed

Failures:
- web/src/pages/privacy.tsx:190-192, found by reading: the page says Delete account "permanently deletes your account and the data listed above", and this task added the invite-request address to that list. Expected (spec, Retention: "The privacy page says all three"): it says deletion removes requests made with the account's confirmed sign-in address. Got: no such statement, and a promise that is now false for an Apple or Spotify account, whose request stays until the janitor's 30 or 90 days. Likely cause: the deletion rule was narrowed and the page was not. Fix: say in the invite-request item that deleting an account removes a request only if it was made with the email address you sign in with; otherwise it goes on the schedule above, or sooner by emailing us. My first round missed that the page lacked this rule.

Beyond the brief:
- Low: CLAUDE.md, docs/design.md and docs/admission-policy.md still say deletion covers the account's address, or just "an account". Naming the confirmed `email` identity would match the code.
- The first round's late-retry expiry and `users.email` notes are fixed. The log-mode and padded-body notes stand, both low.
Notes: I did not break the code to watch the new assertions fail; that they would is from reading them.

## Fix round 2

Status: PASS
Checks: scripts/test.sh, full run by me on this tree: 843 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Changes in the brief (all wording, so checked by reading against `deleteInviteRequestsForUserTx`):
- Privacy page: the invite-request item now says deleting an account also deletes a request made with the email address you sign in with, and any other goes on the 30 or 90 day schedule, or sooner by email. This matches the code and closes round 1's failure; the page now states all three retention rules
- CLAUDE.md, docs/design.md, docs/admission-policy.md: each says deletion matches the confirmed `email` identity, not `users.email`
- Wording only: by file times, privacy.tsx is the only file under internal/, cmd/, migrations/ or web/src/ changed since my round 1 report. The other "Done when" results stand, and their tests passed again in this run

Tests added: none; no behaviour changed
Failures: none
Beyond the brief: the comment in migrations/0031_invite_requests.up.sql:9 still says deletion covers requests made with the account's "address", without naming the `email` identity. Trivial. The log-mode and padded-body notes stand, both low.
Notes: the implementer did not rerun the checks this round and said so; the run above covers it. The page's look still goes to after-merge.md.
