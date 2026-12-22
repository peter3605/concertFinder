# Invite requests (CF-B38)

A stranger asks for an invite; the operator approves or dismisses each request by hand on `/admin`.
Nothing here admits anyone: the code an approval mints goes through the ordinary gate (CFI-9).

## Table: `invite_requests` (migration 0031)

| Column | Type | Meaning |
|---|---|---|
| `id` | `UUID` PK | What the admin routes name. The address never appears in a URL. |
| `email` | `TEXT NOT NULL` | Lowercased by the same normalizer email sign-in uses. |
| `status` | `TEXT NOT NULL DEFAULT 'pending'` | `pending`, `approved`, `dismissed` (CHECK). |
| `invite_code` | `TEXT NULL` | References `invite_codes(code)` `ON DELETE SET NULL`. Set when a code is first minted for this request, which is before the mail is sent. |
| `send_claimed_at` | `TIMESTAMPTZ NULL` | A lease held while an approval is sending. |
| `created_at` | `TIMESTAMPTZ NOT NULL DEFAULT now()` | |
| `decided_at` | `TIMESTAMPTZ NULL` | Set with `approved` or `dismissed`. |

A partial unique index on `(email) WHERE status = 'pending'` gives one pending row per address. An
address whose request was decided may ask again, which makes a new pending row.

## `POST /api/invite-requests`

Public, no session, no CSRF token, mounted outside `/api/auth` and `/api/me`.

- Body `{"email": "..."}`, capped with `maxRequestBody`. A malformed body or address is a 400; that
  says nothing about accounts. Address rules are email sign-in's: export that normalizer
  (`auth.NormalizeEmail`) rather than writing a second one.
- Own per-IP limiter, built once in `main.go`: burst 5, refilling one a minute. Over it: the usual
  429.
- Otherwise always **202 `{"status":"received"}`**. The lookup and the write run after the answer is
  written, as `/api/auth/email/start` does, so neither status nor timing depends on the address.
  Injectable `Background` runner for tests, same shape as `EmailLogin`'s. A failed write is logged.
- It writes nothing when: `INVITE_REQUIRED` is off; an email identity already exists for the address;
  a pending row already exists (its `created_at` does not move, so asking again does not lose a place);
  or 500 rows are already pending (`db.MaxPendingInviteRequests`; logged as a warning, because an
  IP limiter alone does not bound a table).
- It sends no email. It never logs the address, in any branch.

## Admin routes

Registered inside `AdminHandler.Mount`, so the admin gate, `no-store` and the gate-walking test cover
them. Web only.

`GET /api/admin/invite-requests` →
`{"requests":[{"id","email","created_at","code_minted"}],"full":false}`: pending only, oldest first.
`full` is true when `MaxPendingInviteRequests` rows are pending, and the page then says new requests
are being dropped until some are answered. `code_minted` is true when an earlier approval minted a code but did not finish,
so the page can say "not sent yet".

`POST /api/admin/invite-requests/{id}/approve` (own per-user limiter built once in `main.go`: one a
second, burst 10):

1. In one transaction, lock the row. Unknown id: 404. Already `approved`: 200, and nothing is minted
   or sent. `dismissed`: 409 `{"error":"already_dismissed"}`. Lease younger than 2 minutes:
   409 `{"error":"in_progress"}`.
2. Still in it: if the row has a code and that code has been redeemed, the earlier mail arrived; mark
   the row approved, answer 200 and send nothing. If it has a usable code, reuse it and move
   its expiry to 30 days from now, so the mail's "expires in 30 days" is true on a late retry. Otherwise mint one
   and store it on the row. Take the lease and commit.
3. Send the mail, outside the transaction, on a context detached from the request with a 45 s
   timeout, so a closed tab cannot stop the bookkeeping.
4. Sent: mark `approved`, set `decided_at`, clear the lease, answer 200
   `{"status":"approved"}`. Failed: clear the lease, leave it `pending`, answer 502
   `{"error":"send_failed"}`. Approving again retries with the same code.

The code is single use, ordinary (`spotify = false`), expires in 30 days
(`InviteRequestCodeDays`), is made by `db.NewInviteCode`, and has the note `invite request`. The note
does not hold the address: codes are kept forever and requests are not.

SMTP errors can quote the recipient, so the address is stripped from the error before it is logged
(replace it, case-insensitively, with `[address]`).

`POST /api/admin/invite-requests/{id}/dismiss`: 200 `{"status":"dismissed"}`. In one transaction it
marks the row, and disables an unredeemed code an unfinished approval left on it. Already dismissed:
200. Approved: 409 `{"error":"already_approved"}`. Lease younger than 2 minutes: 409 `in_progress`. No
email is sent.

## The approval email

`email.RenderInviteApproved(to, link, code)`, with golden previews beside the others. Transactional
mail, so no List-Unsubscribe (CFI-7's one reply). Values are HTML-escaped. Link:
`<SITE_BASE_URL>/login?invite=<code>`, query-escaped.

- Subject: `Your ConcertFinder invite`
- Text: "You asked for an invite to ConcertFinder. Here it is. / Create your account: <link> / Or enter
  this code on the Create an account tab, on the website or in the iPhone app: <code> / The invite
  works once and expires in 30 days. If you did not ask for this, you can ignore this email; you won't
  get another."

## Retention

The janitor deletes pending rows 90 days after `created_at` and decided rows 30 days after
`decided_at`. Deleting an account deletes the requests made with that account's sign-in address
(its `email` identity, which was confirmed; never `users.email`, which for a Spotify account was not),
in the same transaction. The privacy page says all three.

## Site and app

Shown on the Create an account tab only, under the invite field, only while `invite_required` is
true. The same words on both clients:

- Link: `No code? Ask for an invite`
- Opens in place: an email field, `Ask for an invite`, and "We'll use your address only to answer this
  request."
- After 202, in place of the form: **"Request received"** / "We let people in a few at a time and read
  every request ourselves, so it can take a few days. If there's room, we'll email you an invite
  code. Already have an account? Use Sign in; you don't need a code."
- 400: "Enter a valid email address." 429: "Too many tries. Please wait a minute and try again."
  Anything else: "Something went wrong. Please try again."

The confirmation is the same whatever the address, and nothing is remembered on the device.
Nothing about requests is added to `/api/me/*`, `/api/auth/*` or `/api/site-info`.

`/admin` shows an "Invite requests" card above the codes: address, when, Approve, Dismiss. After an
approval the list and the codes both reload. A failed send shows "The email didn't send. The request
is still pending; try again." on that row.

The page never shows a request list that failed to load, or has not loaded yet, as an empty one, and
a failed request list does not hide the codes.
