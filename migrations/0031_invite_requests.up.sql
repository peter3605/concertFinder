-- Invite requests (CF-B38, docs/specs/invite-requests.md): a stranger asks for
-- an invite on the website, and the operator approves or dismisses each
-- request by hand on /admin. Nothing here admits anyone; an approval mints an
-- ordinary invite code, which goes through the ordinary gate.
--
-- email is lowercased by the same normalizer email sign-in uses. It is the
-- address of someone who may have no account, so the janitor removes a row 90
-- days after it was made, or 30 days after it was decided, and deleting an
-- account removes the requests made with its confirmed `email` identity, never
-- users.email.
--
-- invite_code is set when a code is first minted for the request, which is
-- before the mail is sent, so a failed send retries with the same code instead
-- of minting a second. send_claimed_at is the lease held while an approval is
-- sending; a lease older than two minutes is treated as abandoned.
CREATE TABLE invite_requests (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email           TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'approved', 'dismissed')),
  invite_code     TEXT REFERENCES invite_codes(code) ON DELETE SET NULL,
  send_claimed_at TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  decided_at      TIMESTAMPTZ
);

-- One pending row per address. A decided request does not block asking again.
CREATE UNIQUE INDEX invite_requests_pending_email
  ON invite_requests (email) WHERE status = 'pending';

-- The janitor's two deletes, and the deletion with an account, read by age
-- and by address.
CREATE INDEX invite_requests_created ON invite_requests (created_at);
CREATE INDEX invite_requests_email ON invite_requests (email);
