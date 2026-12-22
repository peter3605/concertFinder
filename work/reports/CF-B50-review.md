# CF-B50 review report

Verdict: PASS
Summary: `DisconnectSpotify` takes the person's row lock first, and the show list, the stored profile and the rotated credential are each
refused afterwards, with the check made under that lock or in the UPDATE's own WHERE. The digest asks again just before sending. Small,
matches the brief, no unreported deviation. My own full `scripts/test.sh` ended with `== all checks passed`.

Findings:
- [Note] internal/auth/access.go:141: when Spotify does not rotate the refresh token, a refresh that finishes after the handler's `Forget`
  still caches its access token. For up to about an hour each scan of the disconnected account could then call Spotify; the result cannot be
  stored, and a scan with picks goes on with picks only. Not new, and both reports disclose it, but `account.go`'s comment says `Forget`
  prevents exactly this. If wanted, a follow-up: after a refresh with no rotation, read the user again and store the token only while
  `HasSpotifyCredential`, or have `Compute` check it before hydrating.
- [Note] internal/jobs/workers.go (`targetsFor`, default branch): with no picks of either kind, a disconnect while the profile is computed
  makes `Work` return `ErrSpotifyDisconnected`, so river retries up to three attempts. Nothing is written. It is how such an account's scan
  already behaved once disconnected; the brief only specifies the case with picks.
- [Note] internal/db/users.go (`UpdateRefreshToken`): a disconnect and a new sign-in both landing inside one token refresh would let the old
  grant's rotated token replace the new credential. Not new, seconds wide, and signing in again repairs it.
- [Note] internal/jobs/workers.go (`digest`): a disconnect between the re-read and the SMTP send still mails. That window is unavoidable
  without holding the lock across the send, and is what the brief asks for.
- [Note] Removing only the lock call from `DisconnectSpotify` fails no test, because the UPDATE that follows locks the same row (tester's
  finding, and right). The explicit lock is still worth keeping: it does not depend on statement order.

Checked by reading: `usedProfile` is right when a pick replaces a same-named profile artist (picks lead the list and are never dropped below
the limit); the lock's SELECT returns the committed credential after a wait; the two snapshot writers and `SaveAffinityProfile` are the only
code that writes those tables; the feed's in-process cache is keyed on the snapshot's `computed_at`, so it cannot serve a deleted list; every
test edit is a signature change, no assertion touched; CLAUDE.md and cities.md are true.

Invariants checked: CFI-1, CFI-2, CFI-4 (quota released by the same defer), CFI-5, CFI-6 (user ID only in logs), CFI-7 (nothing recorded when
not sent), CFI-10 (no migration), CFI-11 (no setting): all hold
For the orchestrator: decide whether the cached access token deserves its own story. No problem with the brief.
