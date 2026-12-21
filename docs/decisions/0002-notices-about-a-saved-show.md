# 0002: Notices about a show someone already knows

2026-12-21, CF-B43 (used by CF-B44)

**Question.** "This show is canceled" and "tickets go on sale tomorrow" are about shows already announced. The
sent ledger (`user_digest_sent`) holds one row per person, show and channel, so a notice using it would be
swallowed. Where are notices recorded, who sends them, and what happens to a save when the date moves?

**Choice.**
1. **Own ledger:** `user_show_notices (user_id, dedup_key, kind, channel)`. Kinds: `canceled`, `postponed`; CF-B44
   adds `on_sale`. Written after the send, per channel, like the sent ledger. One row per kind for good, so a show
   that is canceled, restored and canceled again gives one notice.
2. **An hourly sweep, not the scan.** A scan belongs to one person but changes a row many have saved. The sweep
   asks the database who is owed a notice now, so a restart, a failed send or a missed hour is made up by the
   next one, and nothing is sent twice.
3. **Older data never overwrites newer.** Listings are cached for 12 hours per artist and place, so a scan can carry
   a status older than the stored one. Each show row keeps when Ticketmaster was asked, and an older answer
   leaves the row alone. Without this a canceled show would flicker back to normal.
4. **Saves follow a moved show.** The date is part of `dedup_key`, so a moved show is a new row. When Ticketmaster
   lists an event we know, for the same artist, on another day, the old row points at the new one and saves
   move with it. The person sees the new date with "Rescheduled from <old date>". The key's inputs do not change
   (CFI-8).

**Who gets a notice.** People who saved the show, before its status changed, on channels whose alert switch is on
(`instant_notify_opt_in` with an address; `push_opt_in`). The weekly digest's switch does not count: it asks for
a weekly list. Only changes from the last 48 hours are sent, so switching push on in May does not bring
April's cancellations.

**Limits, accepted.** Status is known only from listings a scan fetches; a show missing from results is never read
as canceled. A new event ID after a move can't be matched: the old save then keeps its last known state.

**Rejected.** New `channel` values in the sent ledger: every reader would have to know them. Asking Ticketmaster
about each saved show nightly: it spends the shared allowance; worth its own story if scans prove too thin.
