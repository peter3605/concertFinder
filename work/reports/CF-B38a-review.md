# CF-B38a review report

Verdict: CHANGES
Summary: The server half is sound: the approval's lock, lease and mint-before-send order match the
spec, the public answer reveals nothing, and the migration only adds. One real bug on `/admin`: a
request list that failed to load is shown as an empty one. The fix is small and only in the site.

Findings:
- [Blocker] web/src/pages/admin.tsx:112-121 and the "Invite requests" card: when
  `GET /api/admin/invite-requests` answers anything but 2xx, `load` ignores it and `requests` stays
  `[]`, so the card says "No requests waiting." The same text shows before the first answer arrives.
  Nothing else tells the operator about a request, so a failure here leaves people unanswered until
  the janitor deletes them. Also, a network error on this second fetch reaches the outer `catch`,
  which sets `access` to `error` and overwrites a good codes load, against the comment above it.
  Fix: hold `requests` as `InviteRequestRow[] | null` (null = not loaded) plus a
  `requestsError: string | null`. Give the second fetch its own try/catch inside `load`: on success
  set the rows and clear the error; on a non-2xx set `statusMessage(q.status)`, on a throw
  `NETWORK_ERROR_MESSAGE`, leaving earlier rows and `access` alone. In the card, show the error
  (role="alert") when set, "Loading…" while null with no error, and "No requests waiting." only for
  a loaded empty list with no error.
- [Note] internal/db/invite_requests.go:305 (`deleteInviteRequestsForUserTx`): it also matches
  `users.email`. That is right for Apple accounts, but a Spotify account's address comes from Spotify
  and we never verified it, so deleting one could drop another person's request. Nothing is exposed.
- [Note] internal/email/sender.go, `ModeLog`: with `EMAIL_DELIVERY_MODE` not `smtp`, an approval logs
  the address and a live code, then marks the request approved with nothing mailed. Existing
  behavior shared with sign-in mail; production uses smtp.
- [Note] web/src/components/invite-request.tsx: once opened, the Create tab has two fields labelled
  "Email". The spec fixes the wording; look at it in a browser after merge.

Invariants checked: CFI-3, 5, 6 (see the log-mode note), 7, 9, 10, 11, 12 all hold. Checked by
reading; I did not rerun `scripts/test.sh`.

For the orchestrator:
- Spec: a retry reuses a usable code, but the mail always says it "expires in 30 days". A request
  retried on day 29 mails a code with a day left. Either extend `expires_at` on reuse or accept it.
- Spec: the 500 cap can be filled from one IP in about 8 hours (one a minute), after which real
  requests are dropped behind a 202, with only a log warning, until dismissed one at a time or
  pruned at 90 days. Consider showing "full" on `/admin`.
- `docs/checklists/after-merge.md` has no CF-B38a entries yet: a real approval arriving by email,
  the privacy text, and the look of the ask form and the `/admin` card.

## Second review

Verdict: PASS
Summary: After fix rounds 1 and 2 the earlier blocker is fixed and the code matches the updated spec.
What remains is two stale comments and the after-merge entries.

Earlier findings:
- Blocker, failed list shown as empty: fixed. `requests` is null until loaded, the second fetch has its
  own try/catch and touches neither `access` nor the codes, and "No requests waiting." needs a loaded,
  empty list with no error.
- `users.email` match on deletion: fixed. Only the `email` identity matches, and the test keeps all
  four rows when a Spotify account's `users.email` equals a request's address.
- Expiry on a late retry: fixed. It moves in the approval's transaction; tested from 1 day left.
- 500 cap: `full` is in the list response, shown on the page, and tested at the cap and one below.
- Log mode, and two fields labelled "Email": unchanged, still notes.

Findings:
- [Should fix] internal/db/invite_requests_test.go, comment above
  `TestDeleteUserRemovesOnlyItsOwnInviteRequests`: it still says requests are found "by users.email or
  by its email identity", the opposite of what the test asserts. Fix: "Deleting an account deletes the
  requests made with its email identity's address, never users.email, and nobody else's."
- [Note] migrations/0031_invite_requests.up.sql:9: "the requests made with its address" does not name
  the `email` identity. If touched, change it before merge.

Invariants checked: CFI-3, 5, 6 (log-mode note stands), 7, 9, 10, 11, 12 all hold.
Checked by reading. I did not run `scripts/test.sh`; the tester's round 2 report quotes a full run
ending "== all checks passed", and no code file is newer than that report.

For the orchestrator:
- `docs/checklists/after-merge.md` still has no CF-B38a entries: a real approval arriving by email, the
  privacy text, and the look of the ask form and the `/admin` card.
- `docs/conventions.md:19` says the next migration is 0031; it is now 0032.
