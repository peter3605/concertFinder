# 0001: What an artist alert already knows

2026-12-21, CF-B42 (used by CF-B44 and CF-B47)

**Question.** An alert announces every future show by a subscribed artist that is not in the sent ledger.
Turning alerts on for 30 picks would therefore announce every show already listed. So would moving to a new
city, or turning push on months after email. Which shows count as already known, and where is that kept?

**Choice.** A show is announced on a channel only if it appeared after that channel could have announced
it. Two tables, both private to a person:

- `user_alert_known (user_id, dedup_key, channel)`: shows this channel's alert must not announce, because
  the person could already see them. Channels are `email` and `push`, as in the sent ledger.
- `user_alert_baselines (user_id, artist_id, location_key)`: this artist's existing shows at this place
  have been noted. Until the row exists, a scan notes what it finds and announces nothing for that artist.

Turning an alert on writes both at once from the feed the person already has, when that feed is known to
have covered the artist. Otherwise the next complete scan that covers the artist does it, silently.
While a channel is off, scans keep noting shows for it, so turning it on later starts from now.

**Why.**
- Not in `user_digest_sent`: the weekly digest and the email alert share its `email` channel, so marking a
  show there would silently drop it from the digest.
- Per place, because a new city or radius shows old concerts for the first time.
- Per artist, not per person: a new pick must not silence the artists already followed.

**Cost, accepted.** For an artist not yet covered by a scan, a show added between turning the alert on and
the first scan is not announced. It is still in the feed and the digest. Known shows are kept per person, not per place, so
the same can happen to one show in range of both home and a city added that day. A missed alert is milder than a burst.

**Going back to an earlier place.** Its baselines still hold, so shows added there while the person was away
are announced on the first scan after they return. They are new to that person, so this is intended.

**Covered means searched in full.** A failed or partial Ticketmaster lookup does not count, though the scan does
as a whole. Nor does seeing a picked artist in a genre listing, which stops at a horizon. Counting either would
announce the artist's old shows one scan later. The spec has the rule.

**Rejected.** Comparing the show's first-seen time with the subscription's: on an artist's first scan
every old show is first seen now. Marking everything as sent: see above.
