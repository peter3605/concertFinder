# CF-B38a: Invite requests: server and site

Story: https://www.notion.so/438074d920fe818b8cc2e61c63079ca8 (part 1 of 2; the app is CF-B38b)
Depends on: none
Checks: scripts/test.sh

## Goal
Someone with no invite code can ask for one on the website, and the operator can approve or dismiss
each request on `/admin`. Today a stranger who finds the App Store app has no way in.

## Context to read
- `docs/specs/invite-requests.md`: the whole contract. Build exactly this.
- `docs/admission-policy.md`: the gate, and §2 and §5, whose waitlist text this task updates.
- `CLAUDE.md`, "Signups are gated on an invite code", "`users.is_admin` is the only authorization
  tier", "The admin surface is web-only", "Email sign-in (CF-33) consumes on POST only".
- `internal/auth/email_login.go`: normalizing an address, answering before doing the work, and the
  `Background` hook. `internal/email/signin.go`: a transactional mail.
- `internal/db/invites.go`: `NewInviteCode`, `CreateInviteCode` (you will need a form that runs in a
  transaction; do not write a second INSERT), `DisableInviteCode`.
- `internal/http/admin.go`, `internal/http/admin_gate_test.go`; `cmd/server/main.go` where the
  limiters, `AdminHandler` and `/api` routes are built.
- `internal/db/janitor.go`, `JanitorWorker` in `internal/jobs/workers.go`, `DeleteUser` in
  `internal/db/apple.go`.
- `web/src/pages/login.tsx`, `web/src/pages/admin.tsx`, `web/src/components/email-sign-in.tsx`,
  `web/src/lib/api.ts`, `web/src/pages/privacy.tsx`.

## What to build
- Migration `0031_invite_requests` (up and down), the `internal/db` file for the table, the public
  handler, the three admin routes, the email with its golden previews, the two janitor steps, the
  deletion with the account, and the wiring in `main.go`.
- The site: the ask form on the Create an account tab, and the requests card on `/admin`.
- The privacy page: under "What we collect", the address of someone who asks for an invite, kept
  until 30 days after it is answered, or 90 days if it is not, used only to answer; and invite mail
  in the SES line. It covers people with no account, so say how they can have it deleted sooner
  (email the operator). Set `EffectiveDate` in `main.go` to `2026-12-21`.
- Docs: `docs/admission-policy.md` §2 (the "waitlist is out of scope" bullet becomes: requests are
  taken, approval is by hand, why that changed), §3 (how to approve on `/admin`) and §5;
  `docs/design.md` (table, routes, janitor, beside their siblings); one short constraint in
  `CLAUDE.md` after the "Signups are gated" bullet.

No new settings.

## Out of scope
The iOS app. Automatic approval, a queue position, a reminder, any mail on submission or dismissal,
an operator notification, a Spotify invite from a request, a CLI mode, changing `INVITE_REQUIRED`.

## Done when
Each checked by a named Go test unless it says otherwise.
- [ ] A new address gets 202 and one pending row, lowercased. The same address again, in other case,
  gets the same answer and leaves one row with its original `created_at`.
- [ ] An address with an email identity gets the identical status and body and writes no row. So does
  every address when `INVITE_REQUIRED` is off, and a new one when 500 are pending.
- [ ] Submitting sends no mail. A malformed address or body is 400, an oversized body is refused, the
  sixth quick request from one IP is 429.
- [ ] With the background work held, the 202 has already been written.
- [ ] No submit or approve path logs the address, including a send error that quotes it (capture
  `slog` output and assert).
- [ ] The list is pending only, oldest first. A signed-in non-admin gets 403 from all three routes, a
  signed-out caller 401.
- [ ] Approving mints one ordinary single-use code expiring in 30 days whose note has no address,
  sends one mail to the requester containing the link and the code, and marks the row approved.
- [ ] Approving twice in sequence, and two approvals at once (hold the first inside its send), mint
  one code and send one mail.
- [ ] A failed send answers 502, leaves the row pending and listed with `code_minted`, and a second
  approval sends the same code. If that code was redeemed meanwhile, nothing more is sent or minted.
- [ ] A lease older than 2 minutes does not block an approval; a younger one answers 409.
- [ ] Dismissing sends nothing, takes the row off the list, and disables a code left by a failed send.
  Dismiss after approve and approve after dismiss are 409.
- [ ] A code minted this way creates an account through `db.UpsertUserWithAdmission` or the email
  path, and is refused for a Spotify signup.
- [ ] The janitor deletes a pending row past 90 days and a decided one past 30 days after its
  decision, and keeps younger ones. Deleting an account deletes its address's requests and nobody
  else's.
- [ ] The email's golden previews exist and a hostile address or code is escaped in the HTML.
- [ ] The down migration removes the table, checked the way the repo checks others, or by reading if
  it has no such test.
- [ ] The site builds with the link shown only while `invite_required` is true (`scripts/test.sh`;
  behaviour by reading).
- [ ] Docs updated as listed above.
- [ ] A full `scripts/test.sh` passes.

## After merge (Peter)
A real request approved from `/admin` arriving by email; the privacy text. The orchestrator lists them.

## Tests this task may change or remove
None removed. `admin_gate_test.go` may be extended if its fixture needs the handler's new fields.

## Invariants
- CFI-3: nothing added to `/api/me/*`, `/api/auth/*` or `/api/site-info`.
- CFI-5: the public answer never reveals an account, request or invite; the list is admin only.
- CFI-6: no address in a log or error, no real address or live code in a fixture (use
  `example.com`).
- CFI-7: the one reply goes out only when a person approves a request, once.
- CFI-9: the gate and the admission functions are untouched.
- CFI-10: the migration only adds. CFI-11: no setting is needed.

## Changes
Fix round 1 (the spec is updated to match):
- The review's blocker: a failed or unloaded request list must not read as "No requests waiting."
- A reused code's expiry moves to 30 days from the retry. Test it.
- The admin list gains `full`, shown on the page. Test both values.
- Account deletion matches the account's `email` identity only, not `users.email`. Test that a Spotify
  account whose `users.email` equals someone's request leaves that request alone.

Fix round 2 (wording only):
- `privacy.tsx`, the invite-request item: add that deleting an account also deletes a request made with
  the email address you sign in with; any other request goes on the 30 or 90 day schedule, or sooner
  if you email the operator.
- `CLAUDE.md`, `docs/design.md`, `docs/admission-policy.md`: where they describe this deletion, say it
  matches the account's confirmed `email` identity, not `users.email`.
