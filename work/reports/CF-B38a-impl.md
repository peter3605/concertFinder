# CF-B38a implementation report

Status: DONE
Summary: Invite requests per docs/specs/invite-requests.md. Public `POST /api/invite-requests`, three admin routes inside `AdminHandler.Mount`, migration 0031, the approval email with golden previews, two janitor steps, deletion with the account, the site's ask form and `/admin` card, the privacy text and the docs.

Files changed:
- migrations/0031_invite_requests.{up,down}.sql (new): the table, partial unique index on pending address; down drops the table
- internal/db/invite_requests.go (new): create, list, begin/finish approval (row lock, lease, mint-or-reuse), dismiss, two prunes, per-account delete
- internal/db/invites.go (changed): `CreateInviteCodeTx`, the one INSERT; `CreateInviteCode` calls it
- internal/db/apple.go (changed): `DeleteUser` deletes the account's address's requests in its transaction
- internal/jobs/workers.go (changed): janitor steps `invite_requests_pending` (90d) and `_decided` (30d)
- internal/auth/email_login.go, email_login_test.go (changed): `normalizeEmail` exported as `NormalizeEmail`
- internal/email/invite.go (new), invite_test.go (new), testdata/invite_approved_preview.{html,txt} (new)
- internal/http/invite_requests.go (new): public handler, limiter constructor, `redactAddress`
- internal/http/admin_invite_requests.go (new): list, approve, dismiss
- internal/http/admin.go (changed): `Sender`/`SiteBaseURL` fields, routes registered in `Mount`, which now takes an approve limiter
- internal/http/admin_gate_test.go (changed): new `Mount` argument; `{id}` filled in when walking routes
- internal/http/invite_requests_test.go, internal/db/invite_requests_test.go (new)
- cmd/server/main.go (changed): wiring, own limiters built once, `EffectiveDate` 2026-12-21
- web/src/components/invite-request.tsx (new), pages/login.tsx, pages/admin.tsx, pages/privacy.tsx (changed)
- docs/admission-policy.md (§2, §3, §5), docs/design.md (table, janitor), CLAUDE.md (one constraint) (changed)

Done when:
- 202, one lowercased pending row, repeat keeps created_at: TestInviteRequestNewAddressWritesOneLowercasedRowAndRepeatKeepsIt
- Same answer, no row for known identity / gate off / 500 pending: TestInviteRequestWritesNothingAndAnswersTheSame
- No mail, 400s, oversized refused (413), sixth is 429: TestInviteRequestSendsNoMailAndRefusesBadInput, TestInviteRequestSixthQuickRequestIsLimited
- 202 written before background work: TestInviteRequestAnswersBeforeTheBackgroundWorkRuns
- No address in logs, incl. send error quoting it: TestInviteRequestPathsNeverLogTheAddress
- List pending oldest first; 403/401 on all routes: TestAdminListsPendingRequestsOldestFirst; existing gate tests walk the new routes
- Approve mints one ordinary code, one mail, row approved: TestApproveMintsOneOrdinaryCodeAndMailsIt
- Twice and concurrent: TestApproveTwiceMintsAndSendsOnce
- Failed send 502, retry same code, redeemed meanwhile: TestFailedSendKeepsTheRequestPendingAndRetriesTheSameCode
- Lease 2 minutes: TestApprovalLeaseOlderThanTwoMinutesDoesNotBlock
- Dismiss rules: TestDismissSendsNothingAndDisablesAnUnfinishedCode
- Code admits email signup, refused for Spotify: TestRequestCodeAdmitsEmailSignupAndIsRefusedForSpotify
- Janitor and account deletion: TestPruneInviteRequestsByAgeAndKind, TestDeleteUserRemovesOnlyItsOwnInviteRequests
- Email previews and escaping: TestInviteApprovedPreview, TestInviteApprovedEscapesHostileValues
- Down migration: TestInviteRequestsDownMigrationRemovesTheTable
- Site builds, link only while invite_required: web typecheck and build in scripts/test.sh; link gated by `inviteRequired` in login.tsx (by reading)
- Docs: as listed. Full run passed.

Checks: scripts/test.sh: 833 passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: 0031_invite_requests: adds the table and three indexes; down drops the table
Golden files regenerated: internal/email/testdata/invite_approved_preview.{html,txt}, new files only. No /api golden changed.
Tests changed or removed: admin_gate_test.go (Mount's third argument, `{id}` path substitution); email_login_test.go (rename to NormalizeEmail). None weakened.
Deviations from the brief: none. Notes: the "no mail on submit" test asserts a fake sender wired to the admin routes stays at zero, since the public handler has no sender field. DB tests live in package `db_test` on `testdb.Isolated` because the package's shared `testPool` is one database and the down-migration test drops a table.
Questions for the orchestrator: none. The privacy page's "contact address at the bottom of this page" assumes the existing contact line at the foot; iOS privacy copies are left for CF-B38b.

## Fix round 1

Status: DONE
Changes:
- web/src/pages/admin.tsx: `requests` is `InviteRequestRow[] | null` plus `requestsError`; the second fetch has its own try/catch inside `load` (non-2xx shows `statusMessage`, a throw shows `NETWORK_ERROR_MESSAGE`, `access` and earlier rows untouched). Card shows the error (role="alert"), "Loading…" while unloaded, "No requests waiting." only for a loaded empty list with no error. Shows a "list is full" alert when `full`.
- internal/db/invite_requests.go: a reused code's `expires_at` moves to 30 days from the retry; account deletion matches the `email` identity only, not `users.email`.
- internal/http/admin_invite_requests.go: list adds `full` (pending count >= `MaxPendingInviteRequests`).
Tests: TestFailedSendKeeps... extended (expiry set to 1 day out, after retry about 30); new TestAdminListReportsFullAtTheCap (cap-1 false, cap true); TestDeleteUserRemovesOnlyItsOwnInviteRequests changed: the users.email account now leaves all four requests alone, the identity account removes only its own. The strengthened assertions replace the old users.email expectation, which the brief reverses.
Not tested by a test: the admin.tsx states (no JS test runner); site typecheck and build passed in scripts/test.sh.
Checks: scripts/test.sh last line "== all checks passed"
Migrations: none. Golden files: none. Deviations: none. Questions: none.

## Fix round 2

Status: DONE (wording only)
- web/src/pages/privacy.tsx: invite-request item now says account deletion also deletes a request made with the sign-in email address; others follow the 30/90 day schedule or go sooner on email.
- CLAUDE.md, docs/design.md, docs/admission-policy.md: deletion matches the account's confirmed `email` identity, not `users.email`.
Checks: scripts/test.sh: not rerun (text-only change, no code or test touched); last full run from round 1 stands.
